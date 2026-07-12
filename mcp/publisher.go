package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// MCPNotificationDef declares one named notification an MCP server may
// emit outbound. The declared parameter shape is validated at runtime
// against the payload supplied to Publish — mismatches surface as
// typed errors so users can debug from the kind alone.
type MCPNotificationDef struct {
	Name   string
	Params []MCPNotificationParam
}

// MCPNotificationParam is one declared parameter on a notification.
type MCPNotificationParam struct {
	Name string
	Type string // "String" | "Int" | "Float" | "Bool" — Yoru-side type names
}

// Publisher serializes ALL outbound writes to an MCP transport (both
// inbound responses and outbound notifications) onto a single bounded
// channel drained by one writer goroutine. This is the single
// concurrency-correct path to the underlying io.Writer — without it,
// goroutines racing to write to stdout would interleave bytes
// mid-line and corrupt JSON.
//
// Lifecycle:
//
//  1. NewPublisher(notifs) — declares which notification methods are
//     allowed. Publisher starts in the "uninitialized" state per the
//     MCP spec: notifications are buffered (cap 16) until the client
//     sends `notifications/initialized`.
//  2. Run(w) — starts the drainer goroutine writing to w. Blocks until
//     Stop() is called and the channel drains.
//  3. MarkInitialized() — flips the gate; any buffered notifications
//     drain into the main channel.
//  4. Publish / EnqueueRaw — enqueue a frame for the drainer.
//  5. Stop() — signals the drainer to flush remaining frames and exit.
type Publisher struct {
	notifs map[string]MCPNotificationDef

	framesCh chan []byte
	doneCh   chan struct{}
	stopOnce sync.Once

	started atomic.Bool

	preInitMu  sync.Mutex
	preInitBuf [][]byte

	publishTimeout time.Duration
	debug          bool
}

const (
	defaultFrameChanCap   = 256
	defaultPreInitBufCap  = 16
	defaultPublishTimeout = 5 * time.Second
)

// NewPublisher constructs a publisher gated on `notifications/initialized`.
// Reads YORU_MCP_DEBUG; when set, every emitted frame is logged to stderr.
func NewPublisher(notifs []MCPNotificationDef) *Publisher {
	m := make(map[string]MCPNotificationDef, len(notifs))
	for _, n := range notifs {
		m[n.Name] = n
	}
	return &Publisher{
		notifs:         m,
		framesCh:       make(chan []byte, defaultFrameChanCap),
		doneCh:         make(chan struct{}),
		publishTimeout: defaultPublishTimeout,
		debug:          os.Getenv("YORU_MCP_DEBUG") != "",
	}
}

// Run is the drainer goroutine entry point. It reads frames from the
// internal channel and writes them as newline-terminated lines to w.
// Returns when Stop is called and the channel has been fully drained.
func (p *Publisher) Run(w io.Writer) {
	for {
		select {
		case frame := <-p.framesCh:
			p.writeFrame(w, frame)
		case <-p.doneCh:
			// Drain remaining frames, then exit.
			for {
				select {
				case frame := <-p.framesCh:
					p.writeFrame(w, frame)
				default:
					return
				}
			}
		}
	}
}

func (p *Publisher) writeFrame(w io.Writer, frame []byte) {
	if p.debug {
		fmt.Fprintf(os.Stderr, "[mcp >] %s\n", string(frame))
	}
	_, _ = w.Write(frame)
	_, _ = w.Write([]byte{'\n'})
}

// Publish enqueues an outbound notification frame for the named method.
// The method must be declared via NewPublisher; the params payload is
// passed through as-is (validation against the declared Yoru-side
// param shape happens in the interpreter layer before this is called).
//
// Errors:
//   - mcp_notify_unknown_method: method not declared
//   - mcp_not_initialized: pre-init buffer also full
//   - mcp_publish_timeout: channel full for longer than publishTimeout
func (p *Publisher) Publish(method string, params json.RawMessage) error {
	if _, ok := p.notifs[method]; !ok {
		return errors.New("mcp_notify_unknown_method: " + method)
	}

	notif := Notification{
		JSONRPC: "2.0",
		Method:  "notifications/" + method,
		Params:  params,
	}
	frame, err := json.Marshal(notif)
	if err != nil {
		return fmt.Errorf("mcp_notify_marshal: %w", err)
	}

	if !p.started.Load() {
		return p.bufferPreInit(frame)
	}
	return p.enqueueFrame(frame)
}

// EnqueueRaw is for the inbound request loop: response frames are
// already JSON-encoded and need no per-notification validation, but
// they MUST go through the same channel as Publish so the drainer
// goroutine is the only writer to the underlying io.Writer.
func (p *Publisher) EnqueueRaw(frame []byte) error {
	return p.enqueueFrame(frame)
}

func (p *Publisher) enqueueFrame(frame []byte) error {
	select {
	case p.framesCh <- frame:
		return nil
	default:
	}
	// Slow path: channel was full, wait up to publishTimeout.
	timer := time.NewTimer(p.publishTimeout)
	defer timer.Stop()
	select {
	case p.framesCh <- frame:
		return nil
	case <-timer.C:
		return errors.New("mcp_publish_timeout")
	}
}

func (p *Publisher) bufferPreInit(frame []byte) error {
	p.preInitMu.Lock()
	defer p.preInitMu.Unlock()
	// Race: became initialized between caller's check and our lock.
	if p.started.Load() {
		return p.enqueueFrame(frame)
	}
	if len(p.preInitBuf) >= defaultPreInitBufCap {
		return errors.New("mcp_not_initialized")
	}
	p.preInitBuf = append(p.preInitBuf, frame)
	return nil
}

// MarkInitialized flips the gate and drains the pre-init buffer into
// the main channel. Called by the request loop on receipt of the
// `notifications/initialized` notification per MCP spec.
//
// Drains in FIFO order so clients observe events in the order the
// program emitted them.
func (p *Publisher) MarkInitialized() {
	p.preInitMu.Lock()
	buffered := p.preInitBuf
	p.preInitBuf = nil
	p.started.Store(true)
	p.preInitMu.Unlock()

	for _, frame := range buffered {
		_ = p.enqueueFrame(frame)
	}
}

// Stop signals the drainer to finish remaining frames and exit. Safe
// to call multiple times.
func (p *Publisher) Stop() {
	p.stopOnce.Do(func() {
		close(p.doneCh)
	})
}
