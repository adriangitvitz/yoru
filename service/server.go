package service

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/parser"
)

type ServiceConfig struct {
	Decl   *parser.ServiceDecl
	Interp *interpreter.Interpreter
}

type Server struct {
	router           *Router
	config           ServiceConfig
	openAPI          []byte
	tlsConfig        *tls.Config
	Warnings         []string
	userMetricsRoute bool
	middlewares      []Middleware
}

func NewServer(config ServiceConfig) (*Server, error) {
	router := NewRouter()

	prefix := config.Decl.Prefix
	for _, route := range config.Decl.Routes {
		handlerName := route.Handler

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

		if _, ok := config.Interp.Env().Get(handlerName); !ok {
			return nil, fmt.Errorf("service '%s': handler '%s' not found", config.Decl.Name, handlerName)
		}
		pattern := prefix + route.Pattern
		if err := router.Register(route.Method, pattern, handlerName); err != nil {
			return nil, err
		}
	}

	spec := GenerateOpenAPI(config.Decl)
	openAPIJSON, _ := spec.ToJSON()

	var tlsConfig *tls.Config
	if config.Decl.TLS {
		var err error
		tlsConfig, err = loadTLSConfig(config.Decl)
		if err != nil {
			return nil, err
		}
	}

	mws, err := resolveMiddlewares(config.Decl.Middlewares, config.Interp)
	if err != nil {
		return nil, fmt.Errorf("service '%s': %w", config.Decl.Name, err)
	}

	srv := &Server{
		router:      router,
		config:      config,
		openAPI:     openAPIJSON,
		tlsConfig:   tlsConfig,
		middlewares: mws,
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

func resolveMiddlewares(refs []parser.MiddlewareRef, interp *interpreter.Interpreter) ([]Middleware, error) {
	var mws []Middleware
	for _, ref := range refs {
		mw, err := buildMiddleware(ref, interp)
		if err != nil {
			return nil, err
		}
		mws = append(mws, mw)
	}
	return mws, nil
}

func buildMiddleware(ref parser.MiddlewareRef, interp *interpreter.Interpreter) (Middleware, error) {
	customMu.RLock()
	factory, ok := customMiddlewares[ref.Name]
	customMu.RUnlock()
	if ok {
		return factory(ref, interp)
	}

	bare := func(mw Middleware) (Middleware, error) {
		if ref.Method != "" {
			return nil, fmt.Errorf("middleware %s.%s: unknown form — use %s", ref.Name, ref.Method, ref.Name)
		}
		return mw, nil
	}
	switch ref.Name {
	case "Logger":
		return bare(LoggerMiddleware(func(method, path string, status int, duration time.Duration) {}))
	case "CORS":
		return buildCORSMiddleware(ref, interp)
	case "Recover":
		return bare(RecoverMiddleware())
	case "RequestID":
		return bare(RequestIDMiddleware())
	case "Metrics":
		return bare(MetricsMiddleware(interp))
	}
	return nil, fmt.Errorf("unknown middleware '%s' — built-ins are CORS, JWT, Logger, Metrics, RateLimit, Recover, RequestID", ref.Name)
}

type MiddlewareFactory func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware

type CheckedMiddlewareFactory func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) (Middleware, error)

var (
	customMu          sync.RWMutex
	customMiddlewares = map[string]CheckedMiddlewareFactory{}
)

func RegisterMiddleware(name string, factory MiddlewareFactory) {
	RegisterCheckedMiddleware(name, func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) (Middleware, error) {
		mw := factory(ref, interp)
		if mw == nil {
			return nil, fmt.Errorf("middleware %s: factory returned no middleware", ref.Name)
		}
		return mw, nil
	})
}

func RegisterCheckedMiddleware(name string, factory CheckedMiddlewareFactory) {
	customMu.Lock()
	defer customMu.Unlock()
	customMiddlewares[name] = factory
}

func UnregisterMiddleware(name string) {
	customMu.Lock()
	defer customMu.Unlock()
	delete(customMiddlewares, name)
}

func buildCORSMiddleware(ref parser.MiddlewareRef, interp *interpreter.Interpreter) (Middleware, error) {
	cfg := CORSConfig{}
	usage := fmt.Errorf("middleware CORS.%s: unknown form — use CORS, CORS.allow_origin(String) or CORS.allow_origins([String])", ref.Method)
	switch ref.Method {
	case "":
		cfg.AllowedOrigins = []string{"*"}
	case "allow_origin":
		origin, ok := middlewareStringArg(ref, 0, interp)
		if !ok || origin == "" || len(ref.Args) != 1 {
			return nil, fmt.Errorf("middleware CORS.allow_origin needs one non-empty String origin")
		}
		cfg.AllowedOrigins = []string{origin}
	case "allow_origins":
		list, ok := middlewareListArg(ref, 0, interp)
		if !ok || len(list) == 0 || len(ref.Args) != 1 {
			return nil, fmt.Errorf("middleware CORS.allow_origins needs one non-empty List of String origins")
		}
		for _, v := range list {
			s, isStr := v.(*interpreter.StringVal)
			if !isStr || s.V == "" {
				return nil, fmt.Errorf("middleware CORS.allow_origins needs one non-empty List of String origins")
			}
			cfg.AllowedOrigins = append(cfg.AllowedOrigins, s.V)
		}
	default:
		return nil, usage
	}
	return CORSMiddleware(cfg), nil
}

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

func (s *Server) Handler() http.Handler {
	handler := s.coreHandler()
	if len(s.middlewares) > 0 {
		handler = Chain(handler, s.middlewares...)
	}
	return handler
}

func (s *Server) coreHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/openapi.json" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write(s.openAPI)
			return
		}

		if r.Method == "GET" && r.URL.Path == "/metrics" &&
			!s.config.Decl.MetricsDisabled && !s.userMetricsRoute {
			stampRoutePattern(r, "/metrics")
			serveMetrics(s.config.Interp, w)
			return
		}

		match := s.router.Match(r.Method, r.URL.Path)
		if match == nil {
			if allowed := s.router.AllowedMethods(r.URL.Path); len(allowed) > 0 {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Allow", strings.Join(allowed, ", "))
				w.WriteHeader(405)
				_, _ = w.Write([]byte(`{"error":"method not allowed"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			data, _ := json.Marshal(map[string]string{"error": "not found"})
			_, _ = w.Write(data)
			return
		}

		stampRoutePattern(r, match.Route.Pattern)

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

		args, badBody := buildHandlerArgs(r, match.Params, fn)
		if badBody != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			data, _ := json.Marshal(map[string]string{"error": badBody})
			_, _ = w.Write(data)
			return
		}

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

func (s *Server) ListenAndServe() error {
	addr := fmt.Sprintf("%s:%d", s.config.Decl.Host, s.config.Decl.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

func (s *Server) Serve(ln net.Listener) error {
	if s.tlsConfig != nil {
		ln = tls.NewListener(ln, s.tlsConfig)
	}
	return http.Serve(ln, s.Handler())
}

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

func buildHandlerArgs(r *http.Request, params map[string]string, fn *interpreter.FunctionVal) (map[string]interpreter.Value, string) {
	args := make(map[string]interpreter.Value)
	for k, v := range params {
		args[k] = untrusted(&interpreter.StringVal{V: v})
	}
	if r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH" {
		wantsBody := slices.ContainsFunc(fn.Params, func(p parser.Param) bool { return p.Name == "body" })
		body, err := ParseBody(r)
		switch {
		case !wantsBody:
		case err != nil:
			return nil, "invalid JSON body"
		case body == nil:
			return nil, "request body is required"
		default:
			if _, isNil := body.(*interpreter.NilVal); isNil {
				return nil, "request body is required"
			}
			args["body"] = untrusted(body)
		}
	}
	args["req"] = GoRequestToYoru(r)
	return args, ""
}
