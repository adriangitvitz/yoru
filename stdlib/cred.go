package stdlib

// CredProvider implements the Cred effect namespace (AGENT-SUBSTRATE §4.2):
//
//	Cred.identity_token(audience) -> Result[Token, Error]
//	Cred.access_token(scopes)     -> Result[Token, Error]
//	Cred.secret(name)             -> Result[Secret, Error]
//
// Design constraints from §4.2, enforced here:
//
//   - Token and Secret are OPAQUE interpreter values. They render redacted
//     in Inspect, refuse serialization (valueToGo / SnapshotValue), and the
//     only sanctioned consumer of a Token is HTTP header attachment.
//   - The provider is configured OUTSIDE the program: which cloud, which
//     account and which impersonation chain are deployment config carried
//     by the CredResolver, never arguments a tool can compute.
//   - Scope belongs to the capability system (§4.2 end): the resolver is
//     expected to refuse audiences/scopes/secrets its deployment has not
//     authorized, surfacing typed errors the tool can branch on.
//
// Tokens are cached in the provider instance keyed by request, honoring
// expiry from the credential chain, because an agent makes many calls per
// session and minting is a network round trip.

import (
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
)

// CredResolver is the deployment-configured credential chain. Production
// implementations wrap gcloud/metadata-server/ADC; tests inject fakes.
// Implementations return *CredError so kinds stay stable.
type CredResolver interface {
	IdentityToken(audience string) (string, *CredError)
	AccessToken(scopes string) (string, *CredError)
	Secret(name string) (string, *CredError)
}

// CredError carries a stable error kind across the resolver boundary.
type CredError struct {
	Kind string
	Msg  string
}

func (e *CredError) Error() string { return e.Msg }

// Error kinds for the Cred namespace. These are API (matched via e.kind).
const (
	CredErrBadArgs              = "cred_bad_args"
	CredErrAudienceNotAuth      = "cred_audience_not_authorized"
	CredErrScopesNotAuth        = "cred_scopes_not_authorized"
	CredErrSecretNotFound       = "cred_secret_not_found"
	CredErrResolverUnconfigured = "cred_resolver_unconfigured"
	CredErrResolverFailed       = "cred_resolver_failed"
)

// DefaultCredTokenTTL is how long a minted token is reused before
// re-minting. GCP identity tokens live ~1h; 50 minutes keeps a margin so
// a cached token is not already-expired when attached.
const DefaultCredTokenTTL = 50 * time.Minute

type credCacheEntry struct {
	value     interpreter.Value
	expiresAt time.Time
}

// CredProvider implements the Cred effect namespace over a CredResolver.
type CredProvider struct {
	resolver CredResolver
	TTL      time.Duration
	poison   string // non-empty: every call fails with this construction cause

	mu       sync.Mutex
	cache    map[string]credCacheEntry
	inflight map[string]*mintCall
}

// NewCredProvider builds a provider over the given resolver. A nil resolver
// installs cleanly but every call returns cred_resolver_unconfigured — a
// Yoru program that declares Cred without deployment config fails loud,
// never silent.
func NewCredProvider(r CredResolver) *CredProvider {
	return &CredProvider{
		resolver: r,
		TTL:      DefaultCredTokenTTL,
		cache:    make(map[string]credCacheEntry),
		inflight: make(map[string]*mintCall),
	}
}

func (p *CredProvider) EffectName() string { return "Cred" }

func (p *CredProvider) Methods() map[string]interpreter.Value {
	withPoison := func(fn func([]interpreter.Value) (interpreter.Value, error)) func([]interpreter.Value) (interpreter.Value, error) {
		return func(args []interpreter.Value) (interpreter.Value, error) {
			if p.poison != "" {
				return credErr(&CredError{Kind: CredErrResolverUnconfigured, Msg: p.poison}), nil
			}
			if p.resolver == nil {
				return credErr(&CredError{Kind: CredErrResolverUnconfigured,
					Msg: "no credential resolver configured (set GOOGLE_APPLICATION_CREDENTIALS or install a CredResolver)"}), nil
			}
			return fn(args)
		}
	}
	return map[string]interpreter.Value{
		// fetch_authed is the sanctioned consumer as a PROVIDER METHOD:
		// it mints an identity token for the audience and issues the GET
		// with `Authorization: Bearer <tok>` in one call, so the raw
		// token never has to exist as a String value in Yoru code.
		// (Tokens are deliberately NOT strings: "Bearer " + tok is a
		// silent no-op at the evalInfix fall-through — see DECISIONS.md.)
		"fetch_authed": &interpreter.BuiltinVal{
			Name: "Cred.fetch_authed",
			Fn: withPoison(func(args []interpreter.Value) (interpreter.Value, error) {
				if len(args) < 1 || len(args) > 2 {
					return credErr(&CredError{Kind: CredErrBadArgs,
						Msg: "Cred.fetch_authed(url, audience?) takes a URL and an optional audience"}), nil
				}
				urlStr, ok := args[0].(*interpreter.StringVal)
				if !ok {
					return credErr(&CredError{Kind: CredErrBadArgs,
						Msg: "Cred.fetch_authed URL must be a String"}), nil
				}
				aud := urlStr.V // default: audience == URL host target
				if len(args) == 2 {
					audStr, ok := args[1].(*interpreter.StringVal)
					if !ok {
						return credErr(&CredError{Kind: CredErrBadArgs,
							Msg: "Cred.fetch_authed audience must be a String"}), nil
					}
					aud = audStr.V
				}
				tokVal, err := p.Methods()["identity_token"].(*interpreter.BuiltinVal).Fn([]interpreter.Value{&interpreter.StringVal{V: aud}})
				if err != nil {
					return tokVal, err
				}
				if enum, ok := tokVal.(*interpreter.EnumVal); ok && enum.Variant == "Err" {
					return tokVal, nil
				}
				tok := tokVal.(*interpreter.EnumVal).Fields["value"].(*interpreter.TokenVal)
				return httpGetWithToken(urlStr.V, tok), nil
			}),
		},
		"identity_token": &interpreter.BuiltinVal{
			Name: "Cred.identity_token",
			Fn: withPoison(func(args []interpreter.Value) (interpreter.Value, error) {
				aud, err := credStringArg(args, "Cred.identity_token(audience)")
				if err != nil {
					return err, nil
				}
				return p.mint("identity:"+aud, func() (interpreter.Value, *CredError) {
					raw, cerr := p.resolver.IdentityToken(aud)
					if cerr != nil {
						return nil, cerr
					}
					return &interpreter.TokenVal{V: raw}, nil
				})
			}),
		},
		"access_token": &interpreter.BuiltinVal{
			Name: "Cred.access_token",
			Fn: withPoison(func(args []interpreter.Value) (interpreter.Value, error) {
				scopes, err := credStringArg(args, "Cred.access_token(scopes)")
				if err != nil {
					return err, nil
				}
				return p.mint("access:"+scopes, func() (interpreter.Value, *CredError) {
					raw, cerr := p.resolver.AccessToken(scopes)
					if cerr != nil {
						return nil, cerr
					}
					return &interpreter.TokenVal{V: raw}, nil
				})
			}),
		},
		"secret": &interpreter.BuiltinVal{
			Name: "Cred.secret",
			Fn: withPoison(func(args []interpreter.Value) (interpreter.Value, error) {
				name, err := credStringArg(args, "Cred.secret(name)")
				if err != nil {
					return err, nil
				}
				// Secrets are NOT cached: unlike tokens they do not expire
				// on a known clock, and holding extra plaintext copies in
				// memory widens exactly the surface the opaque type exists
				// to narrow.
				raw, cerr := p.resolver.Secret(name)
				if cerr != nil {
					return credErr(cerr), nil
				}
				return interpreter.MakeOkResult(&interpreter.SecretVal{V: raw}), nil
			}),
		},
	}
}

// mint returns a cached value when fresh, otherwise calls the resolver
// once and caches the result. mintFn runs OUTSIDE the cache lock (review
// should-fix: holding the mutex across network I/O serializes all
// minting behind one slow endpoint); concurrent mints of the same key
// collapse to one resolver call via the in-flight map (single-flight).
func (p *CredProvider) mint(cacheKey string, mintFn func() (interpreter.Value, *CredError)) (interpreter.Value, error) {
	p.mu.Lock()
	if entry, ok := p.cache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		p.mu.Unlock()
		return interpreter.MakeOkResult(entry.value), nil
	}
	if call, ok := p.inflight[cacheKey]; ok {
		p.mu.Unlock()
		<-call.done
		if !call.ok {
			// Leader failed; this caller mints for itself (retry path).
			val, cerr := mintFn()
			if cerr != nil {
				return credErr(cerr), nil
			}
			return interpreter.MakeOkResult(val), nil
		}
		return interpreter.MakeOkResult(call.val), nil
	}
	call := &mintCall{done: make(chan struct{})}
	p.inflight[cacheKey] = call
	p.mu.Unlock()

	val, cerr := mintFn()

	p.mu.Lock()
	delete(p.inflight, cacheKey)
	if cerr == nil {
		p.cache[cacheKey] = credCacheEntry{value: val, expiresAt: time.Now().Add(p.TTL)}
	}
	p.mu.Unlock()

	if cerr != nil {
		close(call.done) // waiters take the self-mint retry path
		return credErr(cerr), nil
	}
	call.val, call.ok = val, true
	close(call.done)
	return interpreter.MakeOkResult(val), nil
}

type mintCall struct {
	done chan struct{}
	val  interpreter.Value
	ok   bool
}

func credStringArg(args []interpreter.Value, who string) (string, interpreter.Value) {
	if len(args) != 1 {
		return "", credErr(&CredError{Kind: CredErrBadArgs, Msg: who + " takes exactly one String argument"})
	}
	s, ok := args[0].(*interpreter.StringVal)
	if !ok {
		return "", credErr(&CredError{Kind: CredErrBadArgs, Msg: who + " argument must be a String"})
	}
	return s.V, nil
}

func credErr(e *CredError) interpreter.Value {
	return interpreter.MakeErrResult(e.Kind, fmt.Sprintf("%s", e.Msg))
}

// withPoison marks a provider whose DEPLOYMENT CONFIG failed to load:
// every method fails typed with the cause instead of the generic
// unconfigured message.
// httpGetWithToken performs the sanctioned credential consumption: a GET
// with `Authorization: Bearer <token>` — shaped with the same Response
// object HTTP.get returns. The raw token exists only inside this call.
func httpGetWithToken(url string, tok *interpreter.TokenVal) interpreter.Value {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return interpreter.MakeErrResult("http_request_failed", fmt.Sprintf("build request: %s", err))
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Authorization", "Bearer "+tok.V)
	resp, err := client.Do(req)
	if err != nil {
		return interpreter.MakeErrResult("http_request_failed", err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return interpreter.MakeErrResult("http_request_failed", fmt.Sprintf("read body: %s", err))
	}
	return interpreter.MakeOkResult(&interpreter.ObjectVal{
		TypeName: "Response",
		Fields: map[string]interpreter.Value{
			"status": &interpreter.IntVal{V: int64(resp.StatusCode)},
			"body":   &interpreter.StringVal{V: string(body)},
		},
	})
}

// identityTokenForTest and secretForTest expose the caching decision to
// tests without changing the Method surface.
func (p *CredProvider) identityTokenForTest(aud string) (interpreter.Value, *CredError) {
	v, err := p.mint("identity:"+aud, func() (interpreter.Value, *CredError) {
		raw, cerr := p.resolver.IdentityToken(aud)
		if cerr != nil {
			return nil, cerr
		}
		return &interpreter.TokenVal{V: raw}, nil
	})
	if err != nil {
		return nil, &CredError{Kind: CredErrResolverFailed, Msg: err.Error()}
	}
	enum := v.(*interpreter.EnumVal)
	if enum.Variant == "Err" {
		e := enum.Fields["error"].(*interpreter.ObjectVal)
		return nil, &CredError{Kind: e.Fields["kind"].(*interpreter.StringVal).V,
			Msg: e.Fields["message"].(*interpreter.StringVal).V}
	}
	return enum.Fields["value"], nil
}

func (p *CredProvider) secretForTest(name string) (interpreter.Value, *CredError) {
	raw, cerr := p.resolver.Secret(name)
	if cerr != nil {
		return nil, cerr
	}
	return &interpreter.SecretVal{V: raw}, nil
}
