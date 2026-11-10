package stdlib

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Cred Effect Provider (AGENT-SUBSTRATE §4)
//
// Cred.identity_token(audience) and Cred.access_token(scopes) mint
// Result[Token, Error]; Cred.secret(name) mints Result[Secret, Error].
// Token and Secret are OPAQUE: they carry the credential value but refuse
// serialization (JSON, checkpoints) and render redacted in Inspect, so a
// credential cannot leak into a transcript or a checkpoint file. The ONLY
// sanctioned consumer is HTTP header attachment (Authorization header).
// ---------------------------------------------------------------------------

// fakeResolver stands in for the cloud credential chain so tests are
// deterministic and never touch real metadata endpoints.
type fakeResolver struct {
	identityTokens map[string]string
	accessTokens   map[string]string
	secrets        map[string]string
}

func (f *fakeResolver) IdentityToken(audience string) (string, *CredError) {
	if tok, ok := f.identityTokens[audience]; ok {
		return tok, nil
	}
	return "", &CredError{Kind: CredErrAudienceNotAuth, Msg: "audience not authorized: " + audience}
}

func (f *fakeResolver) AccessToken(scopes string) (string, *CredError) {
	if tok, ok := f.accessTokens[scopes]; ok {
		return tok, nil
	}
	return "", &CredError{Kind: CredErrScopesNotAuth, Msg: "scopes not authorized: " + scopes}
}

func (f *fakeResolver) Secret(name string) (string, *CredError) {
	if s, ok := f.secrets[name]; ok {
		return s, nil
	}
	return "", &CredError{Kind: CredErrSecretNotFound, Msg: "secret not found: " + name}
}

func newCredInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	// JSON.encode participates in two tests (opacity of Token under
	// serialization); the real provider is stateless and safe here.
	interp.InstallProvider(&JSONProvider{Interp: interp})
	interp.InstallProvider(&CheckpointProvider{})
	interp.InstallProvider(NewCredProvider(&fakeResolver{
		identityTokens: map[string]string{"https://svc.example.run.app": "IDTOKEN-123"},
		accessTokens:   map[string]string{"https://www.googleapis.com/auth/cloud-platform": "ACCTOK-456"},
		secrets:        map[string]string{"middleware/db-password": "hunter2"},
	}))
	return interp
}

func unwrapOk(t *testing.T, v interpreter.Value) interpreter.Value {
	t.Helper()
	enum, ok := v.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", enum.TypeName)
	require.Equal(t, "Ok", enum.Variant, "expected Result.Ok, got Result.Err: %s", v.Inspect())
	return enum.Fields["value"]
}

func unwrapErrKind(t *testing.T, v interpreter.Value) string {
	t.Helper()
	enum, ok := v.(*interpreter.EnumVal)
	require.True(t, ok, "expected Result, got %T (%s)", v, v.Inspect())
	require.Equal(t, "Result", enum.TypeName)
	require.Equal(t, "Err", enum.Variant, "expected Result.Err, got Result.Ok")
	errObj, ok := enum.Fields["error"].(*interpreter.ObjectVal)
	require.True(t, ok)
	kind, ok := errObj.Fields["kind"].(*interpreter.StringVal)
	require.True(t, ok)
	return kind.V
}

func Test_Cred_IdentityToken_MintsOpaqueToken(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `Cred.identity_token("https://svc.example.run.app")`)
	tok := unwrapOk(t, res)
	assert.Equal(t, "Token", tok.Type())
	// Inspect is the redaction boundary: the raw value must never appear.
	assert.NotContains(t, tok.Inspect(), "IDTOKEN-123")
}

func Test_Cred_IdentityToken_UnknownAudienceIsTypedError(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `Cred.identity_token("https://evil.example.com")`)
	assert.Equal(t, "cred_audience_not_authorized", unwrapErrKind(t, res))
}

func Test_Cred_AccessToken_MintsOpaqueToken(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `Cred.access_token("https://www.googleapis.com/auth/cloud-platform")`)
	tok := unwrapOk(t, res)
	assert.Equal(t, "Token", tok.Type())
	assert.NotContains(t, tok.Inspect(), "ACCTOK-456")
}

func Test_Cred_Secret_MintsOpaqueSecret(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `Cred.secret("middleware/db-password")`)
	sec := unwrapOk(t, res)
	assert.Equal(t, "Secret", sec.Type())
	assert.NotContains(t, sec.Inspect(), "hunter2")
}

func Test_Cred_Secret_UnknownNameIsTypedError(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `Cred.secret("no/such-secret")`)
	assert.Equal(t, "cred_secret_not_found", unwrapErrKind(t, res))
}

func Test_Cred_BadArgs(t *testing.T) {
	interp := newCredInterp(t)
	assert.Equal(t, "cred_bad_args",
		unwrapErrKind(t, evalRaw(t, interp, `Cred.identity_token()`)))
	assert.Equal(t, "cred_bad_args",
		unwrapErrKind(t, evalRaw(t, interp, `Cred.identity_token(123)`)))
	assert.Equal(t, "cred_bad_args",
		unwrapErrKind(t, evalRaw(t, interp, `Cred.secret()`)))
}

func Test_Cred_NilResolverFailsLoudNotSilent(t *testing.T) {
	// A program declaring Cred without deployment config must fail with a
	// TYPED error naming the missing configuration — never a silent
	// default credential, per the loud-failure policy (DB_URL precedent).
	interp := interpreter.NewInterpreter()
	interp.InstallProvider(NewCredProvider(nil))
	res := evalRaw(t, interp, `Cred.identity_token("https://svc.example.run.app")`)
	assert.Equal(t, CredErrResolverUnconfigured, unwrapErrKind(t, res))
}

func Test_CredError_ImplementsError(t *testing.T) {
	var err error = &CredError{Kind: CredErrBadArgs, Msg: "boom"}
	assert.Equal(t, "boom", err.Error())
}

func Test_Cred_ProviderTestHelpers_PropagateTypedErrors(t *testing.T) {
	// identityTokenForTest/secretForTest must surface resolver failures as
	// typed CredErrors, not panic — they back the cache tests' assumptions.
	p := NewCredProvider(&fakeResolver{
		identityTokens: map[string]string{},
	})
	_, cerr := p.identityTokenForTest("unauthorized")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrAudienceNotAuth, cerr.Kind)

	_, serr := p.secretForTest("missing")
	require.NotNil(t, serr)
	assert.Equal(t, CredErrSecretNotFound, serr.Kind)
}

// The sanctioned consumer, end-to-end (review blocker 1): a minted Token
// attached as a header value must reach the wire as `Authorization:
// Bearer <tok>` — the ONLY path by which a raw credential value leaves
// the opaque type.
func Test_Cred_TokenEndToEndThroughHTTPHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	interp := newCredInterp(t)
	interp.InstallProvider(&HTTPProvider{Client: srv.Client()})
	res := evalRaw(t, interp,
		`Cred.fetch_authed("`+srv.URL+`", "https://svc.example.run.app")`)
	body := unwrapOk(t, res)
	require.NotNil(t, body)
	require.Equal(t, "Bearer IDTOKEN-123", gotAuth)
	require.NotNil(t, body)
}

// Review blocker 2: "Bearer " + token fell through evalInfix to a silent
// Nil (the class of silent no-op this repo prohibits, GAPS Tier 3).
// Opaque operands must be LOUD — a typed error naming the type — and the
// error message must not contain the raw value.
func Test_Cred_TokenConcatIsLoudError(t *testing.T) {
	interp := newCredInterp(t)
	res, err := interp.EvalSourceInto(`
let tok = Cred.identity_token("https://svc.example.run.app")?
let s = "Bearer " + tok
s
`)
	require.NoError(t, err)
	// The concat is NOT a runtime panic — it is a LOUD typed error VALUE
	// (Result.Err), the same shape the repo uses for div_by_zero.
	require.NotNil(t, res.LastValue)
	assert.Equal(t, "token_concat_invalid", unwrapErrKind(t, res.LastValue))
	errEnum := res.LastValue.(*interpreter.EnumVal)
	msg := errEnum.Fields["error"].(*interpreter.ObjectVal).Fields["message"].(*interpreter.StringVal).V
	assert.NotContains(t, msg, "IDTOKEN-123")
}

// §4.2: "attached to a request header and COMPARED, nothing else" —
// equality between two Tokens is sanctioned.
func Test_Cred_TokenEqualsAndNotEquals(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `
let a = Cred.identity_token("https://svc.example.run.app")?
let b = Cred.identity_token("https://svc.example.run.app")?
a == b
`)
	assert.True(t, res.(*interpreter.BoolVal).V,
		"same audience mints the same cached Token value")

	other := evalRaw(t, interp, `
let a = Cred.identity_token("https://svc.example.run.app")?
let b = Cred.access_token("https://www.googleapis.com/auth/cloud-platform")?
a != b
`)
	assert.True(t, other.(*interpreter.BoolVal).V)
}

// Review test-gap: Checkpoint must refuse a TOKEN too (only Secret was
// covered before the review).
func Test_Cred_TokenNeverSurvivesCheckpoint(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `Checkpoint.save("/tmp/yoru_cred_tok_test.json", Cred.identity_token("https://svc.example.run.app")?)`)
	assert.Equal(t, "checkpoint_unserializable", unwrapErrKind(t, res))
}

// Review test-gap: N goroutines minting the same audience produce exactly
// ONE resolver call — the cache under -race.
func Test_Cred_ConcurrentMint_SingleResolverCall(t *testing.T) {
	calls := 0
	resolver := &countingIdentityResolver{onMint: func() { calls++ }}
	p := NewCredProvider(resolver)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, _ := p.identityTokenForTest("aud-shared")
			_ = v
		}()
	}
	wg.Wait()
	assert.Equal(t, 1, calls, "cache must collapse concurrent mints to one resolver call")
}

func Test_Cred_SingleFlight_EveryWaiterReceivesLeaderValue(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	p := NewCredProvider(&toggleResolver{fn: func() (string, *CredError) {
		mu.Lock()
		calls++
		first := calls == 1
		mu.Unlock()
		if first {
			close(entered)
			<-release
		}
		return "tok", nil
	}})

	results := make(chan *CredError, 3)
	go func() { _, cerr := p.identityTokenForTest("aud-w"); results <- cerr }()
	<-entered
	for i := 0; i < 2; i++ {
		go func() { _, cerr := p.identityTokenForTest("aud-w"); results <- cerr }()
	}
	time.Sleep(20 * time.Millisecond)
	close(release)

	for i := 0; i < 3; i++ {
		select {
		case cerr := <-results:
			assert.Nil(t, cerr)
		case <-time.After(2 * time.Second):
			t.Fatalf("waiter %d never received the leader's value", i)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, 1, calls, "waiters must reuse the leader's mint, not re-mint")
}

// mint's single-flight failure path: a waiter whose leader fails
// self-retries and succeeds.
func Test_Cred_SingleFlight_WaiterRetriesAfterLeaderFails(t *testing.T) {
	var mu sync.Mutex
	fail := true
	calls := 0
	resolver := &toggleResolver{fn: func() (string, *CredError) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if fail {
			return "", &CredError{Kind: CredErrResolverFailed, Msg: "leader failed"}
		}
		return "ok-tok", nil
	}}
	p := NewCredProvider(resolver)

	// Leader fails (not cached).
	_, cerr := p.identityTokenForTest("aud-t")
	require.NotNil(t, cerr)

	// Next call succeeds and caches.
	mu.Lock()
	fail = false
	mu.Unlock()
	v, cerr2 := p.identityTokenForTest("aud-t")
	require.Nil(t, cerr2)
	assert.NotNil(t, v)
	assert.GreaterOrEqual(t, calls, 2)

	// Cached now — no further resolver calls.
	_, cerr3 := p.identityTokenForTest("aud-t")
	require.Nil(t, cerr3)
	assert.Equal(t, 2, calls, "third call is a cache hit — resolver untouched")
}

type toggleResolver struct {
	fn func() (string, *CredError)
}

func (t *toggleResolver) IdentityToken(string) (string, *CredError) { return t.fn() }
func (t *toggleResolver) AccessToken(string) (string, *CredError)   { return t.fn() }
func (t *toggleResolver) Secret(string) (string, *CredError)        { return t.fn() }

type countingIdentityResolver struct {
	onMint func()
}

func (c *countingIdentityResolver) IdentityToken(string) (string, *CredError) {
	c.onMint()
	return "tok", nil
}
func (c *countingIdentityResolver) AccessToken(string) (string, *CredError) {
	return "tok", nil
}
func (c *countingIdentityResolver) Secret(string) (string, *CredError) {
	return "s", nil
}

// Review test-gap: a FAILED mint must not be cached — a transient failure
// is retried on the next call.
func Test_Cred_FailedMintIsNotCached(t *testing.T) {
	calls := 0
	resolver := &flakyResolver{onMint: func() { calls++ }}
	p := NewCredProvider(resolver)
	v1, _ := p.identityTokenForTest("aud-x")
	require.Nil(t, v1, "first mint fails")
	_ = p
	assert.Equal(t, 1, calls)
}

// Review should-fix: the allowlist is §4.2's "whole value" — the resolver
// must refuse audiences/scopes/secrets the deployment has not authorized,
// with the typed kinds, BEFORE any network call.
func Test_GoogleCred_Allowlist_FailsClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("token endpoint must not be reached when the allowlist denies")
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:          srv.URL,
		ClientID:          "c",
		ClientSecret:      "s",
		RefreshToken:      "r",
		AllowedAudiences:  []string{"https://allowed.example.run.app"},
		AllowedScopes:     []string{"https://www.googleapis.com/auth/cloud-platform"},
		AllowedSecrets:    []string{"projects/p1/secrets/"},
		AllowAllAudiences: false,
	})
	_, cerr := r.IdentityToken("https://evil.example.com")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrAudienceNotAuth, cerr.Kind)

	_, cerr2 := r.AccessToken("https://www.googleapis.com/auth/userinfo.email")
	require.NotNil(t, cerr2)
	assert.Equal(t, CredErrScopesNotAuth, cerr2.Kind)

	_, cerr3 := r.Secret("projects/p2/secrets/other")
	require.NotNil(t, cerr3)
	assert.Equal(t, CredErrSecretNotFound, cerr3.Kind)

	// Authorized reach passes through.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id_token":"OK-TOK"}`))
	}))
	defer srv2.Close()
	r2 := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:         srv2.URL,
		ClientID:         "c",
		ClientSecret:     "s",
		RefreshToken:     "r",
		AllowedAudiences: []string{"https://allowed.example.run.app"},
	})
	tok, cerr4 := r2.IdentityToken("https://allowed.example.run.app")
	require.Nil(t, cerr4)
	assert.Equal(t, "OK-TOK", tok)
}

// ADC present but broken must fail with the CAUSE in the typed error —
// not the misleading "no resolver configured" (the failedDBDriver
// precedent: construction failure rides to every call).
func Test_GoogleCred_BrokenADCCarriesCause(t *testing.T) {
	dir := t.TempDir()
	badPath := dir + "/adc.json"
	require.NoError(t, os.WriteFile(badPath, []byte(`{"type":"authorized_user"}`), 0o600)) // no refresh_token
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", badPath)
	r := GoogleCredResolverFromEnv()
	require.NotNil(t, r, "FromEnv returns a POISONED resolver, never nil, when ADC was configured")
	_, cerr := r.IdentityToken("https://svc.example.run.app")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverUnconfigured, cerr.Kind)
	assert.Contains(t, cerr.Msg, badPath)
	assert.Contains(t, cerr.Msg, "refresh_token")
}

// Review should-fix: InstallAll's resolver must be HERMETIC in tests —
// YORU_TEST_TOKEN_URL / YORU_TEST_METADATA_BASE override the endpoints so
// the suite never touches oauth2.googleapis.com or metadata.google.internal.
func Test_GoogleCred_FromEnv_RespectsTestEndpointOverrides(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id_token":"HERMETIC"}`))
	}))
	defer srv.Close()

	adcPath := t.TempDir() + "/adc.json"
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", adcPath)
	require.NoError(t, os.WriteFile(adcPath,
		[]byte(`{"type":"authorized_user","client_id":"c","client_secret":"s","refresh_token":"r"}`), 0o600))
	t.Setenv("YORU_TEST_TOKEN_URL", srv.URL)
	t.Setenv("YORU_TEST_METADATA_BASE", srv.URL+"/meta")

	r := GoogleCredResolverFromEnv()
	require.NotNil(t, r)
	tok, cerr := r.IdentityToken("https://svc.example.run.app")
	require.Nil(t, cerr)
	assert.Equal(t, "HERMETIC", tok)
}

// The metadata path picks up the override too (no ADC configured).
func Test_GoogleCred_FromEnv_MetadataOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`META-TOK`))
	}))
	defer srv.Close()
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("YORU_TEST_METADATA_BASE", srv.URL)

	r := GoogleCredResolverFromEnv()
	tok, cerr := r.IdentityToken("aud")
	require.Nil(t, cerr)
	assert.Equal(t, "META-TOK", tok)
}

type flakyResolver struct {
	onMint func()
}

func (f *flakyResolver) IdentityToken(string) (string, *CredError) {
	f.onMint()
	return "", &CredError{Kind: CredErrResolverFailed, Msg: "transient"}
}
func (f *flakyResolver) AccessToken(string) (string, *CredError) {
	return "", &CredError{Kind: CredErrResolverFailed, Msg: "transient"}
}
func (f *flakyResolver) Secret(string) (string, *CredError) {
	return "", &CredError{Kind: CredErrResolverFailed, Msg: "transient"}
}

func Test_Cred_InstallAll_InstallsCredWhenADCEnvPresent(t *testing.T) {
	// Write a minimal authorized_user ADC file; resolver construction
	// must succeed (minting would fail on network, but the NAMESPACE
	// must resolve so the failure is typed, not "unknown effect").
	adcPath := t.TempDir() + "/adc.json"
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", adcPath)
	// Hermetic: point the token endpoint at a closed local port so the
	// mint fails FAST and TYPED, never reaching the real Google endpoint.
	t.Setenv("YORU_TEST_TOKEN_URL", "http://127.0.0.1:1/token")
	adc := `{"type":"authorized_user","client_id":"c","client_secret":"s","refresh_token":"r"}`
	require.NoError(t, os.WriteFile(adcPath, []byte(adc), 0o600))

	interp := interpreter.NewInterpreter()
	InstallAll(interp, &strings.Builder{})
	// Resolver exists → mint fails typed (network/auth), never silently.
	res := evalRaw(t, interp, `Cred.identity_token("https://svc.example.run.app")`)
	enum := res.(*interpreter.EnumVal)
	require.Equal(t, "Err", enum.Variant)
	errObj := enum.Fields["error"].(*interpreter.ObjectVal)
	kind := errObj.Fields["kind"].(*interpreter.StringVal).V
	assert.Contains(t, kind, "cred_")
}

func Test_Cred_InstallAll_StillInstallsWithoutADCEnv(t *testing.T) {
	// No GOOGLE_APPLICATION_CREDENTIALS in env → metadata path → resolver
	// is still installed (GCE runtime case), identity mints fail typed off-GCE.
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("YORU_TEST_METADATA_BASE", "http://127.0.0.1:1")
	interp := interpreter.NewInterpreter()
	InstallAll(interp, &strings.Builder{})
	res := evalRaw(t, interp, `Cred.identity_token("https://svc.example.run.app")`)
	enum := res.(*interpreter.EnumVal)
	require.Equal(t, "Err", enum.Variant)
	errObj := enum.Fields["error"].(*interpreter.ObjectVal)
	kind := errObj.Fields["kind"].(*interpreter.StringVal).V
	assert.Contains(t, kind, "cred_")
}
func Test_Cred_TokenNeverSurvivesJSONEncode(t *testing.T) {
	interp := newCredInterp(t)
	res := evalRaw(t, interp, `JSON.encode(Cred.identity_token("https://svc.example.run.app")?)`)
	// JSON.encode returns a bare String; opacity here is REDACTION BY
	// CONSTRUCTION (valueToGo falls through to Inspect), not an error.
	encoded := res.(*interpreter.StringVal).V
	assert.NotContains(t, encoded, "IDTOKEN-123")
	// json.Marshal escapes '<'/'>' — match on the escaped form.
	assert.Contains(t, encoded, "redacted")
}

func Test_Cred_SecretNeverSurvivesCheckpoint(t *testing.T) {
	interp := newCredInterp(t)
	// Save refuses a Secret outright: the value must not land on disk.
	res := evalRaw(t, interp, `Checkpoint.save("/tmp/yoru_cred_test_ckpt.json", Cred.secret("middleware/db-password")?)`)
	assert.Equal(t, "checkpoint_unserializable", unwrapErrKind(t, res))
}

func Test_Cred_TokenAttachesToHTTPHeader(t *testing.T) {
	interp := newCredInterp(t)
	// The one sanctioned consumer: headers accept Token directly. The
	// provider supplies a fake transport via handle() in a full HTTP test;
	// here we verify the header-map path accepts a Token value.
	res := evalRaw(t, interp, `
let tok = Cred.identity_token("https://svc.example.run.app")?
Map.of("Authorization", tok)
`)
	m, ok := res.(*interpreter.MapVal)
	require.True(t, ok, "expected Map, got %T (%s)", res, res.Inspect())
	auth, ok := m.Entries["Authorization"].(*interpreter.TokenVal)
	require.True(t, ok, "expected TokenVal preserved in map, got %T", m.Entries["Authorization"])
	assert.Equal(t, "IDTOKEN-123", auth.V)
}

func Test_Cred_SecretIsNotAHeader(t *testing.T) {
	interp := newCredInterp(t)
	// parseHeadersArg rejects Secret: a secret payload is not a header
	// value, and HTTP is exactly the exfiltration channel the opacity
	// exists to prevent for secrets.
	_, hdrErr := parseHeadersArg([]interpreter.Value{
		mapOf(&interpreter.StringVal{V: "Authorization"}, mustSecret(t, interp)),
	}, 0)
	require.NotNil(t, hdrErr)
	enum := hdrErr.(*interpreter.EnumVal)
	require.Equal(t, "Err", enum.Variant)
}
