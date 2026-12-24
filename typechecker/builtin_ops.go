package typechecker

import (
	"fmt"
	"sort"
	"strings"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

type opParam struct {
	name     string
	typ      string
	optional bool
}

type opSig struct {
	params []opParam
	ret    string
}

func p(name, typ string) opParam { return opParam{name: name, typ: typ} }
func opt(name, typ string) opParam {
	return opParam{name: name, typ: typ, optional: true}
}
func op(ret string, params ...opParam) opSig { return opSig{params: params, ret: ret} }

const builtinObjectSource = `object HttpResponse { status: Int, headers: Map[String, String], body: String }
object FileSlice { content: String, total_lines: Int, lines_returned: Int, offset: Int }
object WriteResult { bytes_written: Int, created: Bool, backup_path: String }
`

var builtinOps = map[string]map[string]opSig{
	"Crypto": {
		"sha256":           op("String", p("s", "String")),
		"hmac_sha256":      op("String", p("key", "String"), p("msg", "String")),
		"random_hex":       op("String | Err", p("n", "Int")),
		"base64url_encode": op("String", p("s", "String")),
		"base64url_decode": op("String | Err", p("s", "String")),
		"constant_time_eq": op("Bool", p("a", "String"), p("b", "String")),
	},
	"JSON": {
		"encode": op("String | Err", p("value", "Any")),
		"decode": op("Any | Err", p("s", "String"), opt("type", "String")),
		"get":    op("Any", p("value", "Any"), p("key", "String")),
		"merge":  op("Object", p("a", "Any"), p("b", "Any")),
		"pretty": op("String | Err", p("value", "Any")),
	},
	"Time": {
		"now_unix": op("Int"),
		"now_ms":   op("Int"),
		"now_iso":  op("String"),
		"sleep":    op("Nil", p("ms", "Int")),
		"add":      op("Int", p("unix", "Int"), p("seconds", "Int")),
		"format":   op("String", p("unix", "Int"), p("layout", "String")),
		"parse":    op("Int | Err", p("s", "String"), p("layout", "String")),
	},
	"Log": {
		"debug":        op("Nil", p("msg", "String")),
		"info":         op("Nil", p("msg", "String")),
		"warn":         op("Nil", p("msg", "String")),
		"error":        op("Nil", p("msg", "String")),
		"with":         op("Nil", p("fields", "Any")),
		"info_fields":  op("Nil", p("msg", "String"), p("fields", "Any")),
		"error_fields": op("Nil", p("msg", "String"), p("fields", "Any")),
	},
	"FS": {
		"read":               op("String | Err", p("path", "String")),
		"read_bytes":         op("Bytes | Err", p("path", "String")),
		"read_lines":         op("FileSlice | Err", p("path", "String"), p("offset", "Int"), p("limit", "Int")),
		"write":              op("Int | Err", p("path", "String"), p("content", "String")),
		"write_bytes":        op("Int | Err", p("path", "String"), p("bytes", "Any")),
		"write_with":         op("WriteResult | Err", p("path", "String"), p("content", "String"), p("opts", "Any")),
		"write_tracked":      op("Int | Err", p("path", "String"), p("content", "String")),
		"write_tracked_with": op("WriteResult | Err", p("path", "String"), p("content", "String"), p("opts", "Any")),
		"with_session":       op("Any", p("fn", "Any")),
		"exists":             op("Bool", p("path", "String")),
		"stat":               op("Object | Err", p("path", "String")),
		"is_binary":          op("Bool | Err", p("path", "String")),
		"list":               op("[Object] | Err", p("path", "String")),
		"list_recursive":     op("[Object] | Err", p("path", "String"), p("max_depth", "Int")),
		"delete":             op("Nil | Err", p("path", "String")),
		"mkdir":              op("Nil | Err", p("path", "String")),
		"copy":               op("Int | Err", p("src", "String"), p("dst", "String")),
	},
	"Path": {
		"join":      op("String", p("parts", "Any")),
		"resolve":   op("String | Err", p("path", "String")),
		"dirname":   op("String", p("path", "String")),
		"basename":  op("String", p("path", "String")),
		"extname":   op("String", p("path", "String")),
		"is_within": op("Bool", p("child", "String"), p("parent", "String")),
	},
	"DB": {
		"query":       op("[Object] | Err", p("sql", "String"), opt("args", "Any")),
		"query_one":   op("Object | nil | Err", p("sql", "String"), opt("args", "Any")),
		"exec":        op("Int | Err", p("sql", "String"), opt("args", "Any")),
		"transaction": op("Any | Err", p("fn", "Any")),
	},
	"HTTP": {
		"get":    op("HttpResponse | Err", p("url", "String"), opt("headers", "Any")),
		"post":   op("HttpResponse | Err", p("url", "String"), opt("body", "Any"), opt("headers", "Any")),
		"client": op("Object | Err", p("options", "Any")),
	},
	"Fuzzy": {
		"find_replace": op("Object | Err", p("content", "String"), p("old", "String"), p("new", "String"), p("count", "Int")),
	},
	"Diff": {
		"unified":       op("String | Err", p("a", "String"), p("b", "String")),
		"unified_named": op("String | Err", p("a", "String"), p("b", "String"), p("path", "String")),
	},
	"Checkpoint": {
		"save": op("Result[Nil, Error]", p("path", "String"), p("value", "Any")),
		"load": op("Result[Option[Any], Error]", p("path", "String")),
	},
}

func BuiltinReturnContract(ns, opName string) (string, bool) {
	sig, ok := builtinOps[ns][opName]
	return sig.ret, ok
}

func BuiltinObjectSource() string { return builtinObjectSource }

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

func (c *Checker) checkBuiltinOperation(ns, opName string, args []parser.CallArg, argTypes []Type) (Type, bool) {
	ops, known := builtinOps[ns]
	if !known {
		return TypeUnknown, false
	}
	sig, ok := ops[opName]
	if !ok {
		c.addError(fmt.Sprintf("%s has no operation '%s' — use %s", ns, opName, strings.Join(BuiltinOperationNames(ns), ", ")))
		return TypeUnknown, true
	}
	ft := &FnType{Name: ns + "." + opName, Kind: "operation"}
	for _, prm := range sig.params {
		ft.Params = append(ft.Params, paramType(prm.typ))
		ft.ParamNames = append(ft.ParamNames, prm.name)
		if !prm.optional {
			ft.Required++
		}
	}
	c.checkCallArgs(ft.Name, ft, args, argTypes)
	ret := c.contractType(sig.ret)
	if ns == "JSON" && opName == "decode" && len(args) == 2 {
		if lit, isLit := args[1].Value.(*parser.StringLiteral); isLit {
			if t, declared := c.globalTypes[lit.Value]; declared {
				ret = &FallibleType{Value: t, Err: true}
			}
		}
	}
	return ret, true
}

func paramType(name string) Type {
	switch name {
	case "String":
		return TypeString
	case "Int":
		return TypeInt
	}
	return TypeUnknown
}

func (c *Checker) contractType(contract string) Type {
	parts := strings.Split(contract, " | ")
	f := &FallibleType{Value: c.contractValueType(parts[0])}
	for _, extra := range parts[1:] {
		switch extra {
		case "nil":
			f.Nil = true
		case "Err":
			f.Err = true
		}
	}
	if !f.Nil && !f.Err {
		return f.Value
	}
	return f
}

var TypeObject = &BuiltinType{Name: "Object"}

func (c *Checker) contractValueType(name string) Type {
	switch {
	case name == "Any":
		return TypeUnknown
	case name == "Object":
		return TypeObject
	case strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]"):
		return &ListType{Element: c.contractValueType(name[1 : len(name)-1])}
	}
	if t := c.resolveType(name); t != nil {
		return t
	}
	return TypeUnknown
}

func (c *Checker) installBuiltinObjects() {
	prog := parser.New(lexer.New(builtinObjectSource)).ParseProgram()
	c.collectDeclarations(prog)
	c.fillObjectFields(prog)
	for _, stmt := range prog.Statements {
		if decl, ok := stmt.(*parser.ObjectDecl); ok {
			c.builtinObjects[decl.Name] = true
		}
	}
}

func (c *Checker) checkBuiltinHandler(ns string, handler parser.Expression) {
	lit, ok := handler.(*parser.ObjectLiteral)
	if id, isIdent := handler.(*parser.Identifier); isIdent {
		if b, found := c.scope.lookup(id.Value); found && b.Literal != nil {
			lit, ok = b.Literal, true
		}
	}
	if !ok {
		return
	}
	fieldTypes := c.literalFieldTypes[lit]
	for _, f := range lit.Fields {
		sig, known := builtinOps[ns][f.Name]
		if !known {
			c.addError(fmt.Sprintf("%s has no operation '%s' — use %s", ns, f.Name, strings.Join(BuiltinOperationNames(ns), ", ")))
			continue
		}
		c.checkHandlerOperation(ns, f.Name, sig, fieldTypes[f.Name])
	}
}

func (c *Checker) checkHandlerOperation(ns, opName string, sig opSig, t Type) {
	ft, isFn := t.(*FnType)
	if !isFn {
		if isConcrete(t) && t.TypeName() != "Function" {
			c.addError(fmt.Sprintf("handler for %s: '%s' must be a function", ns, opName))
		}
		return
	}
	required := 0
	for _, prm := range sig.params {
		if !prm.optional {
			required++
		}
	}
	if n := len(ft.Params); n < required || n > len(sig.params) {
		takes := fmt.Sprintf("%d", required)
		if required != len(sig.params) {
			takes = fmt.Sprintf("%d to %d", required, len(sig.params))
		}
		c.addError(fmt.Sprintf("handler for %s: '%s' takes %d parameters, but %s.%s takes %s", ns, opName, n, ns, opName, takes))
		return
	}
	for i, pt := range ft.Params {
		want := paramType(sig.params[i].typ)
		if isConcrete(want) && isConcrete(pt) && !typesMatch(want, pt) {
			name := sig.params[i].name
			if i < len(ft.ParamNames) {
				name = ft.ParamNames[i]
			}
			c.addError(fmt.Sprintf("handler for %s: parameter '%s' of '%s' is %s, but %s.%s passes %s", ns, name, opName, pt.TypeName(), ns, opName, want.TypeName()))
		}
	}
	contract := c.contractType(sig.ret)
	got := ft.ReturnType
	if got == nil || got == TypeVoid {
		got = TypeNil
	}
	if !conformsTo(got, contract) {
		c.addError(fmt.Sprintf("handler for %s: '%s' returns %s, but %s.%s returns %s", ns, opName, got.TypeName(), ns, opName, contract.TypeName()))
	}
}

func conformsTo(got, want Type) bool {
	if !isConcrete(got) || !isConcrete(want) {
		return true
	}
	if wf, ok := want.(*FallibleType); ok {
		if gf, isFall := got.(*FallibleType); isFall {
			return (!gf.Nil || wf.Nil) && (!gf.Err || wf.Err) && conformsTo(orUnknown(gf.Value), orUnknown(wf.Value))
		}
		if got == TypeNil && wf.Nil {
			return true
		}
		return conformsTo(got, orUnknown(wf.Value))
	}
	if want == TypeObject {
		switch g := got.(type) {
		case *ObjectType:
			return true
		case *BuiltinType:
			_, primitive := builtinTypes[g.Name]
			return g.Name == "Object" || (!primitive && !strings.Contains(g.Name, "["))
		}
		return false
	}
	if wl, ok := want.(*ListType); ok {
		gl, isList := got.(*ListType)
		return isList && conformsTo(gl.Element, wl.Element)
	}
	return typesMatch(want, got)
}
