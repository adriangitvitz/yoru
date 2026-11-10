package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type httpTransport struct {
	url     string
	bearer  string
	client  *http.Client
	session string
}

func NewHTTPClient(url, bearer string, client *http.Client) *Client {
	if client == nil {
		client = http.DefaultClient
	}
	return &Client{t: &httpTransport{url: url, bearer: bearer, client: client}}
}

func (h *httpTransport) post(frame []byte) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, h.url, bytes.NewReader(frame))
	if err != nil {
		return nil, fmt.Errorf("mcp client: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if h.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+h.bearer)
	}
	if h.session != "" {
		req.Header.Set("Mcp-Session-Id", h.session)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp client: %w", err)
	}
	if resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("mcp client: http %d", resp.StatusCode)
	}
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
		h.session = s
	}
	return resp, nil
}

func (h *httpTransport) send(frame []byte) error {
	resp, err := h.post(frame)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (h *httpTransport) roundTrip(frame []byte, id int) (json.RawMessage, error) {
	resp, err := h.post(frame)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body := io.LimitReader(resp.Body, 16<<20)
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		raw, err := io.ReadAll(body)
		if err != nil {
			return nil, fmt.Errorf("mcp client: %w", err)
		}
		if result, ok, err := matchResponse(raw, id); ok {
			return result, err
		}
		return nil, fmt.Errorf("mcp client: no response for request %d", id)
	}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		if result, ok, err := matchResponse([]byte(strings.TrimSpace(data)), id); ok {
			return result, err
		}
	}
	return nil, fmt.Errorf("mcp client: no response for request %d", id)
}
