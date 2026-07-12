package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// LOGGER (Tests 48-49)
// ---------------------------------------------------------------------------

func TestLogger_LogsMethodAndPath(t *testing.T) {
	var loggedMethod, loggedPath string
	mw := LoggerMiddleware(func(method, path string, status int, duration time.Duration) {
		loggedMethod = method
		loggedPath = path
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, "GET", loggedMethod)
	assert.Equal(t, "/test", loggedPath)
}

func TestLogger_Logs404Status(t *testing.T) {
	var loggedStatus int
	mw := LoggerMiddleware(func(method, path string, status int, duration time.Duration) {
		loggedStatus = status
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))

	req := httptest.NewRequest("GET", "/missing", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, 404, loggedStatus)
}

// ---------------------------------------------------------------------------
// CORS (Tests 50-53)
// ---------------------------------------------------------------------------

func TestCORS_AllowedOrigin(t *testing.T) {
	mw := CORSMiddleware(CORSConfig{AllowedOrigins: []string{"https://example.com"}})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, "https://example.com", w.Header().Get("Access-Control-Allow-Origin"))
}

func TestCORS_DisallowedOrigin(t *testing.T) {
	mw := CORSMiddleware(CORSConfig{AllowedOrigins: []string{"https://example.com"}})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Origin", "https://evil.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
}

func TestCORS_Wildcard(t *testing.T) {
	mw := CORSMiddleware(CORSConfig{AllowedOrigins: []string{"*"}})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("Origin", "https://anything.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, "*", w.Header().Get("Access-Control-Allow-Origin"))
}

func TestCORS_PreflightReturns200(t *testing.T) {
	handlerCalled := false
	mw := CORSMiddleware(CORSConfig{AllowedOrigins: []string{"*"}})
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalled = true
	}))

	req := httptest.NewRequest("OPTIONS", "/test", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, 200, w.Code)
	assert.False(t, handlerCalled, "handler should not be called for preflight")
}

// ---------------------------------------------------------------------------
// RECOVER (Tests 54-55)
// ---------------------------------------------------------------------------

func TestRecover_CatchesPanic(t *testing.T) {
	mw := RecoverMiddleware()
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("something went wrong")
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()

	// Should not panic the test
	assert.NotPanics(t, func() {
		handler.ServeHTTP(w, req)
	})
	assert.Equal(t, 500, w.Code)
}

func TestRecover_BodyContainsError(t *testing.T) {
	mw := RecoverMiddleware()
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("database exploded")
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	body, _ := io.ReadAll(w.Body)
	var result map[string]string
	require.NoError(t, json.Unmarshal(body, &result))
	assert.Contains(t, result["error"], "database exploded")
}

// ---------------------------------------------------------------------------
// REQUEST ID (Tests 56-57)
// ---------------------------------------------------------------------------

func TestRequestID_GeneratesID(t *testing.T) {
	mw := RequestIDMiddleware()
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	id := w.Header().Get("X-Request-ID")
	assert.NotEmpty(t, id)
	assert.Len(t, id, 32, "should be 16 random bytes = 32 hex chars")
}

func TestRequestID_PropagatesExisting(t *testing.T) {
	mw := RequestIDMiddleware()
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("X-Request-ID", "existing-id-123")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, "existing-id-123", w.Header().Get("X-Request-ID"))
}

// ---------------------------------------------------------------------------
// SSE STREAMING (Tests 58-62)
// ---------------------------------------------------------------------------

func TestSSE_ContentType(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse := NewSSEWriter(w)
		require.NotNil(t, sse)
		sse.Data("test")
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
}

func TestSSE_DataFormat(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse := NewSSEWriter(w)
		require.NotNil(t, sse)
		sse.Data("hello")
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Contains(t, w.Body.String(), "data: hello\n\n")
}

func TestSSE_EventFormat(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse := NewSSEWriter(w)
		require.NotNil(t, sse)
		sse.Event("token", "hi")
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Contains(t, w.Body.String(), "event: token\ndata: hi\n\n")
}

func TestSSE_DoneFormat(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse := NewSSEWriter(w)
		require.NotNil(t, sse)
		sse.Done()
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Contains(t, w.Body.String(), "data: [DONE]\n\n")
}

func TestSSE_EventsInOrder(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse := NewSSEWriter(w)
		require.NotNil(t, sse)
		sse.Data("first")
		sse.Event("msg", "second")
		sse.Done()
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	body := w.Body.String()
	firstIdx := strings.Index(body, "data: first")
	secondIdx := strings.Index(body, "data: second")
	doneIdx := strings.Index(body, "data: [DONE]")

	assert.Greater(t, secondIdx, firstIdx, "second should come after first")
	assert.Greater(t, doneIdx, secondIdx, "done should come after second")
}

// ---------------------------------------------------------------------------
// CHAIN (bonus)
// ---------------------------------------------------------------------------

func TestChain_AppliesInOrder(t *testing.T) {
	var order []string
	mw1 := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "mw1")
			next.ServeHTTP(w, r)
		})
	}
	mw2 := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			order = append(order, "mw2")
			next.ServeHTTP(w, r)
		})
	}
	handler := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
		_, _ = fmt.Fprint(w, "ok")
	}), mw1, mw2)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, []string{"mw1", "mw2", "handler"}, order)
}
