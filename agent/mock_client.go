package agent

import "fmt"

type MockLLMClient struct {
	Responses []CompletionResponse
	Requests  []CompletionRequest
	callIdx   int
}

func NewMockClient(responses ...CompletionResponse) *MockLLMClient {
	return &MockLLMClient{Responses: responses}
}

func (m *MockLLMClient) Complete(req CompletionRequest) (CompletionResponse, error) {
	m.Requests = append(m.Requests, req)

	if m.callIdx >= len(m.Responses) {
		return CompletionResponse{}, fmt.Errorf("mock client exhausted: %d responses scripted, call #%d", len(m.Responses), m.callIdx+1)
	}

	resp := m.Responses[m.callIdx]
	m.callIdx++
	return resp, nil
}
