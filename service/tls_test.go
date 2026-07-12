package service

// TLS server transport tests (Sprint 34, T4). Startup failures are
// fail-fast with kind-prefixed errors (the strings are API); the happy
// path serves real TLS on a live listener and survives a plain-HTTP
// client hitting the TLS port.

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adriangitvitz/yoru/internal/testcert"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tlsServiceSrc builds a minimal service with the given cert/key paths.
func tlsServiceSrc(cert, key string) string {
	return fmt.Sprintf(`
fn root(req: Request) -> String { "secure hello" }

service SecureAPI {
  GET "/" -> root
  transport: .https(port: 8443, cert: %q, key: %q)
}
`, cert, key)
}

// makeTLSDecl evaluates the source and returns the service decl + interp.
func makeTLSDecl(t *testing.T, src string) ServiceConfig {
	t.Helper()
	interp := evalYoru(t, src)
	decls := interp.GetServiceDecls()
	require.Len(t, decls, 1)
	var decl *parser.ServiceDecl
	for _, d := range decls {
		decl = d
	}
	return ServiceConfig{Decl: decl, Interp: interp}
}

func TestService_HTTPS_CertNotFound_FailsAtConstruction(t *testing.T) {
	cfg := makeTLSDecl(t, tlsServiceSrc("/nonexistent/server.pem", "/nonexistent/server.key"))
	_, err := NewServer(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls_cert_not_found")
}

func TestService_HTTPS_KeyNotFound_FailsAtConstruction(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-test-ca")
	require.NoError(t, err)
	cert, _, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)

	cfg := makeTLSDecl(t, tlsServiceSrc(cert, filepath.Join(dir, "missing.key")))
	_, err = NewServer(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls_key_not_found")
}

func TestService_HTTPS_InvalidPEM_FailsAtConstruction(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "garbage.pem")
	key := filepath.Join(dir, "garbage.key")
	require.NoError(t, os.WriteFile(cert, []byte("not a certificate"), 0o600))
	require.NoError(t, os.WriteFile(key, []byte("not a key"), 0o600))

	cfg := makeTLSDecl(t, tlsServiceSrc(cert, key))
	_, err := NewServer(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls_cert_invalid")
}

func TestService_HTTPS_KeypairMismatch_FailsAtConstruction(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-test-ca")
	require.NoError(t, err)
	cert, _, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	wrongKey, err := testcert.MismatchedKey(dir)
	require.NoError(t, err)

	cfg := makeTLSDecl(t, tlsServiceSrc(cert, wrongKey))
	_, err = NewServer(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls_keypair_mismatch")
}

func TestService_HTTPS_ServesOverTLS(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-test-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)

	cfg := makeTLSDecl(t, tlsServiceSrc(cert, key))
	srv, err := NewServer(cfg)
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() { _ = srv.Serve(ln) }()

	client := tlsClient(ca.Pool())
	base := "https://" + ln.Addr().String()

	// Route over TLS.
	body := mustGet(t, client, base+"/")
	assert.Contains(t, body, "secure hello")

	// OpenAPI is still auto-registered over TLS.
	spec := mustGet(t, client, base+"/openapi.json")
	assert.Contains(t, spec, "openapi")

	// A plain-HTTP client hitting the TLS port must never reach the
	// handler: Go answers with a courtesy plain-text 400 ("Client sent
	// an HTTP request to an HTTPS server") — and the server keeps
	// serving afterwards.
	plain := &http.Client{Timeout: 2 * time.Second}
	resp, err := plain.Get("http://" + ln.Addr().String() + "/")
	if err == nil {
		defer resp.Body.Close()
		require.Equal(t, http.StatusBadRequest, resp.StatusCode,
			"plain HTTP against a TLS port must not reach the handler")
	}

	body = mustGet(t, client, base+"/")
	assert.Contains(t, body, "secure hello", "server must survive a bad handshake")
}

func TestService_HTTP_PlainTransport_Unchanged(t *testing.T) {
	// Regression: non-TLS services keep working through Serve.
	cfg := makeTLSDecl(t, `
fn root(req: Request) -> String { "plain hello" }

service PlainAPI {
  GET "/" -> root
  transport: .http(port: 8080)
}
`)
	srv, err := NewServer(cfg)
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() { _ = srv.Serve(ln) }()

	client := &http.Client{Timeout: 5 * time.Second}
	body := mustGet(t, client, "http://"+ln.Addr().String()+"/")
	assert.Contains(t, body, "plain hello")
}

func TestService_HTTPS_MTLS_ClientCertEnforced(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-mtls-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)
	clientCert, clientKey, err := ca.IssueClient(dir, "client", "good-client")
	require.NoError(t, err)

	src := fmt.Sprintf(`
fn root(req: Request) -> String { "mtls hello" }

service MTLSAPI {
  GET "/" -> root
  transport: .https(port: 8443, cert: %q, key: %q, client_ca: %q)
}
`, cert, key, caPath)
	srv, err := NewServer(makeTLSDecl(t, src))
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() { _ = srv.Serve(ln) }()
	base := "https://" + ln.Addr().String()

	// 1. No client certificate → handshake rejected.
	noCert := tlsClient(ca.Pool())
	waitListening(t, noCert, base)
	_, err = noCert.Get(base + "/")
	require.Error(t, err, "mTLS server must reject clients without a certificate")

	// 2. Client certificate from a DIFFERENT CA → rejected.
	otherCA, err := testcert.NewCA("imposter-ca")
	require.NoError(t, err)
	impCert, impKey, err := otherCA.IssueClient(dir, "imposter", "bad-client")
	require.NoError(t, err)
	impPair, err := tls.LoadX509KeyPair(impCert, impKey)
	require.NoError(t, err)
	imposter := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs:      ca.Pool(),
			Certificates: []tls.Certificate{impPair},
		}},
	}
	_, err = imposter.Get(base + "/")
	require.Error(t, err, "mTLS server must reject certs from an unknown CA")

	// 3. The right client certificate → 200, and the server survived
	// the two rejected handshakes above.
	goodPair, err := tls.LoadX509KeyPair(clientCert, clientKey)
	require.NoError(t, err)
	good := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs:      ca.Pool(),
			Certificates: []tls.Certificate{goodPair},
		}},
	}
	body := mustGet(t, good, base+"/")
	assert.Contains(t, body, "mtls hello")
}

func TestService_HTTPS_MTLS_ClientCANotFound_FailsAtConstruction(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-mtls-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)

	src := fmt.Sprintf(`
fn root(req: Request) -> String { "x" }

service MTLSAPI {
  GET "/" -> root
  transport: .https(port: 8443, cert: %q, key: %q, client_ca: "/missing/clients.pem")
}
`, cert, key)
	_, err = NewServer(makeTLSDecl(t, src))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "tls_client_ca_not_found")
}

// waitListening polls until the listener accepts TLS connections (any
// response or handshake-level rejection counts — we only need readiness).
func waitListening(t *testing.T, client *http.Client, base string) {
	t.Helper()
	for i := 0; i < 20; i++ {
		_, err := client.Get(base + "/")
		if err == nil || !strings.Contains(err.Error(), "connection refused") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func tlsClient(pool *x509.CertPool) *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: pool},
		},
	}
}

func mustGet(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	var lastErr error
	for i := 0; i < 20; i++ {
		resp, err := client.Get(url)
		if err == nil {
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, resp.StatusCode, "GET %s body: %s", url, b)
			return string(b)
		}
		lastErr = err
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("GET %s never succeeded: %v", url, lastErr)
	return ""
}

// GAPS Tier 3 / governance 2d: under mTLS the verified client certificate's
// identity (CN, SANs) is exposed to handlers via req.context, so a handler can
// do cert-based authz — e.g. "only billing-service may call this route".
func TestService_HTTPS_MTLS_ClientCertIdentityInContext(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-mtls-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)
	clientCert, clientKey, err := ca.IssueClient(dir, "client", "billing-service")
	require.NoError(t, err)

	src := fmt.Sprintf(`
fn whoami(req: Request) -> String { req.context.get("client_cert_cn") ?? "no-cert" }

service IdentityAPI {
  GET "/" -> whoami
  transport: .https(port: 8443, cert: %q, key: %q, client_ca: %q)
}
`, cert, key, caPath)
	srv, err := NewServer(makeTLSDecl(t, src))
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() { _ = srv.Serve(ln) }()
	base := "https://" + ln.Addr().String()

	goodPair, err := tls.LoadX509KeyPair(clientCert, clientKey)
	require.NoError(t, err)
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs:      ca.Pool(),
			Certificates: []tls.Certificate{goodPair},
		}},
	}
	waitListening(t, client, base)
	body := mustGet(t, client, base+"/")
	assert.Contains(t, body, "billing-service",
		"the handler must see the verified client cert CN via req.context")
}
