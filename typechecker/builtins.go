package typechecker

var knownBuiltins = map[string]bool{
	"abs":                  true,
	"agent_circuit_reset":  true,
	"append":               true,
	"args":                 true,
	"assert":               true,
	"bad_request":          true,
	"ceil":                 true,
	"char_at":              true,
	"contains":             true,
	"contains_key":         true,
	"created":              true,
	"define_tool":          true,
	"degraded":             true,
	"ends_with":            true,
	"env":                  true,
	"filter":               true,
	"find":                 true,
	"flatten":              true,
	"float":                true,
	"floor":                true,
	"forbidden":            true,
	"hash":                 true,
	"index_of":             true,
	"int":                  true,
	"internal_error":       true,
	"join":                 true,
	"keys":                 true,
	"len":                  true,
	"lowercase":            true,
	"map":                  true,
	"max":                  true,
	"Err":                  true,
	"Ok":                   true,
	"Some":                 true,
	"mcp_notify":           true,
	"min":                  true,
	"no_content":           true,
	"not_found":            true,
	"ok":                   true,
	"parse_float":          true,
	"parse_int":            true,
	"pow":                  true,
	"print":                true,
	"println":              true,
	"range":                true,
	"reduce":               true,
	"repeat":               true,
	"replace":              true,
	"replace_regex":        true,
	"reverse":              true,
	"round":                true,
	"set_approval_handler": true,
	"slice":                true,
	"sort":                 true,
	"split":                true,
	"sqrt":                 true,
	"starts_with":          true,
	"supervise_agents":     true,
	"to_string":            true,
	"trim":                 true,
	"type_of":              true,
	"unauthorized":         true,
	"uppercase":            true,
	"with_capability":      true,
	"zip":                  true,
}

func KnownBuiltins() map[string]bool {
	out := make(map[string]bool, len(knownBuiltins))
	for name := range knownBuiltins {
		out[name] = true
	}
	return out
}

type builtinSig struct {
	params       []Type
	required     int
	ret          func(args []Type) Type
	sameTypeArgs bool
}

func returns(t Type) func([]Type) Type { return func([]Type) Type { return t } }

func sameAsFirst(args []Type) Type {
	if len(args) > 0 && isConcrete(args[0]) {
		return args[0]
	}
	return TypeUnknown
}

func optionOfElement(args []Type) Type {
	if len(args) > 0 {
		if l, ok := args[0].(*ListType); ok && isConcrete(l.Element) {
			return &BuiltinType{Name: "Option[" + l.Element.TypeName() + "]"}
		}
	}
	return TypeUnknown
}

func sig(ret func([]Type) Type, params ...Type) builtinSig {
	return builtinSig{params: params, required: len(params), ret: ret}
}

var (
	anyT        Type = nil
	stringList       = &ListType{Element: TypeString}
	intList          = &ListType{Element: TypeInt}
	resultInt        = &BuiltinType{Name: "Result[Int, Error]"}
	resultFloat      = &BuiltinType{Name: "Result[Float, Error]"}
)

var builtinSigs = map[string]builtinSig{
	"len":         sig(returns(TypeInt), anyT),
	"to_string":   sig(returns(TypeString), anyT),
	"type_of":     sig(returns(TypeString), anyT),
	"int":         sig(returns(TypeInt), anyT),
	"float":       sig(returns(TypeFloat), anyT),
	"parse_int":   sig(returns(resultInt), TypeString),
	"parse_float": sig(returns(resultFloat), TypeString),
	"uppercase":   sig(returns(TypeString), TypeString),
	"lowercase":   sig(returns(TypeString), TypeString),
	"trim":        sig(returns(TypeString), TypeString),
	"split":       sig(returns(stringList), TypeString, TypeString),
	"replace":     sig(returns(TypeString), TypeString, TypeString, TypeString),
	"starts_with": sig(returns(TypeBool), TypeString, TypeString),
	"ends_with":   sig(returns(TypeBool), TypeString, TypeString),
	"char_at":     sig(returns(TypeString), TypeString, TypeInt),
	"join":        sig(returns(TypeString), anyT, TypeString),
	"env":         sig(returns(TypeString), TypeString),
	"hash":        sig(returns(TypeInt), anyT),
	"sqrt":        sig(returns(TypeFloat), anyT),
	"pow":         sig(returns(TypeFloat), anyT, anyT),
	"floor":       sig(returns(TypeInt), anyT),
	"ceil":        sig(returns(TypeInt), anyT),
	"round":       sig(returns(TypeInt), anyT),
	"abs":         sig(sameAsFirst, anyT),
	"min":         {params: []Type{anyT, anyT}, required: 2, ret: sameAsFirst, sameTypeArgs: true},
	"max":         {params: []Type{anyT, anyT}, required: 2, ret: sameAsFirst, sameTypeArgs: true},
	"range":       {params: []Type{TypeInt, TypeInt}, required: 1, ret: returns(intList)},
	"find":        sig(optionOfElement, anyT, anyT),
}
