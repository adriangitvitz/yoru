package stdlib

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adriangitvitz/yoru/internal/testcert"
	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func httpInterp(t *testing.T) *interpreter.Interpreter {
	t.Helper()
	interp := interpreter.NewInterpreter()
	interp.InstallProvider(NewHTTPProvider())
	return interp
}

func startTLSServer(t *testing.T, certPath, keyPath string, clientCAs *tls.Config) *httptest.Server {
	t.Helper()
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	require.NoError(t, err)
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "tls ok")
	}))
	cfg := &tls.Config{Certificates: []tls.Certificate{pair}}
	if clientCAs != nil {
		cfg.ClientCAs = clientCAs.ClientCAs
		cfg.ClientAuth = clientCAs.ClientAuth
	}
	ts.TLS = cfg
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts
}

func TestHTTPClient_CustomCA_Succeeds(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-client-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)
	ts := startTLSServer(t, cert, key, nil)

	interp := httpInterp(t)
	v := evalLast(t, interp, fmt.Sprintf(`
match HTTP.client({ ca: %q }) {
  Err(e) => e,
  c => c.get(%q).body
}
`, caPath, ts.URL))
	assert.Equal(t, "tls ok", v.(*interpreter.StringVal).V)
}

func TestHTTPClient_UnknownCA_VerifyFails(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("untrusted-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	ts := startTLSServer(t, cert, key, nil)

	interp := httpInterp(t)
	v := evalLast(t, interp, fmt.Sprintf(`HTTP.get(%q)`, ts.URL))
	assert.Equal(t, "http_tls_verify_failed", resultErrKind(t, v))
}

func TestHTTPClient_ExpiredCert_VerifyFails(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-client-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueExpiredServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)
	ts := startTLSServer(t, cert, key, nil)

	interp := httpInterp(t)
	v := evalLast(t, interp, fmt.Sprintf(`
match HTTP.client({ ca: %q }) {
  Err(e) => e,
  c => c.get(%q)
}
`, caPath, ts.URL))
	assert.Equal(t, "http_tls_verify_failed", resultErrKind(t, v))
	ev := v.(*interpreter.EnumVal)
	msg := ev.Fields["error"].(*interpreter.ObjectVal).Fields["message"].(*interpreter.StringVal).V
	assert.Contains(t, msg, "expired")
}

func TestHTTPClient_HostnameMismatch_VerifyFails(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-client-ca")
	require.NoError(t, err)
	cert, key, err := ca.IssueServer(dir, "server", "wrong.test")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)
	ts := startTLSServer(t, cert, key, nil)

	interp := httpInterp(t)
	v := evalLast(t, interp, fmt.Sprintf(`
match HTTP.client({ ca: %q }) {
  Err(e) => e,
  c => c.get(%q)
}
`, caPath, ts.URL))
	assert.Equal(t, "http_tls_verify_failed", resultErrKind(t, v))
}

func TestHTTPClient_BadCAPath_ConfigInvalid(t *testing.T) {
	interp := httpInterp(t)
	v := evalLast(t, interp, `HTTP.client({ ca: "/nonexistent/ca.pem" })`)
	assert.Equal(t, "http_tls_config_invalid", resultErrKind(t, v))
}

func TestHTTPClient_CertWithoutKey_ConfigInvalid(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-client-ca")
	require.NoError(t, err)
	cert, _, err := ca.IssueClient(dir, "client", "yoru-tester")
	require.NoError(t, err)

	interp := httpInterp(t)
	v := evalLast(t, interp, fmt.Sprintf(`HTTP.client({ cert: %q })`, cert))
	assert.Equal(t, "http_tls_config_invalid", resultErrKind(t, v))
}

func TestHTTPClient_InsecureSkipVerify_Rejected(t *testing.T) {
	interp := httpInterp(t)
	v := evalLast(t, interp, `HTTP.client({ insecure_skip_verify: true })`)
	assert.Equal(t, "http_invalid_option", resultErrKind(t, v))
}

func TestHTTPClient_NonObjectOptions_Rejected(t *testing.T) {
	interp := httpInterp(t)
	v := evalLast(t, interp, `HTTP.client("/some/ca.pem")`)
	assert.Equal(t, "http_bad_args", resultErrKind(t, v))
}

func TestHTTPClient_MTLS_EndToEnd(t *testing.T) {
	dir := t.TempDir()
	ca, err := testcert.NewCA("yoru-mtls-ca")
	require.NoError(t, err)
	serverCert, serverKey, err := ca.IssueServer(dir, "server", "127.0.0.1")
	require.NoError(t, err)
	clientCert, clientKey, err := ca.IssueClient(dir, "client", "yoru-client")
	require.NoError(t, err)
	caPath, err := ca.WriteCert(dir)
	require.NoError(t, err)

	ts := startTLSServer(t, serverCert, serverKey, &tls.Config{
		ClientCAs:  ca.Pool(),
		ClientAuth: tls.RequireAndVerifyClientCert,
	})

	interp := httpInterp(t)

	v := evalLast(t, interp, fmt.Sprintf(`
match HTTP.client({ ca: %q }) {
  Err(e) => e,
  bare => bare.get(%q)
}
`, caPath, ts.URL))
	assert.Equal(t, "Err", v.(*interpreter.EnumVal).Variant,
		"mTLS server must reject a client without a certificate")

	v = evalLast(t, interp, fmt.Sprintf(`
match HTTP.client({ ca: %q, cert: %q, key: %q }) {
  Err(e) => e,
  c => c.get(%q).body
}
`, caPath, clientCert, clientKey, ts.URL))
	assert.Equal(t, "tls ok", v.(*interpreter.StringVal).V)
}
