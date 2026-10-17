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

type MCPNotificationDef struct {
	Name   string
	Params []MCPNotificationParam
}

type MCPNotificationParam struct {
	Name string
	Type string
}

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

func (p *Publisher) Run(w io.Writer) {
	for {
		select {
		case frame := <-p.framesCh:
			p.writeFrame(w, frame)
		case <-p.doneCh:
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

func (p *Publisher) EnqueueRaw(frame []byte) error {
	return p.enqueueFrame(frame)
}

func (p *Publisher) enqueueFrame(frame []byte) error {
	select {
	case p.framesCh <- frame:
		return nil
	default:
	}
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
	if p.started.Load() {
		return p.enqueueFrame(frame)
	}
	if len(p.preInitBuf) >= defaultPreInitBufCap {
		return errors.New("mcp_not_initialized")
	}
	p.preInitBuf = append(p.preInitBuf, frame)
	return nil
}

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

func (p *Publisher) Stop() {
	p.stopOnce.Do(func() {
		close(p.doneCh)
	})
}
