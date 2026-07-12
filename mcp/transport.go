package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
)

// ServeStdio runs the MCP server over stdin/stdout.
func (s *Server) ServeStdio() error {
	return s.ServeStdioWithReaderWriter(os.Stdin, os.Stdout)
}

// ServeStdioWithReaderWriter runs the MCP server over arbitrary reader/writer.
// Uses newline-delimited JSON (one JSON-RPC message per line).
//
// All writes — inbound responses AND outbound notifications — flow
// through the server's Publisher channel and are drained by a single
// goroutine. This is what prevents stdout byte-interleave when, e.g.,
// a tool's body calls `mcp_notify` mid-response.
func (s *Server) ServeStdioWithReaderWriter(r io.Reader, w io.Writer) error {
	drainerDone := make(chan struct{})
	go func() {
		s.publisher.Run(w)
		close(drainerDone)
	}()
	defer func() {
		s.publisher.Stop()
		<-drainerDone
	}()

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB buffer

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			// Invalid JSON — send parse error
			resp := &Response{
				JSONRPC: "2.0",
				ID:      nil,
				Error:   &RPCError{Code: CodeParseError, Message: "parse error: " + err.Error()},
			}
			data, _ := json.Marshal(resp)
			_ = s.publisher.EnqueueRaw(data)
			continue
		}

		resp := s.HandleRequest(&req)
		if resp == nil {
			// Notification — no response
			continue
		}

		data, err := json.Marshal(resp)
		if err != nil {
			continue
		}
		_ = s.publisher.EnqueueRaw(data)
	}

	return scanner.Err()
}
