package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
)

func (s *Server) ServeStdio() error {
	return s.ServeStdioWithReaderWriter(os.Stdin, os.Stdout)
}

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
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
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
