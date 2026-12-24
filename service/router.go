package service

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

type PathSegment struct {
	Value   string
	IsParam bool
}

type Route struct {
	Method   string
	Pattern  string
	Handler  string
	Segments []PathSegment
}

type Match struct {
	Route  *Route
	Params map[string]string
}

type DuplicateRouteError struct {
	Method  string
	Pattern string
}

func (e *DuplicateRouteError) Error() string {
	return fmt.Sprintf("duplicate route: %s %s", e.Method, e.Pattern)
}

type Router struct {
	routes []*Route
}

func NewRouter() *Router {
	return &Router{}
}

func (r *Router) Register(method, pattern, handler string) error {
	for _, existing := range r.routes {
		if existing.Method == method && existing.Pattern == normalizePath(pattern) {
			return &DuplicateRouteError{Method: method, Pattern: pattern}
		}
	}

	segments := parsePattern(normalizePath(pattern))
	r.routes = append(r.routes, &Route{
		Method:   method,
		Pattern:  normalizePath(pattern),
		Handler:  handler,
		Segments: segments,
	})
	return nil
}

func (r *Router) AllowedMethods(path string) []string {
	parts := splitPath(normalizePath(path))
	var out []string
	for _, route := range r.routes {
		if len(route.Segments) != len(parts) || slices.Contains(out, route.Method) {
			continue
		}
		matched := true
		for i, seg := range route.Segments {
			if !seg.IsParam && seg.Value != parts[i] {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, route.Method)
		}
	}
	sort.Strings(out)
	return out
}

func (r *Router) Match(method, path string) *Match {
	path = normalizePath(path)
	pathParts := splitPath(path)

	for _, route := range r.routes {
		if route.Method != method {
			continue
		}
		if len(route.Segments) != len(pathParts) {
			continue
		}

		params := make(map[string]string)
		matched := true
		for i, seg := range route.Segments {
			if seg.IsParam {
				params[seg.Value] = pathParts[i]
			} else if seg.Value != pathParts[i] {
				matched = false
				break
			}
		}

		if matched {
			return &Match{Route: route, Params: params}
		}
	}

	return nil
}

func parsePattern(pattern string) []PathSegment {
	parts := splitPath(pattern)
	segments := make([]PathSegment, len(parts))
	for i, part := range parts {
		if strings.HasPrefix(part, ":") {
			segments[i] = PathSegment{Value: part[1:], IsParam: true}
		} else {
			segments[i] = PathSegment{Value: part, IsParam: false}
		}
	}
	return segments
}

func splitPath(path string) []string {
	var parts []string
	for p := range strings.SplitSeq(path, "/") {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

func normalizePath(path string) string {
	if path == "/" || path == "" {
		return "/"
	}
	return strings.TrimRight(path, "/")
}
