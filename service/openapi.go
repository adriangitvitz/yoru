package service

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/adriangitvitz/yoru/parser"
)


type OpenAPISpec struct {
	OpenAPI string                        `json:"openapi"`
	Info    OpenAPIInfo                    `json:"info"`
	Paths   map[string]map[string]*Operation `json:"paths"`
}

type OpenAPIInfo struct {
	Title   string `json:"title"`
	Version string `json:"version"`
}

type Operation struct {
	Summary    string       `json:"summary"`
	Parameters []Parameter  `json:"parameters,omitempty"`
	Responses  map[string]ResponseSpec `json:"responses"`
	RequestBody *RequestBody `json:"requestBody,omitempty"`
}

type Parameter struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Schema   Schema `json:"schema"`
}

type Schema struct {
	Type string `json:"type"`
}

type ResponseSpec struct {
	Description string `json:"description"`
}

type RequestBody struct {
	Required bool                       `json:"required"`
	Content  map[string]MediaTypeObject `json:"content"`
}

type MediaTypeObject struct {
	Schema Schema `json:"schema"`
}

var paramRegex = regexp.MustCompile(`:(\w+)`)

func GenerateOpenAPI(decl *parser.ServiceDecl) *OpenAPISpec {
	spec := &OpenAPISpec{
		OpenAPI: "3.0.0",
		Info: OpenAPIInfo{
			Title:   decl.Name,
			Version: "1.0.0",
		},
		Paths: make(map[string]map[string]*Operation),
	}

	for _, route := range decl.Routes {
		openAPIPath := convertPath(route.Pattern)
		method := strings.ToLower(route.Method)

		if spec.Paths[openAPIPath] == nil {
			spec.Paths[openAPIPath] = make(map[string]*Operation)
		}

		op := &Operation{
			Summary: route.Handler,
			Responses: map[string]ResponseSpec{
				"200": {Description: "OK"},
			},
		}

		params := paramRegex.FindAllStringSubmatch(route.Pattern, -1)
		for _, match := range params {
			op.Parameters = append(op.Parameters, Parameter{
				Name:     match[1],
				In:       "path",
				Required: true,
				Schema:   Schema{Type: "string"},
			})
		}

		if method == "post" || method == "put" || method == "patch" {
			op.RequestBody = &RequestBody{
				Required: true,
				Content: map[string]MediaTypeObject{
					"application/json": {
						Schema: Schema{Type: "object"},
					},
				},
			}
		}

		spec.Paths[openAPIPath][method] = op
	}

	return spec
}

func convertPath(pattern string) string {
	return paramRegex.ReplaceAllString(pattern, "{$1}")
}

func (s *OpenAPISpec) ToJSON() ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}
