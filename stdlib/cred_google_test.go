package stdlib

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// Google credential chain (AGENT-SUBSTRATE §4.2: "Google only" first
// provider). Implemented over net/http against the OAuth2 token endpoint
// and the GCE metadata server — NO cloud SDK dependency. The resolver is
// deployment config: which token source to use is decided outside the
// program, never by tool arguments.
// ---------------------------------------------------------------------------

func Test_GoogleCred_ADCRefreshToken_MintsIdentityToken(t *testing.T) {
	var gotForm string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.Form.Get("grant_type")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id_token":"IDT-909","access_token":"ACC-909","expires_in":3600}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	tok, cerr := r.IdentityToken("https://svc.example.run.app")
	require.Nil(t, cerr)
	assert.Equal(t, "IDT-909", tok)
	assert.Equal(t, "refresh_token", gotForm)
}

func Test_GoogleCred_ADCRefreshToken_MintsAccessTokenWithScopes(t *testing.T) {
	var gotScope string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotScope = r.Form.Get("scope")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"ACC-1","expires_in":3600}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	tok, cerr := r.AccessToken("https://www.googleapis.com/auth/cloud-platform")
	require.Nil(t, cerr)
	assert.Equal(t, "ACC-1", tok)
	assert.Equal(t, "https://www.googleapis.com/auth/cloud-platform", gotScope)
}

func Test_GoogleCred_MetadataServer_IdentityToken(t *testing.T) {
	var gotAud string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET", r.Method)
		gotAud = r.URL.Query().Get("audience")
		assert.Equal(t, "Google", r.Header.Get("Metadata-Flavor"))
		_, _ = w.Write([]byte(`IDT-META`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{MetadataBase: srv.URL})
	tok, cerr := r.IdentityToken("https://svc.example.run.app")
	require.Nil(t, cerr)
	assert.Equal(t, "IDT-META", tok)
	assert.Equal(t, "https://svc.example.run.app", gotAud)
}

// Impersonation path (AGENT-SUBSTRATE §2 evidence: the real session began
// every operation with
//
//	gcloud auth print-identity-token --impersonate-service-account=$SA --audiences=$AUD
//
// which is the IAM Credentials API, NOT the metadata server and NOT a
// refresh-token mint: a refresh token cannot bind an arbitrary audience —
// that is why gcloud goes through iamcredentials for --audiences).
func Test_GoogleCred_ImpersonatedIdentityToken(t *testing.T) {
	var authHeader, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"DELEG-ACC","expires_in":3600}`))
			return
		}
		// iamcredentials path
		authHeader = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		assert.Equal(t, "POST", r.Method)
		assert.Contains(t, r.URL.Path, "serviceAccounts/sa-to-impersonate@proj.iam.gserviceaccount.com:generateIdToken")
		_, _ = w.Write([]byte(`{"token":"IMP-ID-TOK-77"}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL + "/token",
		IAMURL:       srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
		Impersonate:  "sa-to-impersonate@proj.iam.gserviceaccount.com",
	})
	tok, cerr := r.IdentityToken("https://middleware-xyz.run.app")
	require.Nil(t, cerr)
	assert.Equal(t, "IMP-ID-TOK-77", tok)
	assert.Equal(t, "Bearer DELEG-ACC", authHeader)
	assert.Contains(t, body, `"audience":"https://middleware-xyz.run.app"`)
	assert.Contains(t, body, `"includeEmail":true`)
}

// Impersonation allowlist: audiences check runs BEFORE any network call,
// same as every other path.
func Test_GoogleCred_Impersonated_AllowlistStillApplies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("network must not be touched when the allowlist denies")
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:         srv.URL,
		IAMURL:           srv.URL,
		ClientID:         "c",
		ClientSecret:     "s",
		RefreshToken:     "r",
		Impersonate:      "sa@proj.iam.gserviceaccount.com",
		AllowedAudiences: []string{"https://allowed.run.app"},
	})
	_, cerr := r.IdentityToken("https://evil.example.com")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrAudienceNotAuth, cerr.Kind)
}

// Impersonation requires the delegating credential: with only the
// metadata server available there is no source of authority to delegate
// FROM — fail typed, loudly.
func Test_GoogleCred_Impersonated_RequiresDelegatingCred(t *testing.T) {
	r := NewGoogleCredResolver(GoogleCredConfig{
		IAMURL:       "http://127.0.0.1:1",
		MetadataBase: "http://127.0.0.1:1",
		Impersonate:  "sa@proj.iam.gserviceaccount.com",
	})
	_, cerr := r.IdentityToken("https://aud")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverUnconfigured, cerr.Kind)
}

// The GCP error body (permission denied on the SA, audience mismatch at
// Cloud Run) must surface its description so an operator can tell WHY.
func Test_GoogleCred_Impersonated_GCPErrorSurfaces(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"ACC"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Permission 'iam.serviceAccounts.getAccessToken' denied on serviceAccount sa@proj.iam.gserviceaccount.com"}}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL + "/token",
		IAMURL:       srv.URL,
		ClientID:     "c",
		ClientSecret: "s",
		RefreshToken: "r",
		Impersonate:  "sa@proj.iam.gserviceaccount.com",
	})
	_, cerr := r.IdentityToken("https://aud")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverFailed, cerr.Kind)
	assert.Contains(t, cerr.Msg, "getAccessToken")
}

// Impersonation arrives through DEPLOYMENT CONFIG (the same env surface
// as the rest of the resolver): GOOGLE_IMPERSONATE_SERVICE_ACCOUNT, the
// variable gcloud's ADC chain itself honors.
func Test_GoogleCred_FromEnv_ImpersonateEnvVar(t *testing.T) {
	var hitIAM bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"ACC"}`))
			return
		}
		hitIAM = true
		_, _ = w.Write([]byte(`{"token":"VIA-ENV"}`))
	}))
	defer srv.Close()

	adcPath := t.TempDir() + "/adc.json"
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", adcPath)
	require.NoError(t, os.WriteFile(adcPath,
		[]byte(`{"type":"authorized_user","client_id":"c","client_secret":"s","refresh_token":"r"}`), 0o600))
	t.Setenv("GOOGLE_IMPERSONATE_SERVICE_ACCOUNT", "sa@proj.iam.gserviceaccount.com")
	t.Setenv("YORU_TEST_TOKEN_URL", srv.URL+"/token")
	t.Setenv("YORU_TEST_IAM_URL", srv.URL)

	r := GoogleCredResolverFromEnv()
	tok, cerr := r.IdentityToken("https://svc.run.app")
	require.Nil(t, cerr)
	assert.Equal(t, "VIA-ENV", tok)
	assert.True(t, hitIAM, "impersonation must route through iamcredentials")
}

func Test_GoogleCred_HTTPFailureIsTyped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	_, cerr := r.IdentityToken("https://svc.example.run.app")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverFailed, cerr.Kind)
	assert.Contains(t, cerr.Msg, "invalid_grant")
}

func Test_GoogleCred_GCPErrorBodySurfacesKind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"access_denied","error_description":"Audience not allowed"}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	_, cerr := r.AccessToken("scope")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverFailed, cerr.Kind)
	assert.Contains(t, cerr.Msg, "Audience not allowed")
}

// REAL GOOGLE (env-gated): full impersonation round trip against live
// endpoints using the operator's own ADC + GOOGLE_IMPERSONATE_SERVICE_ACCOUNT.
// Skipped unless YORU_LIVE_GOOGLE=1 — CI never runs this.
func Test_LiveGoogle_ImpersonatedIdentityToken(t *testing.T) {
	if os.Getenv("YORU_LIVE_GOOGLE") != "1" {
		t.Skip("set YORU_LIVE_GOOGLE=1 with GOOGLE_APPLICATION_CREDENTIALS + GOOGLE_IMPERSONATE_SERVICE_ACCOUNT")
	}
	sa := os.Getenv("GOOGLE_IMPERSONATE_SERVICE_ACCOUNT")
	if sa == "" {
		t.Fatal("YORU_LIVE_GOOGLE=1 requires GOOGLE_IMPERSONATE_SERVICE_ACCOUNT")
	}
	r := GoogleCredResolverFromEnv()
	tok, cerr := r.IdentityToken("https://middleware-real-check.example.run.app")
	require.Nil(t, cerr, "live impersonation must mint")
	require.NotEmpty(t, tok)
	// Decode the payload locally (no network): claims prove the shape.
	parts := strings.Split(tok, ".")
	require.Len(t, parts, 3)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims map[string]any
	require.NoError(t, json.Unmarshal(payload, &claims))
	assert.Equal(t, "https://middleware-real-check.example.run.app", claims["aud"])
	assert.Contains(t, claims["email"], sa)
}

// Metadata unreachable (the outside-GCP case): the message must be CLEAN
// (no Go fmt verb leakage like %!w) and ACTIONABLE (name the fix). Found
// by a real user run: the resolver fell through to the metadata path with
// no ADC configured and the message dumped a raw url.Error struct.
func Test_GoogleCred_MetadataUnreachable_CleanActionableMessage(t *testing.T) {
	r := NewGoogleCredResolver(GoogleCredConfig{MetadataBase: "http://127.0.0.1:1"})
	_, cerr := r.IdentityToken("https://svc.example.run.app")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverFailed, cerr.Kind)
	assert.NotContains(t, cerr.Msg, "%!w", "fmt verb leakage")
	assert.NotContains(t, cerr.Msg, "0x", "no pointer dumps")
	assert.Contains(t, cerr.Msg, "metadata server only exists inside GCP")
	assert.Contains(t, cerr.Msg, "GOOGLE_APPLICATION_CREDENTIALS")
}

// Same hygiene for the token endpoint's transport failures.
func Test_GoogleCred_TokenTransportError_CleanMessage(t *testing.T) {
	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     "http://127.0.0.1:1/token",
		ClientID:     "c",
		ClientSecret: "s",
		RefreshToken: "r",
	})
	_, cerr := r.IdentityToken("https://aud")
	require.NotNil(t, cerr)
	assert.NotContains(t, cerr.Msg, "%!w")
	assert.NotContains(t, cerr.Msg, "0x")
}

func Test_GoogleCred_Secret_FullFlow(t *testing.T) {
	// Token endpoint first, then Secret Manager — same server, path switch.
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "" {
			_, _ = w.Write([]byte(`{"access_token":"ACC-77","expires_in":3600}`))
			return
		}
		authHeader = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"payload":{"data":"` + base64.StdEncoding.EncodeToString([]byte("hunter2")) + `"}}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL + "/token",
		SecretsURL:   srv.URL + "/v1",
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	// Fully-qualified name → direct fetch.
	s, cerr := r.Secret("projects/p1/secrets/db-password")
	require.Nil(t, cerr)
	assert.Equal(t, "hunter2", s)
	assert.Equal(t, "Bearer ACC-77", authHeader)

	// Bare name + GOOGLE_CLOUD_PROJECT → qualified against the project.
	t.Setenv("GOOGLE_CLOUD_PROJECT", "proj9")
	s2, cerr2 := r.Secret("api-key")
	require.Nil(t, cerr2)
	assert.Equal(t, "hunter2", s2)

	// Bare name without project → typed bad-args, loud.
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	_, cerr3 := r.Secret("api-key")
	require.NotNil(t, cerr3)
	assert.Equal(t, CredErrBadArgs, cerr3.Kind)
}

func Test_GoogleCred_Secret_HTTPFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "" {
			_, _ = w.Write([]byte(`{"access_token":"ACC-77"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"NOT_FOUND","error_description":"Secret not found"}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		SecretsURL:   srv.URL + "/v1",
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	_, cerr := r.Secret("projects/p/secrets/missing")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverFailed, cerr.Kind)
	assert.Contains(t, cerr.Msg, "Secret not found")
}

func Test_GoogleCred_AccessToken_RequiresADC(t *testing.T) {
	r := NewGoogleCredResolver(GoogleCredConfig{MetadataBase: "http://127.0.0.1:1"})
	_, cerr := r.AccessToken("scope")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverUnconfigured, cerr.Kind)
}

func Test_GoogleCred_Secret_InvalidBase64Payload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "" {
			_, _ = w.Write([]byte(`{"access_token":"ACC-77"}`))
			return
		}
		_, _ = w.Write([]byte(`{"payload":{"data":"!!!not-base64!!!"}}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		SecretsURL:   srv.URL + "/v1",
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	_, cerr := r.Secret("projects/p/secrets/broken")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverFailed, cerr.Kind)
	assert.Contains(t, cerr.Msg, "not valid base64")
}

// Review should-fix: Cred.secret must NOT re-mint an access token on
// every call — the resolver caches its cloud-platform token (secrets
// themselves stay uncached; the TOKEN for fetching them is infra).
func Test_GoogleCred_Secret_ReusesAccessToken(t *testing.T) {
	tokenCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "" {
			tokenCalls++
			_, _ = w.Write([]byte(`{"access_token":"ACC-REUSE"}`))
			return
		}
		_, _ = w.Write([]byte(`{"payload":{"data":"dg=="}}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		SecretsURL:   srv.URL + "/v1",
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	_, cerr := r.Secret("projects/p/secrets/a")
	require.Nil(t, cerr)
	_, cerr2 := r.Secret("projects/p/secrets/b")
	require.Nil(t, cerr2)
	assert.Equal(t, 1, tokenCalls, "second secret fetch must reuse the cached access token")
}

// ADC configured but broken → POISONED resolver carrying the cause
// (failedDBDriver precedent), never nil: nil would surface as the
// misleading "no resolver configured" despite the env var being set.
func Test_GoogleCred_FromEnv_BrokenADCIsPoisonedNotSilent(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/nonexistent/path.json")
	r := GoogleCredResolverFromEnv()
	require.NotNil(t, r)
	_, cerr := r.IdentityToken("aud")
	require.NotNil(t, cerr)
	assert.Equal(t, CredErrResolverUnconfigured, cerr.Kind)
	assert.Contains(t, cerr.Msg, "/nonexistent/path.json")
}

func Test_CredProvider_ExpiryHonoredFromResponse(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id_token":"T","expires_in":3600}`))
	}))
	defer srv.Close()

	r := NewGoogleCredResolver(GoogleCredConfig{
		TokenURL:     srv.URL,
		ClientID:     "cid",
		ClientSecret: "csec",
		RefreshToken: "rtok",
	})
	p := NewCredProvider(r)
	v1, _ := p.identityTokenForTest("aud")
	v2, _ := p.identityTokenForTest("aud")
	assert.Equal(t, 1, calls, "second call must hit the cache, not the token endpoint")
	assert.Equal(t, v1, v2)
}

func Test_CredProvider_SecretIsNeverCached(t *testing.T) {
	calls := 0
	resolver := &countingResolver{onSecret: func() { calls++ }}
	p := NewCredProvider(resolver)
	_, _ = p.secretForTest("name")
	_, _ = p.secretForTest("name")
	assert.Equal(t, 2, calls, "secrets bypass the cache on every call")
}

type countingResolver struct {
	onSecret func()
}

func (c *countingResolver) IdentityToken(string) (string, *CredError) { return "t", nil }
func (c *countingResolver) AccessToken(string) (string, *CredError)   { return "t", nil }
func (c *countingResolver) Secret(string) (string, *CredError) {
	c.onSecret()
	return "s", nil
}
