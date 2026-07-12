package service

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
)

// ServiceConfig holds everything needed to build a service server.
type ServiceConfig struct {
	Decl   *parser.ServiceDecl
	Interp *interpreter.Interpreter
}

// Server is an HTTP server built from a Yoru service declaration.
type Server struct {
	router    *Router
	config    ServiceConfig
	openAPI   []byte
	tlsConfig *tls.Config // non-nil when the decl uses .https
	// Warnings collects non-fatal construction notices (e.g. a
	// user-declared /metrics route shadowing the auto endpoint).
	Warnings []string
	// userMetricsRoute: the app declared GET /metrics itself, so the
	// auto endpoint steps aside.
	userMetricsRoute bool
}

// NewServer creates a Server from config, wiring routes to handler functions.
func NewServer(config ServiceConfig) (*Server, error) {
	router := NewRouter()

	prefix := config.Decl.Prefix
	for _, route := range config.Decl.Routes {
		handlerName := route.Handler

		// Register inline handlers in the interpreter environment
		if route.InlineHandler != nil {
			handlerName = route.InlineHandler.Name
			fnVal := &interpreter.FunctionVal{
				Name:   handlerName,
				Params: route.InlineHandler.Params,
				Body:   route.InlineHandler.Body,
				Env:    config.Interp.Env(),
			}
			config.Interp.Env().Set(handlerName, fnVal)
		}

		// Validate that the handler function exists
		if _, ok := config.Interp.Env().Get(handlerName); !ok {
			return nil, fmt.Errorf("service '%s': handler '%s' not found", config.Decl.Name, handlerName)
		}
		pattern := prefix + route.Pattern
		if err := router.Register(route.Method, pattern, handlerName); err != nil {
			return nil, err
		}
	}

	// Pre-generate OpenAPI spec
	spec := GenerateOpenAPI(config.Decl)
	openAPIJSON, _ := spec.ToJSON()

	// Validate TLS material now — a service that cannot serve must fail
	// at startup, not on its first request.
	var tlsConfig *tls.Config
	if config.Decl.TLS {
		var err error
		tlsConfig, err = loadTLSConfig(config.Decl)
		if err != nil {
			return nil, err
		}
	}

	srv := &Server{
		router:    router,
		config:    config,
		openAPI:   openAPIJSON,
		tlsConfig: tlsConfig,
	}
	for _, route := range config.Decl.Routes {
		if route.Method == "GET" && prefix+route.Pattern == "/metrics" {
			srv.userMetricsRoute = true
			srv.Warnings = append(srv.Warnings, fmt.Sprintf(
				"service '%s': user-declared GET /metrics overrides the auto metrics endpoint",
				config.Decl.Name))
		}
	}
	return srv, nil
}

// resolveMiddlewares maps service declaration middleware refs to actual
// Middleware functions. The interpreter handle is used to evaluate any
// Args inside a parameterised ref (e.g. CORS.allow_origin("*")).
func resolveMiddlewares(refs []parser.MiddlewareRef, interp *interpreter.Interpreter) []Middleware {
	var mws []Middleware
	for _, ref := range refs {
		mw := buildMiddleware(ref, interp)
		if mw != nil {
			mws = append(mws, mw)
		}
	}
	return mws
}

// buildMiddleware dispatches a single MiddlewareRef to its Go factory.
// Unknown (Name, Method) combinations return nil and are silently skipped
// — mirrors prior behavior of the bare-name-only resolver.
func buildMiddleware(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
	// User-registered factories take precedence over the built-ins so
	// applications can replace defaults if they want.
	customMu.RLock()
	factory, ok := customMiddlewares[ref.Name]
	customMu.RUnlock()
	if ok {
		return factory(ref, interp)
	}

	switch ref.Name {
	case "Logger":
		return LoggerMiddleware(func(method, path string, status int, duration time.Duration) {})
	case "CORS":
		return buildCORSMiddleware(ref, interp)
	case "Recover":
		return RecoverMiddleware()
	case "RequestID":
		return RequestIDMiddleware()
	case "Metrics":
		return MetricsMiddleware(interp)
	}
	return nil
}

// MiddlewareFactory builds a Middleware from a MiddlewareRef. The interpreter
// handle lets the factory evaluate the ref's args (e.g. for a custom
// JWT.verify("...") helper that needs to resolve the secret literal).
type MiddlewareFactory func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware

var (
	customMu          sync.RWMutex
	customMiddlewares = map[string]MiddlewareFactory{}
)

// RegisterMiddleware installs a custom middleware factory under the given
// name. Lets applications and security-sensitive add-ons (JWT, rate limit,
// observability) plug into the same `middleware: [...]` slot as the
// built-in Logger/CORS/Recover/RequestID without forking the interpreter.
//
// Registering an existing name (including a built-in) overrides the prior
// binding for the lifetime of the process.
func RegisterMiddleware(name string, factory MiddlewareFactory) {
	customMu.Lock()
	defer customMu.Unlock()
	customMiddlewares[name] = factory
}

// UnregisterMiddleware removes a previously-registered factory. Mainly
// useful in tests to keep the registry clean across runs.
func UnregisterMiddleware(name string) {
	customMu.Lock()
	defer customMu.Unlock()
	delete(customMiddlewares, name)
}

// buildCORSMiddleware handles the bare `CORS` form (defaults) plus the
// two parameterised forms documented in the book:
//
//	CORS.allow_origin("https://app.example.com")
//	CORS.allow_origins(["https://a.com", "https://b.com"])
func buildCORSMiddleware(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
	cfg := CORSConfig{}
	switch ref.Method {
	case "":
		// Bare `CORS` — wide-open defaults (Access-Control-Allow-Origin: *).
		cfg.AllowedOrigins = []string{"*"}
	case "allow_origin":
		if origin, ok := middlewareStringArg(ref, 0, interp); ok {
			cfg.AllowedOrigins = []string{origin}
		}
	case "allow_origins":
		if list, ok := middlewareListArg(ref, 0, interp); ok {
			for _, v := range list {
				if s, isStr := v.(*interpreter.StringVal); isStr {
					cfg.AllowedOrigins = append(cfg.AllowedOrigins, s.V)
				}
			}
		}
	}
	return CORSMiddleware(cfg)
}

// middlewareStringArg evaluates ref.Args[idx] and returns its string value.
func middlewareStringArg(ref parser.MiddlewareRef, idx int, interp *interpreter.Interpreter) (string, bool) {
	if idx >= len(ref.Args) || interp == nil {
		return "", false
	}
	v := interp.EvalExpressionPublic(ref.Args[idx])
	if s, ok := v.(*interpreter.StringVal); ok {
		return s.V, true
	}
	return "", false
}

// middlewareListArg evaluates ref.Args[idx] and returns its list elements.
func middlewareListArg(ref parser.MiddlewareRef, idx int, interp *interpreter.Interpreter) ([]interpreter.Value, bool) {
	if idx >= len(ref.Args) || interp == nil {
		return nil, false
	}
	v := interp.EvalExpressionPublic(ref.Args[idx])
	if list, ok := v.(*interpreter.ListVal); ok {
		return list.Elements, true
	}
	return nil, false
}

// Handler returns an http.Handler for this server.
func (s *Server) Handler() http.Handler {
	handler := s.coreHandler()
	if len(s.config.Decl.Middlewares) > 0 {
		mws := resolveMiddlewares(s.config.Decl.Middlewares, s.config.Interp)
		handler = Chain(handler, mws...)
	}
	return handler
}

func (s *Server) coreHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Auto-serve OpenAPI spec
		if r.Method == "GET" && r.URL.Path == "/openapi.json" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write(s.openAPI)
			return
		}

		// Auto-serve Prometheus metrics unless disabled or shadowed by a
		// user-declared route.
		if r.Method == "GET" && r.URL.Path == "/metrics" &&
			!s.config.Decl.MetricsDisabled && !s.userMetricsRoute {
			stampRoutePattern(r, "/metrics")
			serveMetrics(s.config.Interp, w)
			return
		}

		match := s.router.Match(r.Method, r.URL.Path)
		if match == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			data, _ := json.Marshal(map[string]string{"error": "not found"})
			_, _ = w.Write(data)
			return
		}

		// Tell the Metrics middleware which ROUTE PATTERN matched, so
		// series are labeled /users/:id — never the raw /users/42 path.
		stampRoutePattern(r, match.Route.Pattern)

		// Look up the handler function
		fnVal, ok := s.config.Interp.Env().Get(match.Route.Handler)
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(500)
			data, _ := json.Marshal(map[string]string{"error": "handler not found"})
			_, _ = w.Write(data)
			return
		}

		fn, ok := fnVal.(*interpreter.FunctionVal)
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(500)
			data, _ := json.Marshal(map[string]string{"error": "handler is not a function"})
			_, _ = w.Write(data)
			return
		}

		// Build argument map
		args := make(map[string]interpreter.Value)

		// Convert Go request to Yoru Request object
		reqObj := GoRequestToYoru(r)

		// Inject path params into the request query (or as top-level args)
		for k, v := range match.Params {
			args[k] = &interpreter.StringVal{V: v}
		}

		// Parse body for POST/PUT/PATCH
		if r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH" {
			body, err := ParseBody(r)
			if err == nil && body != nil {
				args["body"] = body
			}
		}

		// Add request object
		args["req"] = reqObj

		// Call the handler function under the service's governance frame, so
		// effects it performs directly are bound to the service's manifest
		// entry (governance Item 5).
		result, err := s.config.Interp.CallGovernedHandler(fn, args, s.config.Decl.Name, s.config.Decl.Effects)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(500)
			data, _ := json.Marshal(map[string]string{"error": err.Error()})
			_, _ = w.Write(data)
			return
		}

		YoruResponseToGo(result, w)
	})
}

// ListenAndServe starts the server on the configured host:port, over TLS
// when the declaration uses `transport: .https(...)`. Empty host binds all
// interfaces (the historical behaviour); a non-empty host (e.g.
// "127.0.0.1") restricts the bind so the service only accepts traffic
// from the named address.
func (s *Server) ListenAndServe() error {
	addr := fmt.Sprintf("%s:%d", s.config.Decl.Host, s.config.Decl.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// Serve accepts connections on ln, wrapping it in TLS when the service
// declares an .https transport. Split from ListenAndServe so tests can
// serve on an ephemeral port.
func (s *Server) Serve(ln net.Listener) error {
	if s.tlsConfig != nil {
		ln = tls.NewListener(ln, s.tlsConfig)
	}
	return http.Serve(ln, s.Handler())
}

// loadTLSConfig validates the declaration's cert/key at construction time
// so a bad path or broken PEM fails at startup, not on the first request.
// The kind prefixes (tls_cert_not_found, tls_key_not_found,
// tls_cert_invalid, tls_keypair_mismatch) are part of the API.
func loadTLSConfig(decl *parser.ServiceDecl) (*tls.Config, error) {
	if _, err := os.Stat(decl.TLSCert); err != nil {
		return nil, fmt.Errorf("service '%s': tls_cert_not_found: %s", decl.Name, decl.TLSCert)
	}
	if _, err := os.Stat(decl.TLSKey); err != nil {
		return nil, fmt.Errorf("service '%s': tls_key_not_found: %s", decl.Name, decl.TLSKey)
	}
	pair, err := tls.LoadX509KeyPair(decl.TLSCert, decl.TLSKey)
	if err != nil {
		if strings.Contains(err.Error(), "private key does not match") {
			return nil, fmt.Errorf("service '%s': tls_keypair_mismatch: %s", decl.Name, err)
		}
		return nil, fmt.Errorf("service '%s': tls_cert_invalid: %s", decl.Name, err)
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{pair},
		MinVersion:   tls.VersionTLS12,
	}

	// client_ca: enables mTLS — every client must present a certificate
	// signed by this CA bundle.
	if decl.TLSClientCA != "" {
		pemData, err := os.ReadFile(decl.TLSClientCA)
		if err != nil {
			return nil, fmt.Errorf("service '%s': tls_client_ca_not_found: %s", decl.Name, decl.TLSClientCA)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("service '%s': tls_client_ca_invalid: no PEM certificates in %s", decl.Name, decl.TLSClientCA)
		}
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return cfg, nil
}
