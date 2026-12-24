package typechecker

import "strings"

type Type interface {
	TypeName() string
}

type BuiltinType struct {
	Name string
}

func (b *BuiltinType) TypeName() string { return b.Name }

type ObjectType struct {
	Name   string
	Fields map[string]Type
}

func (o *ObjectType) TypeName() string { return o.Name }

type EnumType struct {
	Name     string
	Variants map[string][]Type
}

func (e *EnumType) TypeName() string { return e.Name }

type FnType struct {
	Name       string
	Params     []Type
	ParamNames []string
	Required   int
	ReturnType Type
	Effects    []string
	Kind       string
}

func (f *FnType) TypeName() string { return "Function" }

type ActorType struct {
	Name     string
	States   map[string]Type
	Receives map[string]*ReceiveType
}

func (a *ActorType) TypeName() string { return a.Name }

type ReceiveType struct {
	Params     map[string]Type
	ReturnType Type
	Signature  *FnType
	ReplyType  string
}

type ListType struct {
	Element Type
}

func (l *ListType) TypeName() string { return "[" + l.Element.TypeName() + "]" }

type GenericType struct {
	Name   string
	Params []Type
}

func (g *GenericType) TypeName() string {
	var result strings.Builder
	result.WriteString(g.Name + "[")
	for i, p := range g.Params {
		if i > 0 {
			result.WriteString(", ")
		}
		result.WriteString(p.TypeName())
	}
	return result.String() + "]"
}

type TagType struct {
	ActorName string
}

func (t *TagType) TypeName() string { return "tag " + t.ActorName }

type EffectNamespaceType struct {
	Name string
}

func (e *EffectNamespaceType) TypeName() string { return e.Name }

type UnknownType struct{}

func (u *UnknownType) TypeName() string { return "<unknown>" }

var (
	TypeInt     = &BuiltinType{Name: "Int"}
	TypeFloat   = &BuiltinType{Name: "Float"}
	TypeString  = &BuiltinType{Name: "String"}
	TypeBool    = &BuiltinType{Name: "Bool"}
	TypeNil     = &BuiltinType{Name: "Nil"}
	TypeVoid    = &BuiltinType{Name: "Void"}
	TypeUnknown = &UnknownType{}
)

type ProtocolType struct {
	Name string
}

func (p *ProtocolType) TypeName() string { return p.Name }

type FallibleType struct {
	Value Type
	Nil   bool
	Err   bool
}

func (f *FallibleType) TypeName() string {
	name := "Any"
	if isConcrete(f.Value) || f.Value == TypeVoid {
		name = f.Value.TypeName()
	}
	if f.Nil {
		name += " | nil"
	}
	if f.Err {
		name += " | Err"
	}
	return name
}

func (f *FallibleType) without(dropNil, dropErr bool) Type {
	keepNil, keepErr := f.Nil && !dropNil, f.Err && !dropErr
	if !keepNil && !keepErr {
		if f.Value == nil {
			return TypeUnknown
		}
		return f.Value
	}
	return &FallibleType{Value: f.Value, Nil: keepNil, Err: keepErr}
}
