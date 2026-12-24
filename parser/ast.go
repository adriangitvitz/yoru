package parser

import "github.com/adriangitvitz/yoru/lexer"

type Node interface {
	TokenLiteral() string
}

type Statement interface {
	Node
	statementNode()
}

type Expression interface {
	Node
	expressionNode()
}

type Program struct {
	Statements []Statement
}

func (p *Program) TokenLiteral() string {
	if len(p.Statements) > 0 {
		return p.Statements[0].TokenLiteral()
	}
	return ""
}

type DelegateField struct {
	Name     string
	TypeExpr string
}

type ObjectDecl struct {
	Token     lexer.Token
	Name      string
	Fields    []Field
	Delegates []DelegateField
}

func (o *ObjectDecl) statementNode()       {}
func (o *ObjectDecl) TokenLiteral() string { return o.Token.Literal }

type Field struct {
	Name       string
	TypeExpr   string
	Capability string
	Default    Expression
	Annotation *Annotation
}

type Annotation struct {
	Name string
	Args []Expression
}

type EnumDecl struct {
	Token    lexer.Token
	Name     string
	Variants []EnumVariant
}

func (e *EnumDecl) statementNode()       {}
func (e *EnumDecl) TokenLiteral() string { return e.Token.Literal }

type EnumVariant struct {
	Name   string
	Fields []Field
}

type FnDecl struct {
	Token      lexer.Token
	Name       string
	Params     []Param
	ReturnType string
	Effects    []string
	Body       *BlockExpression
}

func (f *FnDecl) statementNode()       {}
func (f *FnDecl) TokenLiteral() string { return f.Token.Literal }

type Param struct {
	Name       string
	TypeExpr   string
	Capability string
	Default    Expression
}

type ActorDecl struct {
	Token    lexer.Token
	Name     string
	States   []StateField
	Receives []ReceiveBlock
}

func (a *ActorDecl) statementNode()       {}
func (a *ActorDecl) TokenLiteral() string { return a.Token.Literal }

type StateField struct {
	Name     string
	TypeExpr string
	Default  Expression
}

type ReceiveBlock struct {
	MessageType string
	Params      []Param
	ReturnType  string
	Body        *BlockExpression
}

type PipelineDecl struct {
	Token   lexer.Token
	Name    string
	Effects []string
	Stages  []PipelineStage
}

func (p *PipelineDecl) statementNode()       {}
func (p *PipelineDecl) TokenLiteral() string { return p.Token.Literal }

type PipelineStage struct {
	Kind string
	Expr Expression
}

type ToolDecl struct {
	Token            lexer.Token
	Name             string
	Description      string
	Capability       string
	Capabilities     []string
	Inputs           []Field
	OutputType       string
	Outputs          []Field
	Effects          []string
	EffectsDeclared  bool
	Ungoverned       bool
	UngovernedReason string
	Minted           bool
	ImportedFrom     string
	RemoteName       string
	Returns          []string
	ImportSink       string
	RunFn            *FnDecl
}

func (t *ToolDecl) statementNode()       {}
func (t *ToolDecl) TokenLiteral() string { return t.Token.Literal }

type AgentDecl struct {
	Token                  lexer.Token
	Name                   string
	Model                  string
	System                 string
	Tools                  []string
	MaxTurns               int
	MaxTokens              int
	DeprecatedBudgetTokens bool
	Budget                 *BudgetConfig
	Temperature            float64
	Outputs                []Field
	RetryInvalidOutput     int
	Circuit                *CircuitConfig
	Approval               *ApprovalConfig
	Effects                []string
	Capabilities           []string
}

type ApprovalConfig struct {
	OnTools         []string
	WhenFn          Expression
	TimeoutMs       int64
	OnTimeoutPolicy string
	Channel         string
	WebhookURL      string
}

type BudgetConfig struct {
	Tokens        int64
	USD           float64
	ToolCalls     int64
	WallMs        int64
	RepeatLimit   int
	Scope         string
	FallbackAgent string
}

type CircuitConfig struct {
	Threshold      int
	CooldownMs     int64
	FallbackAgent  string
	FallbackCached string
}

func (a *AgentDecl) statementNode()       {}
func (a *AgentDecl) TokenLiteral() string { return a.Token.Literal }

type MCPDecl struct {
	Token         lexer.Token
	Name          string
	ServerName    string
	Version       string
	Tools         []string
	Resources     []MCPResource
	Auth          string
	AuthArgs      []CallArg
	Transport     string
	Port          int
	Notifications []MCPNotificationDecl
}

type MCPNotificationDecl struct {
	Name   string
	Params []Field
}

type MCPResource struct {
	Name    string
	URI     string
	Content string
}

func (m *MCPDecl) statementNode()       {}
func (m *MCPDecl) TokenLiteral() string { return m.Token.Literal }

type ServiceDecl struct {
	Token           lexer.Token
	Name            string
	Prefix          string
	Effects         []string
	Middlewares     []MiddlewareRef
	Routes          []ServiceRoute
	Port            int
	Host            string
	TLS             bool
	TLSCert         string
	TLSKey          string
	TLSClientCA     string
	MetricsDisabled bool
}

type LeadingDotExpression struct {
	Token lexer.Token
	Name  string
	Args  []CallArg
}

func (l *LeadingDotExpression) expressionNode()      {}
func (l *LeadingDotExpression) TokenLiteral() string { return l.Token.Literal }

type MiddlewareRef struct {
	Name   string
	Method string
	Args   []Expression
}

func (s *ServiceDecl) statementNode()       {}
func (s *ServiceDecl) TokenLiteral() string { return s.Token.Literal }

type MeshDecl struct {
	Token             lexer.Token
	Name              string
	Pipeline          []string
	OnErrorPolicy     string
	OnErrorMaxRetries int
	Budget            *BudgetConfig
}

func (m *MeshDecl) statementNode()       {}
func (m *MeshDecl) TokenLiteral() string { return m.Token.Literal }

type TriggerDecl struct {
	Token         lexer.Token
	Name          string
	PayloadFields []Field
	OnEvent       Expression
	DebounceMs    int64
}

func (t *TriggerDecl) statementNode()       {}
func (t *TriggerDecl) TokenLiteral() string { return t.Token.Literal }

type EmitStatement struct {
	Token   lexer.Token
	Name    string
	Payload Expression
}

func (e *EmitStatement) statementNode()       {}
func (e *EmitStatement) TokenLiteral() string { return e.Token.Literal }

type ServiceRoute struct {
	Method        string
	Pattern       string
	Handler       string
	InlineHandler *FnDecl
}

type ProtocolDecl struct {
	Token   lexer.Token
	Name    string
	Methods []ProtocolMethod
}

func (p *ProtocolDecl) statementNode()       {}
func (p *ProtocolDecl) TokenLiteral() string { return p.Token.Literal }

type ProtocolMethod struct {
	Name       string
	Params     []Param
	ReturnType string
	Effects    []string
}

type ImplDecl struct {
	Token    lexer.Token
	Protocol string
	Target   string
	Methods  []*FnDecl
}

func (i *ImplDecl) statementNode()       {}
func (i *ImplDecl) TokenLiteral() string { return i.Token.Literal }

type EffectDecl struct {
	Token      lexer.Token
	Name       string
	Operations []EffectOperation
}

func (e *EffectDecl) statementNode()       {}
func (e *EffectDecl) TokenLiteral() string { return e.Token.Literal }

type CapabilityDecl struct {
	Token     lexer.Token
	Name      string
	Effects   []string
	AllowFlow []string
}

func (c *CapabilityDecl) statementNode()       {}
func (c *CapabilityDecl) TokenLiteral() string { return c.Token.Literal }

type EffectOperation struct {
	Name       string
	Params     []Param
	ReturnType string
}

type ImportStatement struct {
	Token lexer.Token
	Path  string
	Alias string
	Names []string
}

func (i *ImportStatement) statementNode()       {}
func (i *ImportStatement) TokenLiteral() string { return i.Token.Literal }

type TypeAliasDecl struct {
	Token    lexer.Token
	Name     string
	TypeExpr string
}

func (t *TypeAliasDecl) statementNode()       {}
func (t *TypeAliasDecl) TokenLiteral() string { return t.Token.Literal }

type LetStatement struct {
	Token      lexer.Token
	Name       string
	TypeExpr   string
	Capability string
	Value      Expression
}

func (l *LetStatement) statementNode()       {}
func (l *LetStatement) TokenLiteral() string { return l.Token.Literal }

type MutStatement struct {
	Token      lexer.Token
	Name       string
	TypeExpr   string
	Capability string
	Value      Expression
}

func (m *MutStatement) statementNode()       {}
func (m *MutStatement) TokenLiteral() string { return m.Token.Literal }

type ReturnStatement struct {
	Token lexer.Token
	Value Expression
}

func (r *ReturnStatement) statementNode()       {}
func (r *ReturnStatement) TokenLiteral() string { return r.Token.Literal }

type ExpressionStatement struct {
	Token      lexer.Token
	Expression Expression
}

func (e *ExpressionStatement) statementNode()       {}
func (e *ExpressionStatement) TokenLiteral() string { return e.Token.Literal }

type BreakStatement struct {
	Token lexer.Token
}

func (b *BreakStatement) statementNode()       {}
func (b *BreakStatement) TokenLiteral() string { return b.Token.Literal }

type ContinueStatement struct {
	Token lexer.Token
}

func (c *ContinueStatement) statementNode()       {}
func (c *ContinueStatement) TokenLiteral() string { return c.Token.Literal }

type Identifier struct {
	Token lexer.Token
	Value string
}

func (i *Identifier) expressionNode()      {}
func (i *Identifier) TokenLiteral() string { return i.Token.Literal }

type IntegerLiteral struct {
	Token lexer.Token
	Value int64
}

func (il *IntegerLiteral) expressionNode()      {}
func (il *IntegerLiteral) TokenLiteral() string { return il.Token.Literal }

type FloatLiteral struct {
	Token lexer.Token
	Value float64
}

func (fl *FloatLiteral) expressionNode()      {}
func (fl *FloatLiteral) TokenLiteral() string { return fl.Token.Literal }

type StringLiteral struct {
	Token lexer.Token
	Value string
}

func (sl *StringLiteral) expressionNode()      {}
func (sl *StringLiteral) TokenLiteral() string { return sl.Token.Literal }

type BooleanLiteral struct {
	Token lexer.Token
	Value bool
}

func (bl *BooleanLiteral) expressionNode()      {}
func (bl *BooleanLiteral) TokenLiteral() string { return bl.Token.Literal }

type NilLiteral struct {
	Token lexer.Token
}

func (nl *NilLiteral) expressionNode()      {}
func (nl *NilLiteral) TokenLiteral() string { return nl.Token.Literal }

type SelfExpression struct {
	Token lexer.Token
}

func (se *SelfExpression) expressionNode()      {}
func (se *SelfExpression) TokenLiteral() string { return se.Token.Literal }

type PrefixExpression struct {
	Token    lexer.Token
	Operator string
	Right    Expression
}

func (pe *PrefixExpression) expressionNode()      {}
func (pe *PrefixExpression) TokenLiteral() string { return pe.Token.Literal }

type InfixExpression struct {
	Token    lexer.Token
	Left     Expression
	Operator string
	Right    Expression
}

func (ie *InfixExpression) expressionNode()      {}
func (ie *InfixExpression) TokenLiteral() string { return ie.Token.Literal }

type PostfixExpression struct {
	Token    lexer.Token
	Left     Expression
	Operator string
}

func (pe *PostfixExpression) expressionNode()      {}
func (pe *PostfixExpression) TokenLiteral() string { return pe.Token.Literal }

type CallExpression struct {
	Token    lexer.Token
	Function Expression
	Args     []CallArg
}

func (ce *CallExpression) expressionNode()      {}
func (ce *CallExpression) TokenLiteral() string { return ce.Token.Literal }

type CallArg struct {
	Name  string
	Value Expression
}

type FieldAccessExpression struct {
	Token lexer.Token
	Left  Expression
	Field string
}

func (fa *FieldAccessExpression) expressionNode()      {}
func (fa *FieldAccessExpression) TokenLiteral() string { return fa.Token.Literal }

type IndexExpression struct {
	Token lexer.Token
	Left  Expression
	Index Expression
}

func (ie *IndexExpression) expressionNode()      {}
func (ie *IndexExpression) TokenLiteral() string { return ie.Token.Literal }

type ListLiteral struct {
	Token    lexer.Token
	Elements []Expression
}

func (ll *ListLiteral) expressionNode()      {}
func (ll *ListLiteral) TokenLiteral() string { return ll.Token.Literal }

type BlockExpression struct {
	Token      lexer.Token
	Statements []Statement
}

func (be *BlockExpression) expressionNode()      {}
func (be *BlockExpression) TokenLiteral() string { return be.Token.Literal }

type IfExpression struct {
	Token       lexer.Token
	Condition   Expression
	Consequence *BlockExpression
	Alternative *BlockExpression
}

func (ie *IfExpression) expressionNode()      {}
func (ie *IfExpression) TokenLiteral() string { return ie.Token.Literal }

type MatchExpression struct {
	Token   lexer.Token
	Subject Expression
	Arms    []MatchArm
}

func (me *MatchExpression) expressionNode()      {}
func (me *MatchExpression) TokenLiteral() string { return me.Token.Literal }

type MatchArm struct {
	Pattern MatchPattern
	Guard   Expression
	Body    Expression
}

type MatchPattern struct {
	Kind         string
	Value        string
	Bindings     []string
	ObjectFields []ObjectFieldPattern
}

type ObjectFieldPattern struct {
	Field      string
	Subpattern *MatchPattern
}

type LambdaExpression struct {
	Token      lexer.Token
	Params     []Param
	ReturnType string
	Body       *BlockExpression
}

func (le *LambdaExpression) expressionNode()      {}
func (le *LambdaExpression) TokenLiteral() string { return le.Token.Literal }

type SpawnExpression struct {
	Token lexer.Token
	Call  Expression
}

func (se *SpawnExpression) expressionNode()      {}
func (se *SpawnExpression) TokenLiteral() string { return se.Token.Literal }

type HandleExpression struct {
	Token      lexer.Token
	EffectName string
	Handler    Expression
	Body       *BlockExpression
}

func (he *HandleExpression) expressionNode()      {}
func (he *HandleExpression) TokenLiteral() string { return he.Token.Literal }

type AssignmentExpression struct {
	Token    lexer.Token
	Left     Expression
	Operator string
	Value    Expression
}

func (ae *AssignmentExpression) expressionNode()      {}
func (ae *AssignmentExpression) TokenLiteral() string { return ae.Token.Literal }

type ObjectLiteral struct {
	Token  lexer.Token
	Name   string
	Fields []ObjectLiteralField
}

func (ol *ObjectLiteral) expressionNode()      {}
func (ol *ObjectLiteral) TokenLiteral() string { return ol.Token.Literal }

type ObjectLiteralField struct {
	Name  string
	Value Expression
}

type ForInExpression struct {
	Token    lexer.Token
	Variable string
	Iterable Expression
	Body     *BlockExpression
}

func (f *ForInExpression) expressionNode()      {}
func (f *ForInExpression) TokenLiteral() string { return f.Token.Literal }

type WhileExpression struct {
	Token     lexer.Token
	Condition Expression
	Body      *BlockExpression
}

func (w *WhileExpression) expressionNode()      {}
func (w *WhileExpression) TokenLiteral() string { return w.Token.Literal }

type SpreadExpression struct {
	Token lexer.Token
	Value Expression
}

func (se *SpreadExpression) expressionNode()      {}
func (se *SpreadExpression) TokenLiteral() string { return se.Token.Literal }

type SuperExpression struct {
	Token lexer.Token
}

func (se *SuperExpression) expressionNode()      {}
func (se *SuperExpression) TokenLiteral() string { return se.Token.Literal }

type LetDestructureStatement struct {
	Token   lexer.Token
	Pattern DestructurePattern
	Value   Expression
}

func (ld *LetDestructureStatement) statementNode()       {}
func (ld *LetDestructureStatement) TokenLiteral() string { return ld.Token.Literal }

type DestructurePattern struct {
	Kind     string
	Names    []string
	RestName string
	RestIdx  int
}

type ExportStatement struct {
	Token lexer.Token
	Inner Statement
}

func (es *ExportStatement) statementNode()       {}
func (es *ExportStatement) TokenLiteral() string { return es.Token.Literal }

type EvalDecl struct {
	Token    lexer.Token
	Name     string
	Agent    string
	Prompt   Expression
	Script   []Expression
	Live     bool
	Runs     int
	PassRate float64
	Mocks    map[string]Expression
	Expect   []EvalEntry
}

type EvalEntry struct {
	Key   string
	Value Expression
	Line  int
	Col   int
}

func (e *EvalDecl) statementNode()       {}
func (e *EvalDecl) TokenLiteral() string { return e.Token.Literal }

type EvalStep struct {
	Tool  string
	Args  []CallArg
	Reply Expression
}

func QualifiedName(e Expression) string {
	switch n := e.(type) {
	case *Identifier:
		return n.Value
	case *FieldAccessExpression:
		if left, ok := n.Left.(*Identifier); ok {
			return left.Value + "." + n.Field
		}
	}
	return ""
}

func ParseEvalStep(e Expression) (EvalStep, bool) {
	call, ok := e.(*CallExpression)
	if !ok {
		return EvalStep{}, false
	}
	fn, ok := call.Function.(*Identifier)
	if !ok {
		return EvalStep{}, false
	}
	switch {
	case fn.Value == "call" && len(call.Args) >= 1:
		name := QualifiedName(call.Args[0].Value)
		if name == "" || call.Args[0].Name != "" {
			return EvalStep{}, false
		}
		return EvalStep{Tool: name, Args: call.Args[1:]}, true
	case fn.Value == "reply" && len(call.Args) == 1:
		return EvalStep{Reply: call.Args[0].Value}, true
	}
	return EvalStep{}, false
}

type MCPImportDecl struct {
	Token   lexer.Token
	Name    string
	Command []string
	URL     string
	Auth    Expression
	Tools   []MCPImportTool
}

type MCPImportTool struct {
	Name            string
	Effects         []string
	EffectsDeclared bool
	Returns         []string
	Sink            string
}

func (m *MCPImportDecl) statementNode()       {}
func (m *MCPImportDecl) TokenLiteral() string { return m.Token.Literal }
