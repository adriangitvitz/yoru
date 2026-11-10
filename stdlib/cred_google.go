package stdlib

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

type GoogleCredConfig struct {
	TokenURL     string
	SecretsURL   string
	IAMURL       string
	ClientID     string
	ClientSecret string
	RefreshToken string

	MetadataBase string

	Impersonate string

	AllowedAudiences  []string
	AllowedScopes     []string
	AllowedSecrets    []string
	AllowAllAudiences bool
}

type GoogleCredResolver struct {
	cfg    GoogleCredConfig
	client *http.Client
	poison string

	accMu       sync.Mutex
	accToken    string
	accTokenExp time.Time
}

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
	return NewGoogleCredResolver(GoogleCredConfig{MetadataBase: ""})
}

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
	if g.cfg.Impersonate != "" {
		return g.impersonatedIdentityToken(audience)
	}
	if g.cfg.RefreshToken != "" {
		tok, err := g.mintToken(map[string]string{
			"grant_type":    "refresh_token",
			"client_id":     g.cfg.ClientID,
			"client_secret": g.cfg.ClientSecret,
			"refresh_token": g.cfg.RefreshToken,
			"audience":      audience,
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
		"scope":         "https://www.googleapis.com/auth/cloud-platform",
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
	tok, cerr := g.infraAccessToken()
	if cerr != nil {
		return "", cerr
	}
	if !strings.Contains(name, "/") {
		proj := os.Getenv("GOOGLE_CLOUD_PROJECT")
		if proj == "" {
			return "", &CredError{Kind: CredErrBadArgs,
				Msg: "secret name must be fully qualified (projects/P/secrets/S) or GOOGLE_CLOUD_PROJECT must be set"}
		}
		name = "projects/" + proj + "/secrets/" + name
	}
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

func (g *GoogleCredResolver) checkAllowlist(list []string, value, kind, what string, unbounded bool) *CredError {
	if list == nil && unbounded {
		return nil
	}
	if list == nil {
		return nil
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
	out, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", errors.New("base64")
	}
	return string(out), nil
}
