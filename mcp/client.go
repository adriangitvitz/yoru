package mcp

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sync"
)

type transport interface {
	send(frame []byte) error
	roundTrip(frame []byte, id int) (json.RawMessage, error)
}

type Client struct {
	mu     sync.Mutex
	t      transport
	nextID int
	closer func() error
}

type stdioTransport struct {
	r *bufio.Reader
	w io.Writer
}

func NewClient(r io.Reader, w io.Writer) *Client {
	return &Client{t: &stdioTransport{r: bufio.NewReaderSize(r, 1024*1024), w: w}}
}

func (s *stdioTransport) send(frame []byte) error {
	_, err := s.w.Write(append(frame, '\n'))
	return err
}

func (s *stdioTransport) roundTrip(frame []byte, id int) (json.RawMessage, error) {
	if err := s.send(frame); err != nil {
		return nil, fmt.Errorf("mcp client: %w", err)
	}
	for {
		line, err := s.r.ReadBytes('\n')
		if err != nil {
			return nil, fmt.Errorf("mcp client: %w", err)
		}
		if result, ok, err := matchResponse(line, id); ok {
			return result, err
		}
	}
}

func matchResponse(frame []byte, id int) (json.RawMessage, bool, error) {
	var msg struct {
		ID     *int            `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *RPCError       `json:"error"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.ID == nil || *msg.ID != id {
		return nil, false, nil
	}
	if msg.Error != nil {
		return nil, true, fmt.Errorf("mcp error %d: %s", msg.Error.Code, msg.Error.Message)
	}
	return msg.Result, true, nil
}

func StartStdioClient(command []string, env []string) (*Client, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("mcp client: empty command")
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("mcp client: %w", err)
	}
	c := NewClient(stdout, stdin)
	c.closer = func() error {
		_ = stdin.Close()
		return cmd.Wait()
	}
	return c, nil
}

func (c *Client) Close() error {
	if c.closer == nil {
		return nil
	}
	return c.closer()
}

func (c *Client) Initialize(clientName string) error {
	params := map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": clientName, "version": "1"},
	}
	if _, err := c.call("initialize", params); err != nil {
		return err
	}
	return c.notify("notifications/initialized")
}

func (c *Client) ListTools() ([]ToolDefinition, error) {
	raw, err := c.call("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var res ToolsListResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("mcp client: tools/list: %w", err)
	}
	return res.Tools, nil
}

func (c *Client) CallTool(name string, args json.RawMessage) (ToolCallResult, error) {
	raw, err := c.call("tools/call", ToolCallParams{Name: name, Arguments: args})
	if err != nil {
		return ToolCallResult{}, err
	}
	var res ToolCallResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ToolCallResult{}, fmt.Errorf("mcp client: tools/call: %w", err)
	}
	return res, nil
}

func (c *Client) notify(method string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	return c.t.send(line)
}

func (c *Client) call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	id := c.nextID
	rawParams, _ := json.Marshal(params)
	line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": json.RawMessage(rawParams)})
	return c.t.roundTrip(line, id)
}

func PinHash(def ToolDefinition) string {
	canonical, _ := json.Marshal(struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		InputSchema InputSchema `json:"inputSchema"`
	}{def.Name, def.Description, def.InputSchema})
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}
