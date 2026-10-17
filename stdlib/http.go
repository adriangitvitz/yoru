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

type HTTPProvider struct {
	Client    *http.Client
	UserAgent string
}

const DefaultUserAgent = "yoru/0.1 (+https://github.com/adriangitvitz/yoru)"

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

func (p *HTTPProvider) doRequest(method, url, body string, extraHeaders map[string]string) interpreter.Value {
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return p.doRequestWith(client, method, url, body, extraHeaders)
}

func (p *HTTPProvider) doRequestWith(client *http.Client, method, url, body string, extraHeaders map[string]string) interpreter.Value {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return httpErr("http_request_failed", fmt.Sprintf("build request: %s", err))
	}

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

func buildResponse(status int, header http.Header, body string) interpreter.Value {
	headersMap := &interpreter.MapVal{
		Entries: make(map[string]interpreter.Value),
		Order:   nil,
	}
	for k, vs := range header {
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

