package typechecker

import (
	"fmt"
	"sort"
	"strings"

	"github.com/adriangitvitz/yoru/parser"
)

type opParam struct {
	name     string
	typ      string
	optional bool
}

func p(name, typ string) opParam { return opParam{name: name, typ: typ} }
func opt(name, typ string) opParam {
	return opParam{name: name, typ: typ, optional: true}
}

var builtinOps = map[string]map[string][]opParam{
	"Crypto": {
		"sha256":           {p("s", "String")},
		"hmac_sha256":      {p("key", "String"), p("msg", "String")},
		"random_hex":       {p("n", "Int")},
		"base64url_encode": {p("s", "String")},
		"base64url_decode": {p("s", "String")},
		"constant_time_eq": {p("a", "String"), p("b", "String")},
	},
	"JSON": {
		"encode": {p("value", "Any")},
		"decode": {p("s", "String"), opt("type", "String")},
		"get":    {p("value", "Any"), p("key", "String")},
		"merge":  {p("a", "Any"), p("b", "Any")},
		"pretty": {p("value", "Any")},
	},
	"Time": {
		"now_unix": {},
		"now_ms":   {},
		"now_iso":  {},
		"sleep":    {p("ms", "Int")},
		"add":      {p("unix", "Int"), p("seconds", "Int")},
		"format":   {p("unix", "Int"), p("layout", "String")},
		"parse":    {p("s", "String"), p("layout", "String")},
	},
	"Log": {
		"debug":        {p("msg", "String")},
		"info":         {p("msg", "String")},
		"warn":         {p("msg", "String")},
		"error":        {p("msg", "String")},
		"with":         {p("fields", "Any")},
		"info_fields":  {p("msg", "String"), p("fields", "Any")},
		"error_fields": {p("msg", "String"), p("fields", "Any")},
	},
	"FS": {
		"read":               {p("path", "String")},
		"read_bytes":         {p("path", "String")},
		"read_lines":         {p("path", "String"), p("offset", "Int"), p("limit", "Int")},
		"write":              {p("path", "String"), p("content", "String")},
		"write_bytes":        {p("path", "String"), p("bytes", "Any")},
		"write_with":         {p("path", "String"), p("content", "String"), p("opts", "Any")},
		"write_tracked":      {p("path", "String"), p("content", "String")},
		"write_tracked_with": {p("path", "String"), p("content", "String"), p("opts", "Any")},
		"with_session":       {p("fn", "Any")},
		"exists":             {p("path", "String")},
		"stat":               {p("path", "String")},
		"is_binary":          {p("path", "String")},
		"list":               {p("path", "String")},
		"list_recursive":     {p("path", "String"), p("max_depth", "Int")},
		"delete":             {p("path", "String")},
		"mkdir":              {p("path", "String")},
		"copy":               {p("src", "String"), p("dst", "String")},
	},
	"Path": {
		"join":      {p("parts", "Any")},
		"resolve":   {p("path", "String")},
		"dirname":   {p("path", "String")},
		"basename":  {p("path", "String")},
		"extname":   {p("path", "String")},
		"is_within": {p("child", "String"), p("parent", "String")},
	},
	"DB": {
		"query":       {p("sql", "String"), opt("args", "Any")},
		"query_one":   {p("sql", "String"), opt("args", "Any")},
		"exec":        {p("sql", "String"), opt("args", "Any")},
		"transaction": {p("fn", "Any")},
	},
	"HTTP": {
		"get":    {p("url", "String"), opt("headers", "Any")},
		"post":   {p("url", "String"), opt("body", "Any"), opt("headers", "Any")},
		"client": {p("options", "Any")},
	},
	"Fuzzy": {
		"find_replace": {p("content", "String"), p("old", "String"), p("new", "String"), p("count", "Int")},
	},
	"Diff": {
		"unified":       {p("a", "String"), p("b", "String")},
		"unified_named": {p("a", "String"), p("b", "String"), p("path", "String")},
	},
	"Checkpoint": {
		"save": {p("path", "String"), p("value", "Any")},
		"load": {p("path", "String")},
	},
}

func BuiltinOperationNames(ns string) []string {
	var names []string
	for name := range builtinOps[ns] {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func BuiltinOperationNamespaces() []string {
	var names []string
	for ns := range builtinOps {
		names = append(names, ns)
	}
	sort.Strings(names)
	return names
}

func (c *Checker) checkBuiltinOperation(ns, op string, args []parser.CallArg, argTypes []Type) bool {
	ops, known := builtinOps[ns]
	if !known {
		return false
	}
	params, ok := ops[op]
	if !ok {
		c.addError(fmt.Sprintf("%s has no operation '%s' — use %s", ns, op, strings.Join(BuiltinOperationNames(ns), ", ")))
		return true
	}
	ft := &FnType{Name: ns + "." + op, Kind: "operation"}
	for _, prm := range params {
		var t Type = TypeUnknown
		switch prm.typ {
		case "String":
			t = TypeString
		case "Int":
			t = TypeInt
		}
		ft.Params = append(ft.Params, t)
		ft.ParamNames = append(ft.ParamNames, prm.name)
		if !prm.optional {
			ft.Required++
		}
	}
	c.checkCallArgs(ft.Name, ft, args, argTypes)
	return true
}
