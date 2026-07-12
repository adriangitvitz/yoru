package stdlib

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
)

// HTTPProvider implements the HTTP effect namespace: HTTP.get / HTTP.post
// using a Go *http.Client. Returns a Response { status, headers, body }
// object on the wire, and Result.Err on transport failures (timeout,
// malformed URL, connection refused) so callers can use ?? or pattern
// matching to recover.
type HTTPProvider struct {
	Client    *http.Client
	UserAgent string // sent as User-Agent header on every request
}

// DefaultUserAgent is what HTTPProvider sends if UserAgent is empty.
// Some APIs (notably Wikimedia) reject Go's default "Go-http-client/1.1".
const DefaultUserAgent = "yoru/0.1 (+https://github.com/adriangitvitz/yoru)"

// NewHTTPProvider constructs an HTTP provider with a default 30-second
// timeout. Production callers can build their own *http.Client and pass it
// via the Client field for more control (proxies, transports, etc.).
func NewHTTPProvider() *HTTPProvider {
	return &HTTPProvider{
		Client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (p *HTTPProvider) EffectName() string { return "HTTP" }

func (p *HTTPProvider) Methods() map[string]interpreter.Value {
	return map[string]interpreter.Value{
		"get": &interpreter.BuiltinVal{
			Name: "HTTP.get",
			Fn: func(args []interpreter.Value) (interpreter.Value, error) {
				if len(args) < 1 {
					return httpErr("http_bad_args", "HTTP.get(url, headers?) requires a URL string"), nil
				}
				urlStr, ok := args[0].(*interpreter.StringVal)
				if !ok {
					return httpErr("http_bad_args", "HTTP.get URL must be a String"), nil
				}
				headers, hdrErr := parseHeadersArg(args, 1)
				if hdrErr != nil {
					return hdrErr, nil
				}
				return p.doRequest("GET", urlStr.V, "", headers), nil
			},
		},
		"post": &interpreter.BuiltinVal{
			Name: "HTTP.post",
			Fn: func(args []interpreter.Value) (interpreter.Value, error) {
				if len(args) < 1 {
					return httpErr("http_bad_args", "HTTP.post(url, body?, headers?) requires at least a URL"), nil
				}
				urlStr, ok := args[0].(*interpreter.StringVal)
				if !ok {
					return httpErr("http_bad_args", "HTTP.post URL must be a String"), nil
				}
				body := ""
				if len(args) > 1 {
					if _, isNil := args[1].(*interpreter.NilVal); !isNil {
						b, ok := args[1].(*interpreter.StringVal)
						if !ok {
							return httpErr("http_bad_args", "HTTP.post body must be a String or nil"), nil
						}
						body = b.V
					}
				}
				headers, hdrErr := parseHeadersArg(args, 2)
				if hdrErr != nil {
					return hdrErr, nil
				}
				return p.doRequest("POST", urlStr.V, body, headers), nil
			},
		},
		// HTTP.client({ ca: "...", cert: "...", key: "..." }) builds a
		// TLS-configured client handle (get/post) — the same handle
		// pattern as DB.transaction's tx. There is deliberately NO
		// insecure_skip_verify: verification failures must fail.
		"client": &interpreter.BuiltinVal{
			Name: "HTTP.client",
			Fn: func(args []interpreter.Value) (interpreter.Value, error) {
				if len(args) < 1 {
					return httpErr("http_bad_args", "HTTP.client(options) requires an options object"), nil
				}
				opts, ok := args[0].(*interpreter.ObjectVal)
				if !ok {
					return httpErr("http_bad_args", "HTTP.client options must be an object like { ca: \"path\" }"), nil
				}
				client, errVal := p.buildTLSClient(opts)
				if errVal != nil {
					return errVal, nil
				}
				return p.makeClientHandle(client), nil
			},
		},
	}
}

// buildTLSClient translates the Yoru options object into an *http.Client.
// Returns (nil, Result.Err value) on any config problem.
func (p *HTTPProvider) buildTLSClient(opts *interpreter.ObjectVal) (*http.Client, interpreter.Value) {
	var caPath, certPath, keyPath string
	for k, v := range opts.Fields {
		s, isStr := v.(*interpreter.StringVal)
		switch k {
		case "ca":
			if !isStr {
				return nil, httpErr("http_invalid_option", "ca must be a String path")
			}
			caPath = s.V
		case "cert":
			if !isStr {
				return nil, httpErr("http_invalid_option", "cert must be a String path")
			}
			certPath = s.V
		case "key":
			if !isStr {
				return nil, httpErr("http_invalid_option", "key must be a String path")
			}
			keyPath = s.V
		default:
			return nil, httpErr("http_invalid_option",
				fmt.Sprintf("unknown HTTP.client option '%s' (supported: ca, cert, key)", k))
		}
	}
	if caPath == "" && certPath == "" && keyPath == "" {
		return nil, httpErr("http_invalid_option", "HTTP.client requires at least ca: or cert:+key:")
	}
	if (certPath == "") != (keyPath == "") {
		return nil, httpErr("http_tls_config_invalid", "cert: and key: must be provided together")
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caPath != "" {
		pemData, err := os.ReadFile(caPath)
		if err != nil {
			return nil, httpErr("http_tls_config_invalid", "ca: "+err.Error())
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, httpErr("http_tls_config_invalid", "ca: no valid PEM certificates in "+caPath)
		}
		tlsCfg.RootCAs = pool
	}
	if certPath != "" {
		pair, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, httpErr("http_tls_config_invalid", "client keypair: "+err.Error())
		}
		tlsCfg.Certificates = []tls.Certificate{pair}
	}

	timeout := 30 * time.Second
	if p.Client != nil && p.Client.Timeout > 0 {
		timeout = p.Client.Timeout
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: tlsCfg},
	}, nil
}

// makeClientHandle wraps a configured *http.Client as the Yoru-visible
// handle with get/post mirroring HTTP.get / HTTP.post.
func (p *HTTPProvider) makeClientHandle(client *http.Client) *interpreter.ObjectVal {
	return &interpreter.ObjectVal{
		TypeName: "HTTPClient",
		Fields: map[string]interpreter.Value{
			"get": &interpreter.BuiltinVal{
				Name: "HTTPClient.get",
				Fn: func(args []interpreter.Value) (interpreter.Value, error) {
					if len(args) < 1 {
						return httpErr("http_bad_args", "client.get(url, headers?) requires a URL string"), nil
					}
					urlStr, ok := args[0].(*interpreter.StringVal)
					if !ok {
						return httpErr("http_bad_args", "client.get URL must be a String"), nil
					}
					headers, hdrErr := parseHeadersArg(args, 1)
					if hdrErr != nil {
						return hdrErr, nil
					}
					return p.doRequestWith(client, "GET", urlStr.V, "", headers), nil
				},
			},
			"post": &interpreter.BuiltinVal{
				Name: "HTTPClient.post",
				Fn: func(args []interpreter.Value) (interpreter.Value, error) {
					if len(args) < 1 {
						return httpErr("http_bad_args", "client.post(url, body?, headers?) requires at least a URL"), nil
					}
					urlStr, ok := args[0].(*interpreter.StringVal)
					if !ok {
						return httpErr("http_bad_args", "client.post URL must be a String"), nil
					}
					body := ""
					if len(args) > 1 {
						if _, isNil := args[1].(*interpreter.NilVal); !isNil {
							b, ok := args[1].(*interpreter.StringVal)
							if !ok {
								return httpErr("http_bad_args", "client.post body must be a String or nil"), nil
							}
							body = b.V
						}
					}
					headers, hdrErr := parseHeadersArg(args, 2)
					if hdrErr != nil {
						return hdrErr, nil
					}
					return p.doRequestWith(client, "POST", urlStr.V, body, headers), nil
				},
			},
		},
	}
}

// parseHeadersArg pulls an optional headers Map at args[idx]. Returns
// (nil, nil) when not provided; (nil, errValue) when present but malformed.
func parseHeadersArg(args []interpreter.Value, idx int) (map[string]string, interpreter.Value) {
	if len(args) <= idx {
		return nil, nil
	}
	if _, isNil := args[idx].(*interpreter.NilVal); isNil {
		return nil, nil
	}
	m, ok := args[idx].(*interpreter.MapVal)
	if !ok {
		return nil, httpErr("http_bad_args", "headers must be a Map[String, String] or nil")
	}
	out := make(map[string]string, len(m.Entries))
	for k, v := range m.Entries {
		s, ok := v.(*interpreter.StringVal)
		if !ok {
			return nil, httpErr("http_bad_args", "every header value must be a String")
		}
		out[k] = s.V
	}
	return out, nil
}

// doRequest performs the HTTP call with the provider's default client.
func (p *HTTPProvider) doRequest(method, url, body string, extraHeaders map[string]string) interpreter.Value {
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return p.doRequestWith(client, method, url, body, extraHeaders)
}

// doRequestWith performs the HTTP call with an explicit client and shapes
// the result. extraHeaders, when non-nil, is merged into the request after
// the default User-Agent. Caller-supplied User-Agent wins via standard map
// override. TLS verification failures get their own error kind so callers
// can distinguish "the network is down" from "this peer is not who it
// claims to be" — the latter must never be retried blindly.
func (p *HTTPProvider) doRequestWith(client *http.Client, method, url, body string, extraHeaders map[string]string) interpreter.Value {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return httpErr("http_request_failed", fmt.Sprintf("build request: %s", err))
	}

	// Some APIs (Wikimedia, GitHub, etc.) require a non-default User-Agent.
	ua := p.UserAgent
	if ua == "" {
		ua = DefaultUserAgent
	}
	req.Header.Set("User-Agent", ua)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		var verifyErr *tls.CertificateVerificationError
		if errors.As(err, &verifyErr) {
			return httpErr("http_tls_verify_failed", err.Error())
		}
		return httpErr("http_request_failed", err.Error())
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpErr("http_request_failed", fmt.Sprintf("read body: %s", err))
	}

	return buildResponse(resp.StatusCode, resp.Header, string(respBody))
}

// buildResponse returns the Response object Yoru code sees.
func buildResponse(status int, header http.Header, body string) interpreter.Value {
	headersMap := &interpreter.MapVal{
		Entries: make(map[string]interpreter.Value),
		Order:   nil,
	}
	for k, vs := range header {
		// Multi-value headers are joined with a comma — matches Go's
		// http.Header.Get convention and avoids a List-of-List shape.
		joined := strings.Join(vs, ", ")
		headersMap.Entries[k] = &interpreter.StringVal{V: joined}
		headersMap.Order = append(headersMap.Order, k)
	}

	return &interpreter.ObjectVal{
		TypeName: "Response",
		Fields: map[string]interpreter.Value{
			"status":  &interpreter.IntVal{V: int64(status)},
			"headers": headersMap,
			"body":    &interpreter.StringVal{V: body},
		},
	}
}

// httpErr constructs a Result.Err with a structured kind/message. Mirrors
// the makeErrResult helper in the interpreter package, kept local to avoid
// exporting an internal helper just for stdlib.
func httpErr(kind, message string) interpreter.Value {
	errObj := &interpreter.ObjectVal{
		TypeName: "Error",
		Fields: map[string]interpreter.Value{
			"kind":    &interpreter.StringVal{V: kind},
			"message": &interpreter.StringVal{V: message},
		},
	}
	return &interpreter.EnumVal{
		TypeName: "Result",
		Variant:  "Err",
		Fields: map[string]interpreter.Value{
			"error": errObj,
		},
	}
}

