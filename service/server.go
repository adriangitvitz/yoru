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

func buildMiddleware(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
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

type MiddlewareFactory func(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware

var (
	customMu          sync.RWMutex
	customMiddlewares = map[string]MiddlewareFactory{}
)

func RegisterMiddleware(name string, factory MiddlewareFactory) {
	customMu.Lock()
	defer customMu.Unlock()
	customMiddlewares[name] = factory
}

func UnregisterMiddleware(name string) {
	customMu.Lock()
	defer customMu.Unlock()
	delete(customMiddlewares, name)
}

func buildCORSMiddleware(ref parser.MiddlewareRef, interp *interpreter.Interpreter) Middleware {
	cfg := CORSConfig{}
	switch ref.Method {
	case "":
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
	if len(s.config.Decl.Middlewares) > 0 {
		mws := resolveMiddlewares(s.config.Decl.Middlewares, s.config.Interp)
		handler = Chain(handler, mws...)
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

		args := buildHandlerArgs(r, match.Params)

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

func buildHandlerArgs(r *http.Request, params map[string]string) map[string]interpreter.Value {
	args := make(map[string]interpreter.Value)
	for k, v := range params {
		args[k] = untrusted(&interpreter.StringVal{V: v})
	}
	if r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH" {
		body, err := ParseBody(r)
		if err == nil && body != nil {
			args["body"] = untrusted(body)
		}
	}
	args["req"] = GoRequestToYoru(r)
	return args
}
