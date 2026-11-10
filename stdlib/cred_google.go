package stdlib

// Google credential chain for the Cred effect (AGENT-SUBSTRATE §4.2:
// "Google only" first provider). Implemented directly over net/http
// against the OAuth2 token endpoint and the GCE metadata server — no
// cloud SDK dependency, consistent with the repo's dependency rule.
//
// The resolver is deployment config (§4.2: "configured outside the
// program"): GoogleCredResolverFromEnv picks the source from the
// environment, and tool code can only name an audience/scope/secret.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	googleTokenURL   = "https://oauth2.googleapis.com/token"
	googleSecretsURL = "https://secretmanager.googleapis.com/v1"
	googleMetadataID = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/identity"
	googleIAMURL     = "https://iamcredentials.googleapis.com/v1"
)

// GoogleCredConfig selects and parameterizes the credential source.
// Exactly one of the two sources is active:
//
//   - ADC (authorized_user): TokenURL+ClientID+ClientSecret+RefreshToken
//     set → refresh-token flow against the OAuth2 token endpoint.
//   - Metadata server: MetadataBase set (empty = GCE default) →
//     metadata identity endpoint. For secrets the ADC source is required.
type GoogleCredConfig struct {
	TokenURL     string // override for tests; default googleTokenURL
	SecretsURL   string // override for tests; default googleSecretsURL
	IAMURL       string // override for tests; default googleIAMURL
	ClientID     string
	ClientSecret string
	RefreshToken string

	MetadataBase string // override for tests; default GCE metadata host

	// Impersonate is the target service account for
	//   gcloud auth print-identity-token --impersonate-service-account=$SA --audiences=$AUD
	// (AGENT-SUBSTRATE §2: the exact shape every real session began with).
	// A refresh token cannot bind an arbitrary audience — the audience-carrying
	// identity token only exists via the IAM Credentials API's
	// generateIdToken, called WITH a delegating access token and gated by
	// iam.serviceAccounts.getAccessToken on the target SA. When set, this
	// path takes precedence over metadata and plain refresh minting.
	Impersonate string

	// Allowlist (AGENT-SUBSTRATE §4.2 end: "Scope belongs in the
	// capability, not the call" — deployed as resolver config). When a
	// list is non-nil, requests outside it fail CLOSED with the typed
	// kind before any network call. nil means unbounded (explicit opt-in,
	// e.g. local dev); an empty non-nil list denies everything.
	AllowedAudiences  []string
	AllowedScopes     []string
	AllowedSecrets    []string // secret-name prefixes, e.g. "projects/p1/secrets/"
	AllowAllAudiences bool     // escape hatch for the metadata path
}

// GoogleCredResolver implements CredResolver over Google endpoints.
type GoogleCredResolver struct {
	cfg    GoogleCredConfig
	client *http.Client
	poison string // non-empty: every call fails typed with this cause

	accMu       sync.Mutex
	accToken    string
	accTokenExp time.Time
}

// NewGoogleCredResolver builds a resolver with a 30s HTTP timeout.
func NewGoogleCredResolver(cfg GoogleCredConfig) *GoogleCredResolver {
	if cfg.TokenURL == "" {
		cfg.TokenURL = googleTokenURL
	}
	if cfg.SecretsURL == "" {
		cfg.SecretsURL = googleSecretsURL
	}
	if cfg.IAMURL == "" {
		cfg.IAMURL = googleIAMURL
	}
	// Hermetic-test seam: CI must never touch the real endpoints. These
	// are test-only overrides — production config stays in GoogleCredConfig.
	if u := os.Getenv("YORU_TEST_TOKEN_URL"); u != "" {
		cfg.TokenURL = u
	}
	if u := os.Getenv("YORU_TEST_METADATA_BASE"); u != "" {
		cfg.MetadataBase = u
	}
	if u := os.Getenv("YORU_TEST_SECRETS_URL"); u != "" {
		cfg.SecretsURL = u
	}
	if u := os.Getenv("YORU_TEST_IAM_URL"); u != "" {
		cfg.IAMURL = u
	}
	return &GoogleCredResolver{
		cfg:    cfg,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// GoogleCredResolverFromEnv derives the config from the environment:
// GOOGLE_APPLICATION_CREDENTIALS pointing at an authorized_user ADC file,
// or the GCE metadata server when running on Google compute. Returns nil
// when no source is present so InstallAll can skip the provider.
func GoogleCredResolverFromEnv() *GoogleCredResolver {
	if path := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return poisonedGoogleResolver(path, "unreadable: "+err.Error())
		}
		var adc struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
			RefreshToken string `json:"refresh_token"`
			Type         string `json:"type"`
		}
		if json.Unmarshal(raw, &adc) != nil {
			return poisonedGoogleResolver(path, "not valid JSON")
		}
		if adc.RefreshToken == "" {
			return poisonedGoogleResolver(path, "missing refresh_token (is this a service-account key, not authorized_user ADC?)")
		}
		return NewGoogleCredResolver(GoogleCredConfig{
			ClientID:     adc.ClientID,
			ClientSecret: adc.ClientSecret,
			RefreshToken: adc.RefreshToken,
			Impersonate:  os.Getenv("GOOGLE_IMPERSONATE_SERVICE_ACCOUNT"),
		})
	}
	// On GCE metadata resolution only succeeds at call time; installing
	// the provider optimistically is safe because failures are typed.
	return NewGoogleCredResolver(GoogleCredConfig{MetadataBase: ""})
}

// poisonedGoogleResolver returns a resolver whose every call fails with
// the CONSTRUCTION cause — the failedDBDriver precedent. ADC was
// configured, so "no resolver configured" would mislead the operator.
func poisonedGoogleResolver(path, cause string) *GoogleCredResolver {
	return &GoogleCredResolver{poison: "GOOGLE_APPLICATION_CREDENTIALS=" + path + " " + cause,
		client: &http.Client{Timeout: 30 * time.Second}}
}

func (g *GoogleCredResolver) IdentityToken(audience string) (string, *CredError) {
	if g.poison != "" {
		return "", &CredError{Kind: CredErrResolverUnconfigured, Msg: g.poison}
	}
	if cerr := g.checkAllowlist(g.cfg.AllowedAudiences, audience, CredErrAudienceNotAuth,
		"audience not authorized", g.cfg.AllowAllAudiences && g.cfg.RefreshToken == ""); cerr != nil {
		return "", cerr
	}
	// Impersonation first (§2 shape): requires a delegating credential.
	if g.cfg.Impersonate != "" {
		return g.impersonatedIdentityToken(audience)
	}
	if g.cfg.RefreshToken != "" {
		tok, err := g.mintToken(map[string]string{
			"grant_type":    "refresh_token",
			"client_id":     g.cfg.ClientID,
			"client_secret": g.cfg.ClientSecret,
			"refresh_token": g.cfg.RefreshToken,
			// audience is bound into the minted identity token
			"audience": audience,
		}, "id_token")
		if err != nil {
			return "", err
		}
		return tok, nil
	}
	base := g.cfg.MetadataBase
	if base == "" {
		base = googleMetadataID
	}
	req, err := http.NewRequest(http.MethodGet, base+"?audience="+url.QueryEscape(audience), nil)
	if err != nil {
		return "", credResolverErr("build metadata request: %w", err)
	}
	req.Header.Set("Metadata-Flavor", "Google")
	return g.doMetadata(req)
}

// impersonatedIdentityToken exchanges the deployment's own credential for
// an audience-carrying identity token of the target service account, via
// POST {IAM}/projects/-/serviceAccounts/{SA}:generateIdToken. The
// delegating access token comes from the ADC refresh flow; from the
// metadata server there is nothing to delegate FROM, so that combination
// fails typed rather than silently minting a non-impersonated token.
func (g *GoogleCredResolver) impersonatedIdentityToken(audience string) (string, *CredError) {
	if g.cfg.RefreshToken == "" {
		return "", &CredError{Kind: CredErrResolverUnconfigured,
			Msg: "impersonate requires delegating ADC credentials (GOOGLE_APPLICATION_CREDENTIALS with a refresh_token); the metadata server cannot mint another identity's token"}
	}
	delTok, cerr := g.mintToken(map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     g.cfg.ClientID,
		"client_secret": g.cfg.ClientSecret,
		"refresh_token": g.cfg.RefreshToken,
		// cloud-platform carries iam.serviceAccounts.getAccessToken —
		// the https://www.googleapis.com/auth/iam scope alone is rejected
		// with invalid_scope for authorized_user ADC refresh flows
		// (verified live against Google, 2026-09-28).
		"scope": "https://www.googleapis.com/auth/cloud-platform",
	}, "access_token")
	if cerr != nil {
		return "", cerr
	}
	body, _ := json.Marshal(map[string]any{
		"audience":     audience,
		"includeEmail": true,
	})
	url := g.cfg.IAMURL + "/projects/-/serviceAccounts/" + g.cfg.Impersonate + ":generateIdToken"
	req, rerr := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	if rerr != nil {
		return "", credResolverErr("build iam request: %w", rerr)
	}
	req.Header.Set("Authorization", "Bearer "+delTok)
	req.Header.Set("Content-Type", "application/json")
	resp, derr := g.client.Do(req)
	if derr != nil {
		return "", credResolverErr("iam request failed: %w", derr)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", credHTTPFailure("iamcredentials", resp.StatusCode, respBody)
	}
	var out struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(respBody, &out) != nil || out.Token == "" {
		return "", &CredError{Kind: CredErrResolverFailed, Msg: "iamcredentials response missing token"}
	}
	return out.Token, nil
}

func (g *GoogleCredResolver) AccessToken(scopes string) (string, *CredError) {
	if g.poison != "" {
		return "", &CredError{Kind: CredErrResolverUnconfigured, Msg: g.poison}
	}
	if cerr := g.checkAllowlist(g.cfg.AllowedScopes, scopes, CredErrScopesNotAuth,
		"scopes not authorized", false); cerr != nil {
		return "", cerr
	}
	if g.cfg.RefreshToken == "" {
		return "", &CredError{Kind: CredErrResolverUnconfigured,
			Msg: "access_token requires ADC credentials (GOOGLE_APPLICATION_CREDENTIALS); the metadata server only mints identity tokens"}
	}
	return g.mintToken(map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     g.cfg.ClientID,
		"client_secret": g.cfg.ClientSecret,
		"refresh_token": g.cfg.RefreshToken,
		"scope":         scopes,
	}, "access_token")
}

func (g *GoogleCredResolver) Secret(name string) (string, *CredError) {
	if g.poison != "" {
		return "", &CredError{Kind: CredErrResolverUnconfigured, Msg: g.poison}
	}
	if cerr := g.checkPrefixAllowlist(g.cfg.AllowedSecrets, name, CredErrSecretNotFound,
		"secret not authorized"); cerr != nil {
		return "", cerr
	}
	// Secret Manager via the ADC refresh token: exchange for an access
	// token (CACHED here — secrets are fetched often; the fetching TOKEN
	// is infra, not a per-call secret), then call the Secret Manager API.
	// Kept direct (no SDK). Does NOT go through the Yoru-visible access
	// token path or its allowlist: this token never reaches tool code.
	tok, cerr := g.infraAccessToken()
	if cerr != nil {
		return "", cerr
	}
	// name arrives as "projects/p/secrets/s" or bare "s"; bare names are
	// resolved against the quota project when present, else rejected.
	if !strings.Contains(name, "/") {
		proj := os.Getenv("GOOGLE_CLOUD_PROJECT")
		if proj == "" {
			return "", &CredError{Kind: CredErrBadArgs,
				Msg: "secret name must be fully qualified (projects/P/secrets/S) or GOOGLE_CLOUD_PROJECT must be set"}
		}
		name = "projects/" + proj + "/secrets/" + name
	}
	// path segment must be escaped so a name containing ? or # cannot
	// reshape the request (review nit: bounded impact, still wrong).
	sreq, serr := http.NewRequest(http.MethodGet,
		g.cfg.SecretsURL+"/"+url.PathEscape(name)+"/versions/latest:access", nil)
	if serr != nil {
		return "", credResolverErr("build secret request: %w", serr)
	}
	sreq.Header.Set("Authorization", "Bearer "+tok)
	resp, derr := g.client.Do(sreq)
	if derr != nil {
		return "", credResolverErr("secret request failed: %w", derr)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", credHTTPFailure("secret", resp.StatusCode, body)
	}
	var payload struct {
		Payload struct {
			Data string `json:"data"`
		} `json:"payload"`
	}
	if json.Unmarshal(body, &payload) != nil || payload.Payload.Data == "" {
		return "", &CredError{Kind: CredErrResolverFailed, Msg: "secret response missing payload.data"}
	}
	decoded, derr := base64Decode(payload.Payload.Data)
	if derr != nil {
		return "", &CredError{Kind: CredErrResolverFailed, Msg: "secret payload is not valid base64"}
	}
	return decoded, nil
}

// infraAccessToken mints (or reuses) the resolver's own cloud-platform
// access token for Secret Manager. Scoped to the resolver, hidden from
// tool code — not the Yoru-visible Cred.access_token.
func (g *GoogleCredResolver) infraAccessToken() (string, *CredError) {
	g.accMu.Lock()
	defer g.accMu.Unlock()
	if g.accToken != "" && time.Now().Before(g.accTokenExp) {
		return g.accToken, nil
	}
	tok, cerr := g.mintToken(map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     g.cfg.ClientID,
		"client_secret": g.cfg.ClientSecret,
		"refresh_token": g.cfg.RefreshToken,
		"scope":         "https://www.googleapis.com/auth/cloud-platform",
	}, "access_token")
	if cerr != nil {
		return "", cerr
	}
	g.accToken = tok
	g.accTokenExp = time.Now().Add(50 * time.Minute)
	return tok, nil
}

func (g *GoogleCredResolver) mintToken(form map[string]string, field string) (string, *CredError) {
	vals := url.Values{}
	for k, v := range form {
		vals.Set(k, v)
	}
	resp, err := g.client.PostForm(g.cfg.TokenURL, vals)
	if err != nil {
		return "", credResolverErr("token request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", credHTTPFailure("token", resp.StatusCode, body)
	}
	var tok struct {
		IDToken     string `json:"id_token"`
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(body, &tok) != nil {
		return "", &CredError{Kind: CredErrResolverFailed, Msg: "token response is not valid JSON"}
	}
	out := tok.IDToken
	if field == "access_token" {
		out = tok.AccessToken
	}
	if out == "" {
		return "", &CredError{Kind: CredErrResolverFailed, Msg: "token response missing " + field}
	}
	return out, nil
}

func (g *GoogleCredResolver) doMetadata(req *http.Request) (string, *CredError) {
	resp, err := g.client.Do(req)
	if err != nil {
		// The most common production miss: the metadata path is chosen
		// because no ADC was configured, and the caller is NOT inside GCP.
		// Say so — the raw url.Error tells an operator nothing.
		return "", &CredError{Kind: CredErrResolverFailed,
			Msg: "metadata server unreachable (" + err.Error() + "): the metadata server only exists inside GCP — outside GCP set GOOGLE_APPLICATION_CREDENTIALS (authorized_user ADC) and optionally GOOGLE_IMPERSONATE_SERVICE_ACCOUNT"}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", credHTTPFailure("metadata", resp.StatusCode, body)
	}
	tok := strings.TrimSpace(string(body))
	if tok == "" {
		return "", &CredError{Kind: CredErrResolverFailed, Msg: "metadata returned an empty identity token"}
	}
	return tok, nil
}

func credResolverErr(format string, err error) *CredError {
	return &CredError{Kind: CredErrResolverFailed, Msg: fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), err)}
}

// checkAllowlist fails closed: a nil list is unbounded ONLY when the
// caller explicitly passes allowEmptyUnbounded (the metadata-server path
// with AllowAllAudiences); otherwise nil is also unbounded for
// back-compat with dev configs, but empty non-nil denies all.
func (g *GoogleCredResolver) checkAllowlist(list []string, value, kind, what string, unbounded bool) *CredError {
	if list == nil && unbounded {
		return nil
	}
	if list == nil {
		return nil // back-compat: no allowlist configured = unbounded
	}
	for _, a := range list {
		if a == value {
			return nil
		}
	}
	return &CredError{Kind: kind, Msg: fmt.Sprintf("%s: %s (allowed: %v)", what, value, list)}
}

func (g *GoogleCredResolver) checkPrefixAllowlist(prefixes []string, name, kind, what string) *CredError {
	if prefixes == nil {
		return nil
	}
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return nil
		}
	}
	return &CredError{Kind: kind, Msg: fmt.Sprintf("%s: %s (allowed prefixes: %v)", what, name, prefixes)}
}

func credHTTPFailure(what string, status int, body []byte) *CredError {
	var gerr struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	detail := strings.TrimSpace(string(body))
	if json.Unmarshal(body, &gerr) == nil && gerr.ErrorDescription != "" {
		detail = gerr.ErrorDescription
	} else if json.Unmarshal(body, &gerr) == nil && gerr.Error != "" {
		detail = gerr.Error
	}
	return &CredError{Kind: CredErrResolverFailed,
		Msg: fmt.Sprintf("%s endpoint returned %d: %s", what, status, detail)}
}

func base64Decode(s string) (string, error) {
	// Secret Manager payloads are base64 std with padding.
	out, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", errors.New("base64")
	}
	return string(out), nil
}
