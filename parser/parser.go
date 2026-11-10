package parser

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/adriangitvitz/yoru/lexer"
)

// Precedence levels for the Pratt parser.
const (
	_ int = iota
	LOWEST
	SEND_PREC    // <-
	NULLCOALESCE // ??
	OR_PREC      // ||
	AND_PREC     // &&
	EQUALS       // == !=
	LESSGREATER  // < > <= >=
	SUM          // + -
	PRODUCT      // * / %
	PREFIX       // -x !x
	POSTFIX      // x?
	CALL         // fn(x)
	FIELD        // obj.field obj[idx]
)

// precedences maps token types to their precedence levels.
var precedences = map[lexer.TokenType]int{
	lexer.SEND_OP:         SEND_PREC,
	lexer.DOUBLE_QUESTION: NULLCOALESCE,
	lexer.OR:              OR_PREC,
	lexer.AND:             AND_PREC,
	lexer.EQ:              EQUALS,
	lexer.NEQ:             EQUALS,
	lexer.LT:              LESSGREATER,
	lexer.GT:              LESSGREATER,
	lexer.LTE:             LESSGREATER,
	lexer.GTE:             LESSGREATER,
	lexer.PLUS:            SUM,
	lexer.MINUS:           SUM,
	lexer.STAR:            PRODUCT,
	lexer.SLASH:           PRODUCT,
	lexer.PERCENT:         PRODUCT,
	lexer.QUESTION:        POSTFIX,
	lexer.LPAREN:          CALL,
	lexer.DOT:             FIELD,
	lexer.LBRACKET:        FIELD,
	lexer.ASSIGN:          SEND_PREC,
	lexer.PLUS_ASSIGN:     SEND_PREC,
	lexer.MINUS_ASSIGN:    SEND_PREC,
}

type (
	prefixParseFn func() Expression
	infixParseFn  func(Expression) Expression
)

// Parser produces an AST from a lexer token stream.
type Parser struct {
	l         *lexer.Lexer
	curToken  lexer.Token
	peekToken lexer.Token
	errors    []string

	prefixParseFns map[lexer.TokenType]prefixParseFn
	infixParseFns  map[lexer.TokenType]infixParseFn
}

// New creates a parser from a lexer.
func New(l *lexer.Lexer) *Parser {
	p := &Parser{
		l:              l,
		errors:         []string{},
		prefixParseFns: make(map[lexer.TokenType]prefixParseFn),
		infixParseFns:  make(map[lexer.TokenType]infixParseFn),
	}

	// Register prefix parse functions
	p.registerPrefix(lexer.IDENT, p.parseIdentifier)
	p.registerPrefix(lexer.INT_LIT, p.parseIntegerLiteral)
	p.registerPrefix(lexer.FLOAT_LIT, p.parseFloatLiteral)
	p.registerPrefix(lexer.STRING_LIT, p.parseStringLiteral)
	p.registerPrefix(lexer.DURATION_LIT, p.parseDurationLiteral)
	p.registerPrefix(lexer.DOT, p.parseLeadingDotExpression)
	p.registerPrefix(lexer.TRUE, p.parseBooleanLiteral)
	p.registerPrefix(lexer.FALSE, p.parseBooleanLiteral)
	p.registerPrefix(lexer.NIL, p.parseNilLiteral)
	p.registerPrefix(lexer.SELF, p.parseSelfExpression)
	p.registerPrefix(lexer.BANG, p.parsePrefixExpression)
	p.registerPrefix(lexer.MINUS, p.parsePrefixExpression)
	p.registerPrefix(lexer.LPAREN, p.parseGroupedExpression)
	p.registerPrefix(lexer.LBRACKET, p.parseListLiteral)
	p.registerPrefix(lexer.LBRACE, p.parseBlockExpression)
	p.registerPrefix(lexer.IF, p.parseIfExpression)
	p.registerPrefix(lexer.MATCH, p.parseMatchExpression)
	p.registerPrefix(lexer.FN, p.parseLambdaExpression)
	p.registerPrefix(lexer.SPAWN, p.parseSpawnExpression)
	p.registerPrefix(lexer.HANDLE, p.parseHandleExpression)
	p.registerPrefix(lexer.FOR, p.parseForInExpression)
	p.registerPrefix(lexer.SEND, p.parseKeywordAsIdentifier)
	p.registerPrefix(lexer.RECEIVE, p.parseKeywordAsIdentifier)
	p.registerPrefix(lexer.EMIT, p.parseKeywordAsIdentifier)
	p.registerPrefix(lexer.YIELD, p.parseKeywordAsIdentifier)
	p.registerPrefix(lexer.SPREAD, p.parseSpreadExpression)
	p.registerPrefix(lexer.SUPER, p.parseSuperExpression)
	p.registerPrefix(lexer.WHILE, p.parseWhileExpression)

	// Register infix parse functions
	p.registerInfix(lexer.PLUS, p.parseInfixExpression)
	p.registerInfix(lexer.MINUS, p.parseInfixExpression)
	p.registerInfix(lexer.STAR, p.parseInfixExpression)
	p.registerInfix(lexer.SLASH, p.parseInfixExpression)
	p.registerInfix(lexer.PERCENT, p.parseInfixExpression)
	p.registerInfix(lexer.EQ, p.parseInfixExpression)
	p.registerInfix(lexer.NEQ, p.parseInfixExpression)
	p.registerInfix(lexer.LT, p.parseInfixExpression)
	p.registerInfix(lexer.GT, p.parseInfixExpression)
	p.registerInfix(lexer.LTE, p.parseInfixExpression)
	p.registerInfix(lexer.GTE, p.parseInfixExpression)
	p.registerInfix(lexer.AND, p.parseInfixExpression)
	p.registerInfix(lexer.OR, p.parseInfixExpression)
	p.registerInfix(lexer.SEND_OP, p.parseInfixExpression)
	p.registerInfix(lexer.DOUBLE_QUESTION, p.parseInfixExpression)
	p.registerInfix(lexer.ASSIGN, p.parseAssignmentExpression)
	p.registerInfix(lexer.PLUS_ASSIGN, p.parseAssignmentExpression)
	p.registerInfix(lexer.MINUS_ASSIGN, p.parseAssignmentExpression)
	p.registerInfix(lexer.DOT, p.parseFieldAccessExpression)
	p.registerInfix(lexer.LPAREN, p.parseCallExpression)
	p.registerInfix(lexer.LBRACKET, p.parseIndexExpression)
	p.registerInfix(lexer.QUESTION, p.parsePostfixExpression)

	// Read two tokens to initialize curToken and peekToken
	p.nextToken()
	p.nextToken()

	return p
}

// Errors returns the parser's error list.
func (p *Parser) Errors() []string {
	return p.errors
}

// ParseProgram parses the entire program and returns the AST root.
func (p *Parser) ParseProgram() *Program {
	program := &Program{}

	for p.curToken.Type != lexer.EOF {
		stmt := p.parseStatement()
		if stmt != nil {
			program.Statements = append(program.Statements, stmt)
		}
		p.nextToken()
	}

	return program
}

// ---------------------------------------------------------------------------
// Token helpers
// ---------------------------------------------------------------------------

func (p *Parser) nextToken() {
	p.curToken = p.peekToken
	for {
		p.peekToken = p.l.NextToken()
		if p.peekToken.Type != lexer.NEWLINE {
			break
		}
	}
}

func (p *Parser) curTokenIs(t lexer.TokenType) bool {
	return p.curToken.Type == t
}

func (p *Parser) peekTokenIs(t lexer.TokenType) bool {
	return p.peekToken.Type == t
}

func (p *Parser) expectPeek(t lexer.TokenType) bool {
	if p.peekTokenIs(t) {
		p.nextToken()
		return true
	}
	p.peekError(t)
	return false
}

func (p *Parser) peekError(t lexer.TokenType) {
	msg := fmt.Sprintf("expected next token to be %s, got %s instead (line %d, col %d)",
		t, p.peekToken.Type, p.peekToken.Line, p.peekToken.Col)
	p.errors = append(p.errors, msg)
}

func (p *Parser) noPrefixParseFnError(t lexer.TokenType) {
	msg := fmt.Sprintf("no prefix parse function for %s found (line %d, col %d)",
		t, p.curToken.Line, p.curToken.Col)
	p.errors = append(p.errors, msg)
}

func (p *Parser) registerPrefix(tokenType lexer.TokenType, fn prefixParseFn) {
	p.prefixParseFns[tokenType] = fn
}

func (p *Parser) registerInfix(tokenType lexer.TokenType, fn infixParseFn) {
	p.infixParseFns[tokenType] = fn
}

func (p *Parser) peekPrecedence() int {
	if p, ok := precedences[p.peekToken.Type]; ok {
		return p
	}
	return LOWEST
}

func (p *Parser) curPrecedence() int {
	if p, ok := precedences[p.curToken.Type]; ok {
		return p
	}
	return LOWEST
}

// ---------------------------------------------------------------------------
// Statement parsing
// ---------------------------------------------------------------------------

func (p *Parser) parseStatement() Statement {
	switch p.curToken.Type {
	case lexer.LET:
		return p.parseLetStatement()
	case lexer.MUT:
		return p.parseMutStatement()
	case lexer.RETURN:
		return p.parseReturnStatement()
	case lexer.BREAK:
		// Leave curToken AT `break`; the enclosing block's loop will advance.
		return &BreakStatement{Token: p.curToken}
	case lexer.CONTINUE:
		return &ContinueStatement{Token: p.curToken}
	case lexer.FN:
		// fn as declaration (named) vs expression (lambda) — check peek for IDENT
		if p.peekTokenIs(lexer.IDENT) {
			return p.parseFnDecl()
		}
		return p.parseExpressionStatement()
	case lexer.OBJECT:
		return p.parseObjectDecl()
	case lexer.ENUM:
		return p.parseEnumDecl()
	case lexer.ACTOR:
		return p.parseActorDecl()
	case lexer.PIPELINE:
		return p.parsePipelineDecl()
	case lexer.TOOL:
		return p.parseToolDecl()
	case lexer.AGENT:
		return p.parseAgentDecl()
	case lexer.MCP:
		return p.parseMCPDecl()
	case lexer.MESH:
		return p.parseMeshDecl()
	case lexer.SERVICE:
		return p.parseServiceDecl()
	case lexer.EFFECT:
		// effect Name { ... } — custom effect declaration
		if p.peekTokenIs(lexer.IDENT) {
			return p.parseEffectDecl()
		}
		return p.parseExpressionStatement()
	case lexer.PROTOCOL:
		return p.parseProtocolDecl()
	case lexer.IMPL:
		return p.parseImplDecl()
	case lexer.TYPE:
		return p.parseTypeAliasDecl()
	case lexer.IMPORT:
		return p.parseImportStatement()
	case lexer.EXPORT:
		return p.parseExportStatement()
	case lexer.EMIT:
		// `emit TriggerName({...})` statement form (Session 30). The
		// expression-statement fallback used to pick `emit` up as an
		// identifier via parseKeywordAsIdentifier — now that we're
		// claiming the keyword, that fallback is unreachable for emit.
		return p.parseEmitStatement()
	default:
		// Contextual identifier: `trigger TriggerName { ... }` at top
		// level. `trigger` is NOT a reserved keyword to avoid breaking
		// any user code that uses it as a variable name; we recognize
		// it only when followed by an identifier and `{`.
		if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "trigger" &&
			p.peekTokenIs(lexer.IDENT) {
			return p.parseTriggerDecl()
		}
		// `capability <Name> { effect: [...] }` — a permission-capability
		// grant (Session 35). Contextual, same guard as `trigger`: only a
		// declaration when followed by an identifier name, so a variable
		// named `capability` is unaffected.
		if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "capability" &&
			p.peekTokenIs(lexer.IDENT) {
			return p.parseCapabilityDecl()
		}
		if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "eval" &&
			p.peekTokenIs(lexer.IDENT) {
			return p.parseEvalDecl()
		}
		return p.parseExpressionStatement()
	}
}

func (p *Parser) parseLetStatement() Statement {
	letToken := p.curToken

	// Check for destructure: let [a, b, ...rest] = expr
	if p.peekTokenIs(lexer.LBRACKET) {
		return p.parseLetDestructure(letToken)
	}

	stmt := &LetStatement{Token: letToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	stmt.Name = p.curToken.Literal

	if p.peekTokenIs(lexer.COLON) {
		p.nextToken() // consume ':'
		p.nextToken() // move to type or capability

		// Check for capability keyword
		if p.isCapability(p.curToken.Type) {
			stmt.Capability = p.curToken.Literal
			p.nextToken() // move past capability to type name
		}
		stmt.TypeExpr = p.parseTypeExpr()
	}

	if !p.expectPeek(lexer.ASSIGN) {
		return nil
	}
	p.nextToken() // move past '='

	stmt.Value = p.parseExpression(LOWEST)

	if p.peekTokenIs(lexer.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

func (p *Parser) parseMutStatement() *MutStatement {
	stmt := &MutStatement{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	stmt.Name = p.curToken.Literal

	if p.peekTokenIs(lexer.COLON) {
		p.nextToken() // consume ':'
		p.nextToken() // move to type or capability

		if p.isCapability(p.curToken.Type) {
			stmt.Capability = p.curToken.Literal
			p.nextToken()
		}
		stmt.TypeExpr = p.parseTypeExpr()
	}

	if !p.expectPeek(lexer.ASSIGN) {
		return nil
	}
	p.nextToken() // move past '='

	stmt.Value = p.parseExpression(LOWEST)

	if p.peekTokenIs(lexer.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

func (p *Parser) parseReturnStatement() *ReturnStatement {
	stmt := &ReturnStatement{Token: p.curToken}
	p.nextToken()

	stmt.Value = p.parseExpression(LOWEST)

	if p.peekTokenIs(lexer.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

func (p *Parser) parseExpressionStatement() *ExpressionStatement {
	stmt := &ExpressionStatement{Token: p.curToken}
	stmt.Expression = p.parseExpression(LOWEST)

	if p.peekTokenIs(lexer.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

// ---------------------------------------------------------------------------
// Pratt expression parser
// ---------------------------------------------------------------------------

func (p *Parser) parseExpression(precedence int) Expression {
	prefix := p.prefixParseFns[p.curToken.Type]
	if prefix == nil {
		p.noPrefixParseFnError(p.curToken.Type)
		return nil
	}
	leftExp := prefix()

	for !p.peekTokenIs(lexer.SEMICOLON) && !p.peekTokenIs(lexer.EOF) && precedence < p.peekPrecedence() {
		infix := p.infixParseFns[p.peekToken.Type]
		if infix == nil {
			return leftExp
		}
		p.nextToken()
		leftExp = infix(leftExp)
	}

	return leftExp
}

// ---------------------------------------------------------------------------
// Prefix parse functions
// ---------------------------------------------------------------------------

func (p *Parser) parseIdentifier() Expression {
	ident := &Identifier{Token: p.curToken, Value: p.curToken.Literal}

	// Check for object literal: UpperCase identifier followed by {
	if len(ident.Value) > 0 && ident.Value[0] >= 'A' && ident.Value[0] <= 'Z' && p.peekTokenIs(lexer.LBRACE) {
		return p.parseObjectLiteral(ident.Value)
	}

	return ident
}

func (p *Parser) parseObjectLiteral(name string) Expression {
	tok := p.curToken
	p.nextToken() // consume '{'

	ol := &ObjectLiteral{Token: tok, Name: name}

	if p.peekTokenIs(lexer.RBRACE) {
		p.nextToken()
		return ol
	}

	for {
		p.nextToken() // move to field name
		if p.curTokenIs(lexer.RBRACE) || p.curTokenIs(lexer.EOF) {
			break
		}

		fieldName := p.curToken.Literal

		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken() // move to value

		value := p.parseExpression(LOWEST)
		ol.Fields = append(ol.Fields, ObjectLiteralField{Name: fieldName, Value: value})

		// After parsing a value expression (e.g. a lambda), curToken may be at
		// the inner expression's closing '}'. Check peekToken to decide whether
		// we've reached the end of the ObjectLiteral.
		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken() // consume ','
			continue
		}
		if p.peekTokenIs(lexer.RBRACE) {
			p.nextToken() // consume the ObjectLiteral's closing '}'
			break
		}
		// If peek is neither comma nor rbrace, the next iteration will handle it
	}

	return ol
}

func (p *Parser) parseIntegerLiteral() Expression {
	lit := &IntegerLiteral{Token: p.curToken}
	value, err := strconv.ParseInt(p.curToken.Literal, 10, 64)
	if err != nil {
		msg := fmt.Sprintf("could not parse %q as integer", p.curToken.Literal)
		p.errors = append(p.errors, msg)
		return nil
	}
	lit.Value = value
	return lit
}

// parseDurationLiteral converts a `60s` / `500ms` / `1.5h` token into an
// IntegerLiteral whose Value is the canonical millisecond count. Treating
// durations as plain integers downstream keeps the type system simple —
// callers can use any arithmetic they want without a new value kind —
// while the lexer-level token preserves the original literal for error
// messages and tooling.
func (p *Parser) parseDurationLiteral() Expression {
	tok := p.curToken
	millis, err := durationLiteralToMillis(tok.Literal)
	if err != nil {
		p.errors = append(p.errors,
			fmt.Sprintf("invalid duration literal %q: %s (line %d, col %d)",
				tok.Literal, err.Error(), tok.Line, tok.Col))
		return nil
	}
	return &IntegerLiteral{Token: tok, Value: millis}
}

// durationLiteralToMillis splits `<number><unit>` and returns ms. Unit
// must be one of ns, us, ms, s, m, h (matches the lexer's accepted set).
func durationLiteralToMillis(lit string) (int64, error) {
	// Find where the numeric prefix ends.
	i := 0
	for i < len(lit) && (lit[i] >= '0' && lit[i] <= '9' || lit[i] == '.') {
		i++
	}
	if i == 0 || i == len(lit) {
		return 0, fmt.Errorf("missing numeric prefix or unit")
	}
	numStr, unit := lit[:i], lit[i:]
	num, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, err
	}
	switch unit {
	case "ns":
		return int64(num / 1e6), nil
	case "us":
		return int64(num / 1e3), nil
	case "ms":
		return int64(num), nil
	case "s":
		return int64(num * 1000), nil
	case "m":
		return int64(num * 60 * 1000), nil
	case "h":
		return int64(num * 3600 * 1000), nil
	}
	return 0, fmt.Errorf("unknown unit %q", unit)
}

// parseLeadingDotExpression handles `.name` or `.name(args...)` in
// expression position. See LeadingDotExpression in ast.go for the
// semantics.
func (p *Parser) parseLeadingDotExpression() Expression {
	tok := p.curToken // DOT
	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	expr := &LeadingDotExpression{Token: tok, Name: p.curToken.Literal}

	if !p.peekTokenIs(lexer.LPAREN) {
		return expr
	}
	p.nextToken() // consume '('
	if p.peekTokenIs(lexer.RPAREN) {
		p.nextToken() // consume ')'
		return expr
	}
	for {
		p.nextToken() // move to arg start
		arg := CallArg{}
		if p.curTokenIs(lexer.IDENT) && p.peekTokenIs(lexer.COLON) {
			arg.Name = p.curToken.Literal
			p.nextToken() // consume ':'
			p.nextToken() // move to value
		}
		arg.Value = p.parseExpression(LOWEST)
		expr.Args = append(expr.Args, arg)
		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken() // consume ','
			continue
		}
		break
	}
	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	return expr
}

func (p *Parser) parseFloatLiteral() Expression {
	lit := &FloatLiteral{Token: p.curToken}
	value, err := strconv.ParseFloat(p.curToken.Literal, 64)
	if err != nil {
		msg := fmt.Sprintf("could not parse %q as float", p.curToken.Literal)
		p.errors = append(p.errors, msg)
		return nil
	}
	lit.Value = value
	return lit
}

func (p *Parser) parseStringLiteral() Expression {
	return &StringLiteral{Token: p.curToken, Value: p.curToken.Literal}
}

func (p *Parser) parseBooleanLiteral() Expression {
	return &BooleanLiteral{Token: p.curToken, Value: p.curTokenIs(lexer.TRUE)}
}

func (p *Parser) parseNilLiteral() Expression {
	return &NilLiteral{Token: p.curToken}
}

func (p *Parser) parseSelfExpression() Expression {
	return &SelfExpression{Token: p.curToken}
}

func (p *Parser) parseKeywordAsIdentifier() Expression {
	return &Identifier{Token: p.curToken, Value: p.curToken.Literal}
}

func (p *Parser) parsePrefixExpression() Expression {
	expr := &PrefixExpression{Token: p.curToken, Operator: p.curToken.Literal}
	p.nextToken()
	expr.Right = p.parseExpression(PREFIX)
	return expr
}

func (p *Parser) parseGroupedExpression() Expression {
	p.nextToken()
	exp := p.parseExpression(LOWEST)
	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	return exp
}

func (p *Parser) parseListLiteral() Expression {
	lit := &ListLiteral{Token: p.curToken}
	lit.Elements = p.parseExpressionList(lexer.RBRACKET)
	return lit
}

func (p *Parser) parseBlockExpression() Expression {
	tok := p.curToken // LBRACE
	p.nextToken()

	// Disambiguate `{ ident : ... }` as a bare ObjectLiteral with empty Name.
	// `{}` and `{ stmt; ... }` continue to be BlockExpression.
	if p.curTokenIs(lexer.IDENT) && p.peekTokenIs(lexer.COLON) {
		return p.parseBareObjectLiteralBody(tok)
	}

	block := &BlockExpression{Token: tok}
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		stmt := p.parseStatement()
		if stmt != nil {
			block.Statements = append(block.Statements, stmt)
		}
		p.nextToken()
	}

	return block
}

// parseBareObjectLiteralBody parses fields of an unnamed object literal,
// starting with curToken positioned at the first field name.
func (p *Parser) parseBareObjectLiteralBody(open lexer.Token) Expression {
	ol := &ObjectLiteral{Token: open, Name: ""}
	for {
		if !p.curTokenIs(lexer.IDENT) {
			p.errors = append(p.errors,
				fmt.Sprintf("expected field name in object literal, got %s (line %d, col %d)",
					p.curToken.Type, p.curToken.Line, p.curToken.Col))
			return nil
		}
		fieldName := p.curToken.Literal
		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken() // move to value
		value := p.parseExpression(LOWEST)
		ol.Fields = append(ol.Fields, ObjectLiteralField{Name: fieldName, Value: value})

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken() // consume ','
			p.nextToken() // move to next field name
			continue
		}
		if p.peekTokenIs(lexer.RBRACE) {
			p.nextToken() // consume '}'
			return ol
		}
		// Trailing comma already-consumed-and-empty case
		if p.curTokenIs(lexer.RBRACE) {
			return ol
		}
		// Unexpected token
		p.errors = append(p.errors,
			fmt.Sprintf("expected ',' or '}' in object literal, got %s (line %d, col %d)",
				p.peekToken.Type, p.peekToken.Line, p.peekToken.Col))
		return nil
	}
}

func (p *Parser) parseIfExpression() Expression {
	expr := &IfExpression{Token: p.curToken}
	p.nextToken()

	expr.Condition = p.parseExpression(LOWEST)

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	expr.Consequence = p.parseBlockExpressionBody()

	if p.peekTokenIs(lexer.ELSE) {
		p.nextToken()
		// Allow `else if ...` as a chain by wrapping the chained if-expression
		// in a single-statement BlockExpression. This keeps the AST shape
		// stable (Alternative is always *BlockExpression) while letting users
		// write the natural form.
		if p.peekTokenIs(lexer.IF) {
			p.nextToken() // consume IF; parseIfExpression starts at this token
			chained := p.parseIfExpression()
			if chained == nil {
				return nil
			}
			expr.Alternative = &BlockExpression{
				Token: p.curToken,
				Statements: []Statement{
					&ExpressionStatement{Token: p.curToken, Expression: chained},
				},
			}
		} else {
			if !p.expectPeek(lexer.LBRACE) {
				return nil
			}
			expr.Alternative = p.parseBlockExpressionBody()
		}
	}

	return expr
}

func (p *Parser) parseBlockExpressionBody() *BlockExpression {
	block := &BlockExpression{Token: p.curToken}
	p.nextToken()

	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		stmt := p.parseStatement()
		if stmt != nil {
			block.Statements = append(block.Statements, stmt)
		}
		p.nextToken()
	}

	return block
}

func (p *Parser) parseMatchExpression() Expression {
	expr := &MatchExpression{Token: p.curToken}
	p.nextToken()

	expr.Subject = p.parseExpression(LOWEST)

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	p.nextToken()

	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		arm := p.parseMatchArm()
		expr.Arms = append(expr.Arms, arm)

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken()
		}
		p.nextToken()
	}

	return expr
}

func (p *Parser) parseMatchArm() MatchArm {
	arm := MatchArm{}
	arm.Pattern = p.parseMatchPattern()

	// Optional guard: `pattern if condition => body`
	if p.peekTokenIs(lexer.IF) {
		p.nextToken() // consume IF
		p.nextToken() // advance to start of condition expression
		arm.Guard = p.parseExpression(LOWEST)
	}

	if !p.expectPeek(lexer.FAT_ARROW) {
		return arm
	}
	p.nextToken()
	arm.Body = p.parseExpression(LOWEST)

	return arm
}

func (p *Parser) parseMatchPattern() MatchPattern {
	pat := MatchPattern{}

	switch {
	case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "_":
		pat.Kind = "wildcard"
		pat.Value = "_"

	case p.curTokenIs(lexer.INT_LIT) || p.curTokenIs(lexer.FLOAT_LIT):
		pat.Kind = "literal"
		pat.Value = p.curToken.Literal

	case p.curTokenIs(lexer.STRING_LIT):
		pat.Kind = "literal"
		pat.Value = p.curToken.Literal

	case p.curTokenIs(lexer.IDENT):
		var name strings.Builder
		name.WriteString(p.curToken.Literal)

		// Check for qualified path: Ident.Ident
		for p.peekTokenIs(lexer.DOT) {
			p.nextToken() // consume '.'
			p.nextToken() // consume next ident
			name.WriteString("." + p.curToken.Literal)
		}

		// Check for destructuring: Name(binding, ...)
		if p.peekTokenIs(lexer.LPAREN) {
			pat.Kind = "destructure"
			pat.Value = name.String()
			p.nextToken() // consume '('
			for !p.peekTokenIs(lexer.RPAREN) && !p.peekTokenIs(lexer.EOF) {
				p.nextToken()
				pat.Bindings = append(pat.Bindings, p.curToken.Literal)
				if p.peekTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}
			p.nextToken() // consume ')'
		} else if p.peekTokenIs(lexer.LBRACE) {
			// Object-style destructure: Name { field } or Name { field: pattern }
			pat.Kind = "object_destructure"
			pat.Value = name.String()
			p.nextToken() // consume '{'
			for !p.peekTokenIs(lexer.RBRACE) && !p.peekTokenIs(lexer.EOF) {
				p.nextToken()
				if !p.curTokenIs(lexer.IDENT) {
					p.errors = append(p.errors,
						fmt.Sprintf("expected field name inside object pattern, got %s (line %d, col %d)",
							p.curToken.Type, p.curToken.Line, p.curToken.Col))
					return pat
				}
				field := ObjectFieldPattern{Field: p.curToken.Literal}
				if p.peekTokenIs(lexer.COLON) {
					p.nextToken() // consume ':'
					p.nextToken() // move onto the subpattern's first token
					sub := p.parseMatchPattern()
					field.Subpattern = &sub
				}
				pat.ObjectFields = append(pat.ObjectFields, field)
				if p.peekTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}
			p.nextToken() // consume '}'
		} else {
			pat.Kind = "identifier"
			pat.Value = name.String()
		}

	default:
		pat.Kind = "identifier"
		pat.Value = p.curToken.Literal
	}

	return pat
}

func (p *Parser) parseLambdaExpression() Expression {
	le := &LambdaExpression{Token: p.curToken}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	le.Params = p.parseFnParams()

	if p.peekTokenIs(lexer.ARROW) {
		p.nextToken()
		p.nextToken()
		le.ReturnType = p.parseTypeExpr()
	}

	// Arrow shorthand: fn(x) => expr  or  fn(x) -> T => expr
	if p.peekTokenIs(lexer.FAT_ARROW) {
		p.nextToken() // consume '=>'
		p.nextToken() // move to expression
		bodyExpr := p.parseExpression(LOWEST)
		le.Body = &BlockExpression{
			Token: p.curToken,
			Statements: []Statement{
				&ExpressionStatement{Token: p.curToken, Expression: bodyExpr},
			},
		}
		return le
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	le.Body = p.parseBlockExpressionBody()

	return le
}

func (p *Parser) parseSpawnExpression() Expression {
	expr := &SpawnExpression{Token: p.curToken}
	p.nextToken()
	expr.Call = p.parseExpression(LOWEST)
	return expr
}

func (p *Parser) parseHandleExpression() Expression {
	expr := &HandleExpression{Token: p.curToken}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	p.nextToken()
	expr.EffectName = p.curToken.Literal
	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}

	// { using: handler_expr }
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	p.nextToken() // move to 'using'
	// Expect identifier "using"
	if p.curToken.Literal != "using" {
		p.errors = append(p.errors, fmt.Sprintf("expected 'using' in handle block, got %s", p.curToken.Literal))
		return nil
	}
	if !p.expectPeek(lexer.COLON) {
		return nil
	}
	p.nextToken()
	expr.Handler = p.parseExpression(LOWEST)

	if !p.expectPeek(lexer.RBRACE) {
		return nil
	}

	// 'in' keyword
	if !p.expectPeek(lexer.IN) {
		return nil
	}

	// { body }
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	expr.Body = p.parseBlockExpressionBody()

	return expr
}

func (p *Parser) parseForInExpression() Expression {
	expr := &ForInExpression{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	expr.Variable = p.curToken.Literal

	if !p.expectPeek(lexer.IN) {
		return nil
	}
	p.nextToken()

	expr.Iterable = p.parseExpression(LOWEST)

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	expr.Body = p.parseBlockExpressionBody()

	return expr
}

func (p *Parser) parseWhileExpression() Expression {
	expr := &WhileExpression{Token: p.curToken}
	p.nextToken()

	expr.Condition = p.parseExpression(LOWEST)

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	expr.Body = p.parseBlockExpressionBody()

	return expr
}

// ---------------------------------------------------------------------------
// Infix parse functions
// ---------------------------------------------------------------------------

func (p *Parser) parseInfixExpression(left Expression) Expression {
	expr := &InfixExpression{
		Token:    p.curToken,
		Left:     left,
		Operator: p.curToken.Literal,
	}
	precedence := p.curPrecedence()
	p.nextToken()
	expr.Right = p.parseExpression(precedence)
	return expr
}

func (p *Parser) parseAssignmentExpression(left Expression) Expression {
	expr := &AssignmentExpression{
		Token:    p.curToken,
		Left:     left,
		Operator: p.curToken.Literal,
	}
	p.nextToken()
	expr.Value = p.parseExpression(LOWEST)
	return expr
}

func (p *Parser) parseFieldAccessExpression(left Expression) Expression {
	expr := &FieldAccessExpression{Token: p.curToken, Left: left}
	p.nextToken()
	expr.Field = p.curToken.Literal
	return expr
}

func (p *Parser) parseCallExpression(function Expression) Expression {
	expr := &CallExpression{Token: p.curToken, Function: function}
	expr.Args = p.parseCallArgs()
	return expr
}

func (p *Parser) parseCallArgs() []CallArg {
	var args []CallArg

	if p.peekTokenIs(lexer.RPAREN) {
		p.nextToken()
		return args
	}

	p.nextToken()

	for {
		arg := CallArg{}

		// Check for named arg: ident COLON expr
		if p.curTokenIs(lexer.IDENT) && p.peekTokenIs(lexer.COLON) {
			arg.Name = p.curToken.Literal
			p.nextToken() // consume ':'
			p.nextToken() // move to value
		}

		arg.Value = p.parseExpression(LOWEST)
		args = append(args, arg)

		if !p.peekTokenIs(lexer.COMMA) {
			break
		}
		p.nextToken() // consume ','
		p.nextToken() // move to next arg
	}

	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	return args
}

func (p *Parser) parseIndexExpression(left Expression) Expression {
	expr := &IndexExpression{Token: p.curToken, Left: left}
	p.nextToken()
	expr.Index = p.parseExpression(LOWEST)
	if !p.expectPeek(lexer.RBRACKET) {
		return nil
	}
	return expr
}

func (p *Parser) parsePostfixExpression(left Expression) Expression {
	return &PostfixExpression{
		Token:    p.curToken,
		Left:     left,
		Operator: p.curToken.Literal,
	}
}

// ---------------------------------------------------------------------------
// Declaration parsers
// ---------------------------------------------------------------------------

func (p *Parser) parseObjectDecl() *ObjectDecl {
	decl := &ObjectDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if p.curTokenIs(lexer.DELEGATE) {
			// delegate name: Type
			if !p.expectPeek(lexer.IDENT) {
				return nil
			}
			name := p.curToken.Literal
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			typeExpr := p.parseTypeExpr()
			decl.Delegates = append(decl.Delegates, DelegateField{Name: name, TypeExpr: typeExpr})
			if p.peekTokenIs(lexer.COMMA) {
				p.nextToken()
			}
			p.nextToken()
			continue
		}

		// Regular field
		field := Field{}
		field.Name = p.curToken.Literal

		if !p.expectPeek(lexer.COLON) {
			return decl
		}
		p.nextToken()
		field.TypeExpr = p.parseTypeExpr()

		if p.peekTokenIs(lexer.ASSIGN) {
			p.nextToken()
			p.nextToken()
			field.Default = p.parseExpression(LOWEST)
		}

		if p.peekTokenIs(lexer.AT) {
			p.nextToken()
			field.Annotation = p.parseAnnotation()
		}

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken()
		}

		decl.Fields = append(decl.Fields, field)
		p.nextToken()
	}

	return decl
}

func (p *Parser) parseFieldList() []Field {
	var fields []Field

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		field := Field{}
		field.Name = p.curToken.Literal

		if !p.expectPeek(lexer.COLON) {
			return fields
		}
		p.nextToken()
		field.TypeExpr = p.parseTypeExpr()

		// Check for default value
		if p.peekTokenIs(lexer.ASSIGN) {
			p.nextToken() // consume '='
			p.nextToken()
			field.Default = p.parseExpression(LOWEST)
		}

		// Check for annotation
		if p.peekTokenIs(lexer.AT) {
			p.nextToken()
			field.Annotation = p.parseAnnotation()
		}

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken()
		}

		fields = append(fields, field)
		p.nextToken()
	}

	return fields
}

func (p *Parser) parseAnnotation() *Annotation {
	ann := &Annotation{}
	p.nextToken() // move to annotation name
	ann.Name = p.curToken.Literal

	if p.peekTokenIs(lexer.LPAREN) {
		p.nextToken() // consume '('
		ann.Args = p.parseExpressionList(lexer.RPAREN)
	}

	return ann
}

func (p *Parser) parseEnumDecl() *EnumDecl {
	decl := &EnumDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		variant := EnumVariant{Name: p.curToken.Literal}

		if p.peekTokenIs(lexer.LPAREN) {
			p.nextToken() // consume '('
			variant.Fields = p.parseEnumVariantFields()
		}

		decl.Variants = append(decl.Variants, variant)

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken()
		}
		p.nextToken()
	}

	return decl
}

func (p *Parser) parseEnumVariantFields() []Field {
	var fields []Field

	p.nextToken() // move past '('
	for !p.curTokenIs(lexer.RPAREN) && !p.curTokenIs(lexer.EOF) {
		field := Field{Name: p.curToken.Literal}

		if p.peekTokenIs(lexer.COLON) {
			p.nextToken() // consume ':'
			p.nextToken()
			field.TypeExpr = p.parseTypeExpr()
		}

		fields = append(fields, field)

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken()
		}
		p.nextToken()
	}

	return fields
}

func (p *Parser) parseFnDecl() *FnDecl {
	decl := &FnDecl{Token: p.curToken}

	p.nextToken() // move to fn name
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	decl.Params = p.parseFnParams()

	if p.peekTokenIs(lexer.ARROW) {
		p.nextToken() // consume '->'
		p.nextToken()
		decl.ReturnType = p.parseTypeExpr()
	}

	if p.peekTokenIs(lexer.EFFECT) {
		p.nextToken() // consume 'effect'
		decl.Effects = p.parseEffectList()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	decl.Body = p.parseBlockExpressionBody()

	return decl
}

func (p *Parser) parseFnParams() []Param {
	var params []Param

	if p.peekTokenIs(lexer.RPAREN) {
		p.nextToken()
		return params
	}

	p.nextToken()
	for {
		param := Param{}

		if p.curTokenIs(lexer.SELF) {
			param.Name = "self"
			params = append(params, param)
			if p.peekTokenIs(lexer.COMMA) {
				p.nextToken()
				p.nextToken()
				continue
			}
			break
		}

		param.Name = p.curToken.Literal

		if p.peekTokenIs(lexer.COLON) {
			p.nextToken() // consume ':'
			p.nextToken()

			if p.isCapability(p.curToken.Type) {
				param.Capability = p.curToken.Literal
				p.nextToken()
			}
			param.TypeExpr = p.parseTypeExpr()
		}

		// Default value
		if p.peekTokenIs(lexer.ASSIGN) {
			p.nextToken() // consume '='
			p.nextToken()
			param.Default = p.parseExpression(LOWEST)
		}

		params = append(params, param)

		if !p.peekTokenIs(lexer.COMMA) {
			break
		}
		p.nextToken() // consume ','
		p.nextToken() // move to next param
	}

	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	return params
}

func (p *Parser) parseEffectList() []string {
	var effects []string

	if !p.expectPeek(lexer.LBRACKET) {
		return effects
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
		effects = append(effects, p.curToken.Literal)
		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken()
		}
		p.nextToken()
	}

	return effects
}

// parseCapabilityDecl parses a top-level `capability <Name> { effect: [...] }`
// permission-capability grant (Session 35, governance Item 2a). Called with
// the current token on the `capability` IDENT.
func (p *Parser) parseCapabilityDecl() *CapabilityDecl {
	decl := &CapabilityDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if p.curTokenIs(lexer.EFFECT) {
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Effects = p.parseEffectList()
		}
		if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "allow_flow" {
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.AllowFlow = p.parseCapabilityRefList()
		}
		p.nextToken()
	}

	return decl
}

// parseCapabilityRefList parses a `capability:` reference clause value —
// either a single `.name` or a `[.a, .b]` list — into a slice of grant
// names (Session 35). Called with the current token on the COLON. Leaves
// the current token on the last consumed token (the name for the single
// form, RBRACKET for the list form) so the caller's shared trailing
// nextToken advances past it.
func (p *Parser) parseCapabilityRefList() []string {
	var caps []string

	if p.peekTokenIs(lexer.LBRACKET) {
		p.nextToken() // cur = LBRACKET
		p.nextToken() // cur = first token inside (DOT or RBRACKET)
		for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
			if p.curTokenIs(lexer.DOT) {
				p.nextToken() // cur = name
				caps = append(caps, p.curToken.Literal)
			}
			p.nextToken()
			if p.curTokenIs(lexer.COMMA) {
				p.nextToken()
			}
		}
	} else if p.peekTokenIs(lexer.DOT) {
		p.nextToken() // cur = DOT
		p.nextToken() // cur = name
		caps = append(caps, p.curToken.Literal)
	}

	return caps
}

func (p *Parser) parseActorDecl() *ActorDecl {
	decl := &ActorDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		switch {
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "state":
			sf := p.parseStateField()
			decl.States = append(decl.States, sf)
		case p.curTokenIs(lexer.RECEIVE):
			rb := p.parseReceiveBlock()
			decl.Receives = append(decl.Receives, rb)
		}
		p.nextToken()
	}

	return decl
}

func (p *Parser) parseStateField() StateField {
	sf := StateField{}
	p.nextToken() // move to field name
	sf.Name = p.curToken.Literal

	if p.peekTokenIs(lexer.COLON) {
		p.nextToken() // consume ':'
		p.nextToken()
		sf.TypeExpr = p.parseTypeExpr()
	}

	if p.peekTokenIs(lexer.ASSIGN) {
		p.nextToken() // consume '='
		p.nextToken()
		sf.Default = p.parseExpression(LOWEST)
	}

	return sf
}

func (p *Parser) parseReceiveBlock() ReceiveBlock {
	rb := ReceiveBlock{}
	p.nextToken() // move to message type name
	rb.MessageType = p.curToken.Literal

	// Parse optional param list (Add(n: Int))
	if p.peekTokenIs(lexer.LPAREN) {
		p.nextToken() // consume '('
		rb.Params = p.parseFnParams()
	}

	// Optional return type
	if p.peekTokenIs(lexer.ARROW) {
		p.nextToken() // consume '->'
		p.nextToken()
		rb.ReturnType = p.parseTypeExpr()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return rb
	}
	rb.Body = p.parseBlockExpressionBody()

	return rb
}

func (p *Parser) parsePipelineDecl() *PipelineDecl {
	decl := &PipelineDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		stage := PipelineStage{}

		// Determine the stage kind
		switch {
		case p.curTokenIs(lexer.SOURCE):
			stage.Kind = "source"
		case p.curTokenIs(lexer.TRANSFORM):
			stage.Kind = "transform"
		case p.curTokenIs(lexer.SINK):
			stage.Kind = "sink"
		case p.curTokenIs(lexer.PARTITION):
			stage.Kind = "partition"
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "on_error":
			stage.Kind = "on_error"
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "back_pressure":
			stage.Kind = "back_pressure"
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "checkpoint":
			stage.Kind = "checkpoint"
		case p.curTokenIs(lexer.EFFECT):
			// Pipeline-level declared effect set (not a stage). `effect` is
			// a keyword, so it never collides with a stage IDENT.
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Effects = p.parseEffectList()
			p.nextToken() // past RBRACKET
			continue
		case p.curTokenIs(lexer.PIPE_FORWARD):
			// |> prefix before a stage keyword — skip and continue
			p.nextToken()
			continue
		default:
			p.nextToken()
			continue
		}

		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken()
		stage.Expr = p.parseExpression(LOWEST)
		decl.Stages = append(decl.Stages, stage)

		p.nextToken()
	}

	return decl
}

func (p *Parser) parseToolDecl() *ToolDecl {
	decl := &ToolDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		switch {
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "description":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.Description = sl.Value
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "capability":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Capabilities = p.parseCapabilityRefList()
			if len(decl.Capabilities) > 0 {
				// Keep the single-string field populated so the runtime
				// gate + schema-gen reads keep working until Item 2c.
				decl.Capability = decl.Capabilities[0]
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "input":
			if !p.expectPeek(lexer.LBRACE) {
				return nil
			}
			decl.Inputs = p.parseFieldList()

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "output":
			// Two forms — `output: Type` (back-compat) and `output { fields }`
			// (structured, mirrors `input { ... }`).
			if p.peekTokenIs(lexer.LBRACE) {
				p.nextToken() // consume '{'
				decl.Outputs = p.parseFieldList()
			} else {
				if !p.expectPeek(lexer.COLON) {
					return nil
				}
				p.nextToken()
				decl.OutputType = p.parseTypeExpr()
			}

		case p.curTokenIs(lexer.EFFECT):
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Effects = p.parseEffectList()
			decl.EffectsDeclared = true

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "ungoverned":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			decl.Ungoverned = true
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.UngovernedReason = sl.Value
			}

		case p.curTokenIs(lexer.FN):
			fn := p.parseFnDecl()
			decl.RunFn = fn
		}

		p.nextToken()
	}

	return decl
}

func (p *Parser) parseAgentDecl() *AgentDecl {
	decl := &AgentDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	// Defaults
	decl.MaxTurns = 10
	decl.Temperature = 0.0

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		switch {
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "model":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.Model = sl.Value
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "system":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.System = sl.Value
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "tools":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				if p.curTokenIs(lexer.IDENT) || p.curTokenIs(lexer.TOOL) {
					decl.Tools = append(decl.Tools, p.curToken.Literal)
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}

		case p.curTokenIs(lexer.EFFECT):
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Effects = p.parseEffectList()

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "capability":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Capabilities = p.parseCapabilityRefList()

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "output":
			// Agents only have the structured block form (no type-expr
			// back-compat to worry about — agents never had typed outputs).
			if !p.expectPeek(lexer.LBRACE) {
				return nil
			}
			decl.Outputs = p.parseFieldList()

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "config":
			if !p.expectPeek(lexer.LBRACE) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
				key := p.curToken.Literal

				// Sub-block: `circuit { threshold: ..., cooldown: ..., fallback: ... }`.
				// Distinguished by an LBRACE peek where other keys peek COLON.
				if key == "circuit" && p.peekTokenIs(lexer.LBRACE) {
					p.nextToken() // move to LBRACE
					cc := p.parseCircuitBlock()
					if cc == nil {
						return nil
					}
					decl.Circuit = cc
					p.nextToken()
					if p.curTokenIs(lexer.COMMA) {
						p.nextToken()
					}
					continue
				}

				if key == "budget" && p.peekTokenIs(lexer.LBRACE) {
					p.nextToken()
					bc := p.parseBudgetBlock()
					if bc == nil {
						return nil
					}
					decl.Budget = bc
					p.nextToken()
					if p.curTokenIs(lexer.COMMA) {
						p.nextToken()
					}
					continue
				}

				// Sub-block: `approval { on_tools: [...], channel: .cli, ... }` (Session 31).
				if key == "approval" && p.peekTokenIs(lexer.LBRACE) {
					p.nextToken() // move to LBRACE
					ac := p.parseApprovalBlock()
					if ac == nil {
						return nil
					}
					decl.Approval = ac
					p.nextToken()
					if p.curTokenIs(lexer.COMMA) {
						p.nextToken()
					}
					continue
				}

				if !p.expectPeek(lexer.COLON) {
					return nil
				}
				p.nextToken()
				valExpr := p.parseExpression(LOWEST)
				switch key {
				case "max_turns":
					if il, ok := valExpr.(*IntegerLiteral); ok {
						decl.MaxTurns = int(il.Value)
					}
				case "max_tokens":
					if il, ok := valExpr.(*IntegerLiteral); ok {
						decl.MaxTokens = int(il.Value)
					}
				case "budget_tokens":
					if il, ok := valExpr.(*IntegerLiteral); ok {
						decl.MaxTokens = int(il.Value)
						decl.DeprecatedBudgetTokens = true
					}
				case "retry_invalid_output":
					if il, ok := valExpr.(*IntegerLiteral); ok {
						decl.RetryInvalidOutput = int(il.Value)
					}
				case "temperature":
					if fl, ok := valExpr.(*FloatLiteral); ok {
						decl.Temperature = fl.Value
					} else if il, ok := valExpr.(*IntegerLiteral); ok {
						decl.Temperature = float64(il.Value)
					}
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}
		}

		p.nextToken()
	}

	return decl
}

// parseCircuitBlock parses the `circuit { ... }` sub-block of an agent
// `config` block. Strict: unknown keys, non-duration cooldown, zero or
// negative threshold, and non-ident/non-.cached fallback values are all
// parse errors — circuit semantics are too consequential for silent
// drops.
//
// Precondition: curToken is LBRACE. Postcondition: curToken is RBRACE.
func (p *Parser) parseCircuitBlock() *CircuitConfig {
	cc := &CircuitConfig{}
	seenThreshold := false
	seenCooldown := false

	p.nextToken() // step past LBRACE
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if !p.curTokenIs(lexer.IDENT) {
			p.errors = append(p.errors,
				fmt.Sprintf("circuit block: expected key identifier, got %s (line %d, col %d)",
					p.curToken.Type, p.curToken.Line, p.curToken.Col))
			return nil
		}
		key := p.curToken.Literal
		keyLine, keyCol := p.curToken.Line, p.curToken.Col

		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken() // move to value

		switch key {
		case "threshold":
			il, ok := p.parseExpression(LOWEST).(*IntegerLiteral)
			if !ok || il.Token.Type != lexer.INT_LIT {
				p.errors = append(p.errors,
					fmt.Sprintf("circuit threshold must be a positive integer (line %d, col %d)", keyLine, keyCol))
				return nil
			}
			if il.Value < 1 {
				p.errors = append(p.errors,
					fmt.Sprintf("circuit threshold must be ≥ 1, got %d (line %d, col %d)", il.Value, keyLine, keyCol))
				return nil
			}
			cc.Threshold = int(il.Value)
			seenThreshold = true

		case "cooldown":
			il, ok := p.parseExpression(LOWEST).(*IntegerLiteral)
			if !ok || il.Token.Type != lexer.DURATION_LIT {
				p.errors = append(p.errors,
					fmt.Sprintf("circuit cooldown must be a duration literal like 30s (line %d, col %d)", keyLine, keyCol))
				return nil
			}
			cc.CooldownMs = il.Value
			seenCooldown = true

		case "fallback":
			expr := p.parseExpression(LOWEST)
			switch v := expr.(type) {
			case *Identifier:
				cc.FallbackAgent = v.Value
			case *LeadingDotExpression:
				if v.Name != "cached" {
					p.errors = append(p.errors,
						fmt.Sprintf("circuit fallback only supports `.cached(\"...\")`, got `.%s` (line %d, col %d)",
							v.Name, keyLine, keyCol))
					return nil
				}
				if len(v.Args) != 1 {
					p.errors = append(p.errors,
						fmt.Sprintf("circuit fallback .cached() requires exactly 1 string argument (line %d, col %d)", keyLine, keyCol))
					return nil
				}
				sl, ok := v.Args[0].Value.(*StringLiteral)
				if !ok {
					p.errors = append(p.errors,
						fmt.Sprintf("circuit fallback .cached() argument must be a string literal (line %d, col %d)", keyLine, keyCol))
					return nil
				}
				cc.FallbackCached = sl.Value
			default:
				p.errors = append(p.errors,
					fmt.Sprintf("circuit fallback must be a sibling agent name or `.cached(\"...\")` (line %d, col %d)", keyLine, keyCol))
				return nil
			}

		default:
			p.errors = append(p.errors,
				fmt.Sprintf("unknown circuit key %q (line %d, col %d)", key, keyLine, keyCol))
			return nil
		}

		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}

	if !seenThreshold {
		p.errors = append(p.errors, "circuit block: missing required key `threshold`")
		return nil
	}
	if !seenCooldown {
		p.errors = append(p.errors, "circuit block: missing required key `cooldown`")
		return nil
	}
	return cc
}

// parseApprovalBlock parses the `approval { ... }` sub-block of an agent
// `config` block (Session 31). Strict like parseCircuitBlock:
//
//   - on_tools: REQUIRED, non-empty list of tool identifiers
//   - channel: REQUIRED, .cli | .program | .webhook("url")
//   - when: optional fn(args) => Bool
//   - timeout: optional DURATION_LIT, defaults to 5m
//   - on_timeout: optional .deny (default) | .approve
//
// Unknown keys → parse error. Missing required keys → parse error.
//
// Precondition: curToken is LBRACE. Postcondition: curToken is RBRACE.
func (p *Parser) parseBudgetBlock() *BudgetConfig {
	bc := &BudgetConfig{Scope: "chat", RepeatLimit: 3}
	fail := func(msg string, line, col int) *BudgetConfig {
		p.errors = append(p.errors, fmt.Sprintf("%s (line %d, col %d)", msg, line, col))
		return nil
	}
	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if !p.curTokenIs(lexer.IDENT) {
			return fail(fmt.Sprintf("budget block: expected key identifier, got %s", p.curToken.Type), p.curToken.Line, p.curToken.Col)
		}
		key := p.curToken.Literal
		line, col := p.curToken.Line, p.curToken.Col
		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken()
		expr := p.parseExpression(LOWEST)
		switch key {
		case "tokens", "tool_calls", "repeat_limit":
			il, ok := expr.(*IntegerLiteral)
			if !ok || il.Token.Type != lexer.INT_LIT || il.Value < 1 {
				return fail("budget "+key+" must be a positive integer", line, col)
			}
			switch key {
			case "tokens":
				bc.Tokens = il.Value
			case "tool_calls":
				bc.ToolCalls = il.Value
			default:
				bc.RepeatLimit = int(il.Value)
			}
		case "usd":
			var v float64
			switch n := expr.(type) {
			case *FloatLiteral:
				v = n.Value
			case *IntegerLiteral:
				if n.Token.Type == lexer.INT_LIT {
					v = float64(n.Value)
				}
			}
			if v <= 0 {
				return fail("budget usd must be a positive number", line, col)
			}
			bc.USD = v
		case "wall":
			il, ok := expr.(*IntegerLiteral)
			if !ok || il.Token.Type != lexer.DURATION_LIT || il.Value < 1 {
				return fail("budget wall must be a duration literal like 10m", line, col)
			}
			bc.WallMs = il.Value
		case "scope":
			ld, ok := expr.(*LeadingDotExpression)
			if !ok || (ld.Name != "chat" && ld.Name != "instance") || len(ld.Args) > 0 {
				return fail("budget scope must be .chat or .instance", line, col)
			}
			bc.Scope = ld.Name
		case "on_exceeded":
			ld, ok := expr.(*LeadingDotExpression)
			if !ok {
				return fail("budget on_exceeded must be .stop or .fallback(Agent)", line, col)
			}
			switch {
			case ld.Name == "stop" && len(ld.Args) == 0:
			case ld.Name == "fallback" && len(ld.Args) == 1:
				id, isIdent := ld.Args[0].Value.(*Identifier)
				if !isIdent {
					return fail("budget on_exceeded must be .stop or .fallback(Agent)", line, col)
				}
				bc.FallbackAgent = id.Value
			default:
				return fail("budget on_exceeded must be .stop or .fallback(Agent)", line, col)
			}
		default:
			return fail(fmt.Sprintf("unknown budget key %q", key), line, col)
		}
		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}
	return bc
}

func (p *Parser) parseApprovalBlock() *ApprovalConfig {
	ac := &ApprovalConfig{
		TimeoutMs:       5 * 60 * 1000, // 5m default
		OnTimeoutPolicy: "deny",
	}
	seenOnTools := false
	seenChannel := false

	p.nextToken() // step past LBRACE
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if !p.curTokenIs(lexer.IDENT) {
			p.errors = append(p.errors,
				fmt.Sprintf("approval block: expected key identifier, got %s (line %d, col %d)",
					p.curToken.Type, p.curToken.Line, p.curToken.Col))
			return nil
		}
		key := p.curToken.Literal
		keyLine, keyCol := p.curToken.Line, p.curToken.Col

		if !p.expectPeek(lexer.COLON) {
			return nil
		}

		switch key {
		case "on_tools":
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				if p.curTokenIs(lexer.IDENT) || p.curTokenIs(lexer.TOOL) {
					ac.OnTools = append(ac.OnTools, p.curToken.Literal)
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}
			if len(ac.OnTools) == 0 {
				p.errors = append(p.errors,
					fmt.Sprintf("approval on_tools must list at least one tool (line %d, col %d) — did you mean to omit the approval block?",
						keyLine, keyCol))
				return nil
			}
			seenOnTools = true

		case "when":
			p.nextToken()
			ac.WhenFn = p.parseExpression(LOWEST)

		case "timeout":
			p.nextToken()
			il, ok := p.parseExpression(LOWEST).(*IntegerLiteral)
			if !ok || il.Token.Type != lexer.DURATION_LIT {
				p.errors = append(p.errors,
					fmt.Sprintf("approval timeout must be a duration literal like 24h (line %d, col %d)",
						keyLine, keyCol))
				return nil
			}
			ac.TimeoutMs = il.Value

		case "on_timeout":
			p.nextToken()
			ldot, ok := p.parseExpression(LOWEST).(*LeadingDotExpression)
			if !ok {
				p.errors = append(p.errors,
					fmt.Sprintf("approval on_timeout must be `.deny` or `.approve` (line %d, col %d)",
						keyLine, keyCol))
				return nil
			}
			switch ldot.Name {
			case "deny", "approve":
				ac.OnTimeoutPolicy = ldot.Name
			default:
				p.errors = append(p.errors,
					fmt.Sprintf("unknown approval on_timeout policy `.%s` (line %d, col %d) — use .deny or .approve",
						ldot.Name, keyLine, keyCol))
				return nil
			}

		case "channel":
			p.nextToken()
			ldot, ok := p.parseExpression(LOWEST).(*LeadingDotExpression)
			if !ok {
				p.errors = append(p.errors,
					fmt.Sprintf("approval channel must be `.cli`, `.program`, or `.webhook(\"url\")` (line %d, col %d)",
						keyLine, keyCol))
				return nil
			}
			switch ldot.Name {
			case "cli", "program":
				ac.Channel = ldot.Name
			case "webhook":
				if len(ldot.Args) != 1 {
					p.errors = append(p.errors,
						fmt.Sprintf("approval channel .webhook requires exactly 1 URL string argument (line %d, col %d)",
							keyLine, keyCol))
					return nil
				}
				sl, ok := ldot.Args[0].Value.(*StringLiteral)
				if !ok {
					p.errors = append(p.errors,
						fmt.Sprintf("approval channel .webhook URL must be a string literal (line %d, col %d)",
							keyLine, keyCol))
					return nil
				}
				ac.Channel = "webhook"
				ac.WebhookURL = sl.Value
			default:
				p.errors = append(p.errors,
					fmt.Sprintf("unknown approval channel `.%s` (line %d, col %d) — use .cli, .program, or .webhook(\"url\")",
						ldot.Name, keyLine, keyCol))
				return nil
			}
			seenChannel = true

		default:
			p.errors = append(p.errors,
				fmt.Sprintf("unknown approval key %q (line %d, col %d)", key, keyLine, keyCol))
			return nil
		}

		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}

	if !seenOnTools {
		p.errors = append(p.errors, "approval block: missing required key `on_tools`")
		return nil
	}
	if !seenChannel {
		p.errors = append(p.errors, "approval block: missing required key `channel`")
		return nil
	}
	return ac
}

func (p *Parser) parseMCPDecl() *MCPDecl {
	decl := &MCPDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		switch {
		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "name":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.ServerName = sl.Value
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "version":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.Version = sl.Value
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "tools":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				if p.curTokenIs(lexer.IDENT) || p.curTokenIs(lexer.TOOL) {
					decl.Tools = append(decl.Tools, p.curToken.Literal)
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "resources":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				// Each resource: Resource.static("name", uri: "uri", content: "...")
				if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "Resource" {
					res := MCPResource{}
					// Skip Resource.static(
					p.nextToken() // .
					p.nextToken() // static
					p.nextToken() // (
					p.nextToken() // name string
					if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
						res.Name = sl.Value
					}
					// Parse named args: uri: "...", content: "..."
					for !p.curTokenIs(lexer.RPAREN) && !p.curTokenIs(lexer.EOF) {
						if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "uri" {
							p.nextToken() // :
							p.nextToken()
							if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
								res.URI = sl.Value
							}
						}
						if p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "content" {
							p.nextToken() // :
							p.nextToken()
							if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
								res.Content = sl.Value
							}
						}
						p.nextToken()
					}
					decl.Resources = append(decl.Resources, res)
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "auth":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.DOT) {
				return nil
			}
			p.nextToken() // move to auth mode name (api_key, jwt, ...)
			decl.Auth = p.curToken.Literal
			// Optional parameterised form: `.jwt(secret: "...")`. We accept
			// both positional and named args. The bare-label form
			// `.api_key` continues to work — AuthArgs stays nil.
			if p.peekTokenIs(lexer.LPAREN) {
				p.nextToken() // consume '('
				if !p.peekTokenIs(lexer.RPAREN) {
					for {
						p.nextToken() // move to arg start
						arg := CallArg{}
						if p.curTokenIs(lexer.IDENT) && p.peekTokenIs(lexer.COLON) {
							arg.Name = p.curToken.Literal
							p.nextToken() // consume ':'
							p.nextToken() // move to value
						}
						arg.Value = p.parseExpression(LOWEST)
						decl.AuthArgs = append(decl.AuthArgs, arg)
						if p.peekTokenIs(lexer.COMMA) {
							p.nextToken()
							continue
						}
						break
					}
				}
				if !p.expectPeek(lexer.RPAREN) {
					return nil
				}
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "transport":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.DOT) {
				return nil
			}
			p.nextToken() // move to transport name
			decl.Transport = p.curToken.Literal

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "notifications":
			// notifications: [Foo(a: String), Bar(b: Int, c: String)]
			// Each entry is a typed payload contract for an outbound MCP
			// notification (Session 30).
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				if !p.curTokenIs(lexer.IDENT) {
					p.errors = append(p.errors,
						fmt.Sprintf("notifications: expected notification name, got %s (line %d, col %d)",
							p.curToken.Type, p.curToken.Line, p.curToken.Col))
					return nil
				}
				notif := MCPNotificationDecl{Name: p.curToken.Literal}
				if !p.expectPeek(lexer.LPAREN) {
					return nil
				}
				// Parse params: name: Type, name: Type, ...
				if !p.peekTokenIs(lexer.RPAREN) {
					for {
						if !p.expectPeek(lexer.IDENT) {
							return nil
						}
						fieldName := p.curToken.Literal
						if !p.expectPeek(lexer.COLON) {
							return nil
						}
						if !p.expectPeek(lexer.IDENT) {
							return nil
						}
						notif.Params = append(notif.Params, Field{
							Name:     fieldName,
							TypeExpr: p.curToken.Literal,
						})
						if !p.peekTokenIs(lexer.COMMA) {
							break
						}
						p.nextToken() // consume ','
					}
				}
				if !p.expectPeek(lexer.RPAREN) {
					return nil
				}
				decl.Notifications = append(decl.Notifications, notif)
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}
		}

		p.nextToken()
	}

	return decl
}

// parseTriggerDecl parses `trigger Name { payload: { ... }, on_event: ..., debounce: 2s }`.
// `trigger` is a contextual identifier — recognized at top level by
// parseStatement when followed by an IDENT. Strict: missing payload /
// on_event are parse errors, unknown keys rejected, debounce MUST be a
// duration literal if present.
func (p *Parser) parseTriggerDecl() *TriggerDecl {
	td := &TriggerDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	td.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	seenPayload := false
	seenOnEvent := false

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if !p.curTokenIs(lexer.IDENT) {
			p.errors = append(p.errors,
				fmt.Sprintf("trigger block: expected key identifier, got %s (line %d, col %d)",
					p.curToken.Type, p.curToken.Line, p.curToken.Col))
			return nil
		}
		key := p.curToken.Literal
		keyLine, keyCol := p.curToken.Line, p.curToken.Col

		if !p.expectPeek(lexer.COLON) {
			return nil
		}

		switch key {
		case "payload":
			// payload: { field: Type, field: Type }
			if !p.expectPeek(lexer.LBRACE) {
				return nil
			}
			td.PayloadFields = p.parseFieldList()
			seenPayload = true

		case "on_event":
			p.nextToken()
			td.OnEvent = p.parseExpression(LOWEST)
			seenOnEvent = true

		case "debounce":
			p.nextToken()
			il, ok := p.parseExpression(LOWEST).(*IntegerLiteral)
			if !ok || il.Token.Type != lexer.DURATION_LIT {
				p.errors = append(p.errors,
					fmt.Sprintf("trigger debounce must be a duration literal like 2s (line %d, col %d)",
						keyLine, keyCol))
				return nil
			}
			td.DebounceMs = il.Value

		default:
			p.errors = append(p.errors,
				fmt.Sprintf("unknown trigger key %q (line %d, col %d)", key, keyLine, keyCol))
			return nil
		}

		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}

	if !seenPayload {
		p.errors = append(p.errors, "trigger block: missing required key `payload`")
		return nil
	}
	if !seenOnEvent {
		p.errors = append(p.errors, "trigger block: missing required key `on_event`")
		return nil
	}
	return td
}

// parseEmitStatement parses `emit Name({ ... })`. Object-literal payload
// only — named-arg form is rejected to keep grammar unambiguous with
// function calls.
func (p *Parser) parseEmitStatement() *EmitStatement {
	es := &EmitStatement{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	es.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	if !p.expectPeek(lexer.LBRACE) {
		p.errors = append(p.errors,
			fmt.Sprintf("emit %s: payload must be an object literal `{ ... }` (line %d, col %d)",
				es.Name, p.curToken.Line, p.curToken.Col))
		return nil
	}
	es.Payload = p.parseExpression(LOWEST)
	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	return es
}

const meshMaxStages = 16

// parseMeshDecl parses `mesh Name { pipeline: [A, B, ...], on_error: ... }`
// (Session 32). Strict like the other v1 Session blocks:
//
//   - `pipeline:` REQUIRED, non-empty list of agent identifiers.
//   - Empty pipeline → parse error.
//   - >16 stages → parse error (soft cap to catch typo'd commas).
//   - `on_error:` OPTIONAL: `.fail_fast` (default) | `.retry(max: N)`.
//   - Unknown keys → parse error.
//
// Note: `pipeline` is a reserved keyword (PipelineDecl is the existing
// stream-DSL form). When used as a field name inside a mesh block, the
// token type is PIPELINE, not IDENT — we accept both.
func (p *Parser) parseMeshDecl() *MeshDecl {
	decl := &MeshDecl{Token: p.curToken, OnErrorPolicy: "fail_fast"}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	seenPipeline := false
	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		// Accept IDENT or the reserved PIPELINE token as the key.
		isKey := p.curTokenIs(lexer.IDENT) || p.curTokenIs(lexer.PIPELINE)
		if !isKey {
			p.errors = append(p.errors,
				fmt.Sprintf("mesh block: expected key identifier, got %s (line %d, col %d)",
					p.curToken.Type, p.curToken.Line, p.curToken.Col))
			return nil
		}
		key := p.curToken.Literal
		keyLine, keyCol := p.curToken.Line, p.curToken.Col
		if key == "budget" && p.peekTokenIs(lexer.LBRACE) {
			p.nextToken()
			bc := p.parseBudgetBlock()
			if bc == nil {
				return nil
			}
			if bc.FallbackAgent != "" {
				p.errors = append(p.errors, fmt.Sprintf("mesh budget on_exceeded must be .stop (line %d, col %d)", keyLine, keyCol))
				return nil
			}
			decl.Budget = bc
			p.nextToken()
			if p.curTokenIs(lexer.COMMA) {
				p.nextToken()
			}
			continue
		}

		if !p.expectPeek(lexer.COLON) {
			return nil
		}

		switch key {
		case "pipeline":
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				if p.curTokenIs(lexer.IDENT) {
					decl.Pipeline = append(decl.Pipeline, p.curToken.Literal)
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}
			if len(decl.Pipeline) == 0 {
				p.errors = append(p.errors,
					fmt.Sprintf("mesh pipeline must list at least one agent (line %d, col %d)",
						keyLine, keyCol))
				return nil
			}
			if len(decl.Pipeline) > meshMaxStages {
				p.errors = append(p.errors,
					fmt.Sprintf("mesh pipeline exceeds %d-stage soft cap (got %d) — did you typo a comma? (line %d, col %d)",
						meshMaxStages, len(decl.Pipeline), keyLine, keyCol))
				return nil
			}
			seenPipeline = true

		case "on_error":
			p.nextToken()
			ldot, ok := p.parseExpression(LOWEST).(*LeadingDotExpression)
			if !ok {
				p.errors = append(p.errors,
					fmt.Sprintf("mesh on_error must be `.fail_fast` or `.retry(max: N)` (line %d, col %d)",
						keyLine, keyCol))
				return nil
			}
			switch ldot.Name {
			case "fail_fast":
				decl.OnErrorPolicy = "fail_fast"
			case "retry":
				decl.OnErrorPolicy = "retry"
				// Expect `max: N`.
				if len(ldot.Args) != 1 || ldot.Args[0].Name != "max" {
					p.errors = append(p.errors,
						fmt.Sprintf("mesh on_error .retry requires a `max:` named argument (line %d, col %d)",
							keyLine, keyCol))
					return nil
				}
				il, ok := ldot.Args[0].Value.(*IntegerLiteral)
				if !ok || il.Value < 1 {
					p.errors = append(p.errors,
						fmt.Sprintf("mesh on_error .retry(max: N) requires N ≥ 1 (line %d, col %d)",
							keyLine, keyCol))
					return nil
				}
				decl.OnErrorMaxRetries = int(il.Value)
			default:
				p.errors = append(p.errors,
					fmt.Sprintf("unknown mesh on_error policy `.%s` (line %d, col %d) — use .fail_fast or .retry(max: N)",
						ldot.Name, keyLine, keyCol))
				return nil
			}

		default:
			p.errors = append(p.errors,
				fmt.Sprintf("unknown mesh key %q (line %d, col %d)", key, keyLine, keyCol))
			return nil
		}

		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}

	if !seenPipeline {
		p.errors = append(p.errors, "mesh block: missing required key `pipeline`")
		return nil
	}
	return decl
}

func (p *Parser) parseServiceDecl() *ServiceDecl {
	decl := &ServiceDecl{Token: p.curToken, Port: 8080}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		switch {
		case p.curTokenIs(lexer.IDENT) && isHTTPMethod(p.curToken.Literal):
			route := ServiceRoute{Method: p.curToken.Literal}
			if !p.expectPeek(lexer.STRING_LIT) {
				return nil
			}
			route.Pattern = p.curToken.Literal
			if !p.expectPeek(lexer.ARROW) {
				return nil
			}
			if p.peekTokenIs(lexer.FN) {
				p.nextToken() // move to 'fn'
				fnDecl := &FnDecl{Token: p.curToken}
				fnDecl.Name = fmt.Sprintf("__inline_%s_%s__", route.Method, route.Pattern)
				if !p.expectPeek(lexer.LPAREN) {
					return nil
				}
				fnDecl.Params = p.parseFnParams()
				if p.peekTokenIs(lexer.ARROW) {
					p.nextToken()
					p.nextToken()
					fnDecl.ReturnType = p.parseTypeExpr()
				}
				if !p.expectPeek(lexer.LBRACE) {
					return nil
				}
				fnDecl.Body = p.parseBlockExpressionBody()
				route.InlineHandler = fnDecl
			} else {
				if !p.expectPeek(lexer.IDENT) {
					return nil
				}
				route.Handler = p.curToken.Literal
			}
			decl.Routes = append(decl.Routes, route)

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "prefix":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if sl, ok := p.parseExpression(LOWEST).(*StringLiteral); ok {
				decl.Prefix = sl.Value
			}

		case p.curTokenIs(lexer.EFFECT):
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			decl.Effects = p.parseEffectList()

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "metrics":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			p.nextToken()
			if bl, ok := p.parseExpression(LOWEST).(*BooleanLiteral); ok {
				decl.MetricsDisabled = !bl.Value
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "middleware":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.LBRACKET) {
				return nil
			}
			p.nextToken()
			for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
				if p.curTokenIs(lexer.IDENT) {
					ref := MiddlewareRef{Name: p.curToken.Literal}
					// Optional `.method(arg1, arg2, ...)` suffix.
					if p.peekTokenIs(lexer.DOT) {
						p.nextToken() // consume '.'
						if !p.expectPeek(lexer.IDENT) {
							return nil
						}
						ref.Method = p.curToken.Literal
						if p.peekTokenIs(lexer.LPAREN) {
							p.nextToken() // consume '('
							// Empty-arg form: `Name.method()`.
							if p.peekTokenIs(lexer.RPAREN) {
								p.nextToken() // consume ')'
							} else {
								for {
									p.nextToken() // move to start of arg expr
									arg := p.parseExpression(LOWEST)
									ref.Args = append(ref.Args, arg)
									if p.peekTokenIs(lexer.COMMA) {
										p.nextToken() // consume comma; loop reads next arg
										continue
									}
									break
								}
								if !p.expectPeek(lexer.RPAREN) {
									return nil
								}
							}
						}
					}
					decl.Middlewares = append(decl.Middlewares, ref)
				}
				p.nextToken()
				if p.curTokenIs(lexer.COMMA) {
					p.nextToken()
				}
			}

		case p.curTokenIs(lexer.IDENT) && p.curToken.Literal == "transport":
			if !p.expectPeek(lexer.COLON) {
				return nil
			}
			if !p.expectPeek(lexer.DOT) {
				return nil
			}
			p.nextToken() // move to "http" / "https"
			transportName := p.curToken.Literal
			decl.TLS = transportName == "https"
			// Expect .http(port: N[, host: "..."]) or
			// .https(port: N, cert: "...", key: "..."[, host: "..."])
			if p.peekTokenIs(lexer.LPAREN) {
				p.nextToken() // consume '('
				for !p.peekTokenIs(lexer.RPAREN) && !p.peekTokenIs(lexer.EOF) {
					p.nextToken() // move to arg name
					if !p.curTokenIs(lexer.IDENT) {
						break
					}
					argName := p.curToken.Literal
					if !p.expectPeek(lexer.COLON) {
						return nil
					}
					p.nextToken() // move to value
					val := p.parseExpression(LOWEST)
					switch argName {
					case "port":
						if il, ok := val.(*IntegerLiteral); ok {
							decl.Port = int(il.Value)
						}
					case "host":
						if sl, ok := val.(*StringLiteral); ok {
							decl.Host = sl.Value
						}
					case "cert":
						if sl, ok := val.(*StringLiteral); ok && decl.TLS {
							decl.TLSCert = sl.Value
						}
					case "key":
						if sl, ok := val.(*StringLiteral); ok && decl.TLS {
							decl.TLSKey = sl.Value
						}
					case "client_ca":
						if sl, ok := val.(*StringLiteral); ok && decl.TLS {
							decl.TLSClientCA = sl.Value
						}
					default:
						if decl.TLS {
							p.errors = append(p.errors, fmt.Sprintf(
								"service transport: unknown https option '%s'", argName))
							return nil
						}
					}
					if p.peekTokenIs(lexer.COMMA) {
						p.nextToken()
					}
				}
				if !p.expectPeek(lexer.RPAREN) {
					return nil
				}
			}
			if decl.TLS && (decl.TLSCert == "" || decl.TLSKey == "") {
				p.errors = append(p.errors,
					"service transport: https requires cert: and key:")
				return nil
			}
		}

		p.nextToken()
	}

	return decl
}

func isHTTPMethod(s string) bool {
	switch s {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	}
	return false
}

func (p *Parser) parseProtocolDecl() *ProtocolDecl {
	decl := &ProtocolDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if p.curTokenIs(lexer.FN) {
			method := p.parseProtocolMethod()
			decl.Methods = append(decl.Methods, method)
		}
		p.nextToken()
	}

	return decl
}

func (p *Parser) parseProtocolMethod() ProtocolMethod {
	pm := ProtocolMethod{}
	p.nextToken() // move to name
	pm.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LPAREN) {
		return pm
	}
	pm.Params = p.parseFnParams()

	if p.peekTokenIs(lexer.ARROW) {
		p.nextToken()
		p.nextToken()
		pm.ReturnType = p.parseTypeExpr()
	}

	if p.peekTokenIs(lexer.EFFECT) {
		p.nextToken()
		pm.Effects = p.parseEffectList()
	}

	return pm
}

func (p *Parser) parseImplDecl() *ImplDecl {
	decl := &ImplDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	firstIdent := p.curToken.Literal

	// Two accepted shapes:
	//   impl Type { ... }                  -> Protocol="", Target=Type
	//   impl Protocol for Type { ... }     -> Protocol=Protocol, Target=Type
	if p.peekTokenIs(lexer.FOR) {
		decl.Protocol = firstIdent
		p.nextToken() // consume FOR
		if !p.expectPeek(lexer.IDENT) {
			return nil
		}
		decl.Target = p.curToken.Literal
	} else {
		decl.Target = firstIdent
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if p.curTokenIs(lexer.FN) {
			fn := p.parseFnDecl()
			decl.Methods = append(decl.Methods, fn)
		}
		p.nextToken()
	}

	return decl
}

func (p *Parser) parseEffectDecl() *EffectDecl {
	decl := &EffectDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if p.curTokenIs(lexer.IDENT) {
			op := EffectOperation{Name: p.curToken.Literal}
			if p.peekTokenIs(lexer.LPAREN) {
				p.nextToken() // consume (
				op.Params = p.parseFnParams()
			}
			if p.peekTokenIs(lexer.ARROW) {
				p.nextToken() // consume ->
				p.nextToken()
				op.ReturnType = p.parseTypeExpr()
			}
			decl.Operations = append(decl.Operations, op)
		}
		p.nextToken()
	}

	return decl
}

func (p *Parser) parseTypeAliasDecl() *TypeAliasDecl {
	decl := &TypeAliasDecl{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal

	if !p.expectPeek(lexer.ASSIGN) {
		return nil
	}
	p.nextToken()
	decl.TypeExpr = p.parseTypeExpr()

	return decl
}

// parseImportStatement parses:
//
//	import "./path"
//	import "./path" as Name
//	import { a, b } from "./path"
func (p *Parser) parseImportStatement() *ImportStatement {
	stmt := &ImportStatement{Token: p.curToken}

	// Check for selective import: import { a, b } from "./path"
	if p.peekTokenIs(lexer.LBRACE) {
		p.nextToken() // consume '{'
		p.nextToken() // move to first name
		for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
			stmt.Names = append(stmt.Names, p.curToken.Literal)
			if p.peekTokenIs(lexer.COMMA) {
				p.nextToken() // consume ','
			}
			p.nextToken()
		}
		// Expect 'from' (contextual identifier)
		if !p.expectPeek(lexer.IDENT) || p.curToken.Literal != "from" {
			p.errors = append(p.errors, fmt.Sprintf("expected 'from' after import { ... }, got %s", p.curToken.Literal))
			return nil
		}
		if !p.expectPeek(lexer.STRING_LIT) {
			return nil
		}
		stmt.Path = p.curToken.Literal
		return stmt
	}

	// Simple or aliased import: import "./path" [as Name]
	if !p.expectPeek(lexer.STRING_LIT) {
		return nil
	}
	stmt.Path = p.curToken.Literal

	// Optional: as Name
	if p.peekTokenIs(lexer.IDENT) && p.peekToken.Literal == "as" {
		p.nextToken() // consume 'as'
		if !p.expectPeek(lexer.IDENT) {
			return nil
		}
		stmt.Alias = p.curToken.Literal
	}

	return stmt
}

// ---------------------------------------------------------------------------
// Type expression parser
// ---------------------------------------------------------------------------

// parseTypeExpr reads a type expression from the current token position and
// returns it as a string. Handles generics (Option[String]), nested generics
// (Map[String, List[Int]]), and list shorthand ([Int]).
func (p *Parser) parseTypeExpr() string {
	// List shorthand: [Type]
	if p.curTokenIs(lexer.LBRACKET) {
		result := "["
		p.nextToken()
		result += p.parseTypeExpr()
		if p.peekTokenIs(lexer.RBRACKET) {
			p.nextToken()
		}
		result += "]"
		return result
	}

	var result strings.Builder
	result.WriteString(p.curToken.Literal)

	// Dotted type path: Module.Type
	for p.peekTokenIs(lexer.DOT) {
		p.nextToken() // consume '.'
		p.nextToken() // consume next segment
		result.WriteString("." + p.curToken.Literal)
	}

	// Check for generic: Name[T, U]
	if p.peekTokenIs(lexer.LBRACKET) {
		p.nextToken() // consume '['
		result.WriteString("[")
		p.nextToken()
		result.WriteString(p.parseTypeExpr())

		for p.peekTokenIs(lexer.COMMA) {
			p.nextToken() // consume ','
			result.WriteString(", ")
			p.nextToken()
			result.WriteString(p.parseTypeExpr())
		}

		if p.peekTokenIs(lexer.RBRACKET) {
			p.nextToken()
		}
		result.WriteString("]")
	}

	return result.String()
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func (p *Parser) isCapability(t lexer.TokenType) bool {
	switch t {
	case lexer.ISO, lexer.TRN, lexer.REF, lexer.VAL, lexer.BOX, lexer.TAG:
		return true
	}
	return false
}

func (p *Parser) parseExpressionList(end lexer.TokenType) []Expression {
	var list []Expression

	if p.peekTokenIs(end) {
		p.nextToken()
		return list
	}

	p.nextToken()
	list = append(list, p.parseExpression(LOWEST))

	for p.peekTokenIs(lexer.COMMA) {
		p.nextToken()
		if p.peekTokenIs(end) {
			break
		}
		p.nextToken()
		list = append(list, p.parseExpression(LOWEST))
	}

	if !p.expectPeek(end) {
		return nil
	}

	return list
}

// ---------------------------------------------------------------------------
// Spread expression: ...expr
// ---------------------------------------------------------------------------

func (p *Parser) parseSpreadExpression() Expression {
	tok := p.curToken
	p.nextToken()
	value := p.parseExpression(PREFIX)
	return &SpreadExpression{Token: tok, Value: value}
}

// ---------------------------------------------------------------------------
// Super expression: super
// ---------------------------------------------------------------------------

func (p *Parser) parseSuperExpression() Expression {
	return &SuperExpression{Token: p.curToken}
}

// ---------------------------------------------------------------------------
// Let destructure: let [a, b, ...rest] = expr
// ---------------------------------------------------------------------------

func (p *Parser) parseLetDestructure(letToken lexer.Token) *LetDestructureStatement {
	stmt := &LetDestructureStatement{Token: letToken}
	stmt.Pattern.Kind = "list"

	p.nextToken() // consume '['
	p.nextToken() // move to first name or ...

	idx := 0
	for !p.curTokenIs(lexer.RBRACKET) && !p.curTokenIs(lexer.EOF) {
		if p.curTokenIs(lexer.SPREAD) {
			// ...rest
			p.nextToken() // move to rest name
			stmt.Pattern.RestName = p.curToken.Literal
			stmt.Pattern.RestIdx = idx
		} else {
			stmt.Pattern.Names = append(stmt.Pattern.Names, p.curToken.Literal)
			idx++
		}

		if p.peekTokenIs(lexer.COMMA) {
			p.nextToken() // consume ','
		}
		p.nextToken()
	}

	// curToken is now ']'
	if !p.expectPeek(lexer.ASSIGN) {
		return nil
	}
	p.nextToken()
	stmt.Value = p.parseExpression(LOWEST)

	if p.peekTokenIs(lexer.SEMICOLON) {
		p.nextToken()
	}

	return stmt
}

// ---------------------------------------------------------------------------
// Export statement: export <declaration>
// ---------------------------------------------------------------------------

func (p *Parser) parseExportStatement() *ExportStatement {
	tok := p.curToken
	p.nextToken() // move past 'export' to the inner statement
	inner := p.parseStatement()
	return &ExportStatement{Token: tok, Inner: inner}
}

func (p *Parser) parseEvalDecl() *EvalDecl {
	decl := &EvalDecl{Token: p.curToken, Mocks: map[string]Expression{}}
	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	decl.Name = p.curToken.Literal
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		if !p.curTokenIs(lexer.IDENT) && !p.curTokenIs(lexer.AGENT) {
			p.errors = append(p.errors, fmt.Sprintf("eval block: expected key identifier, got %s (line %d, col %d)",
				p.curToken.Type, p.curToken.Line, p.curToken.Col))
			return nil
		}
		key := p.curToken.Literal
		line, col := p.curToken.Line, p.curToken.Col
		if (key == "mocks" || key == "expect") && p.peekTokenIs(lexer.LBRACE) {
			p.nextToken()
			entries := p.parseEvalEntries()
			if entries == nil {
				return nil
			}
			if key == "expect" {
				decl.Expect = entries
			} else {
				for _, e := range entries {
					decl.Mocks[e.Key] = e.Value
				}
			}
			p.nextToken()
			continue
		}
		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken()
		expr := p.parseExpression(LOWEST)
		switch key {
		case "agent":
			if id, ok := expr.(*Identifier); ok {
				decl.Agent = id.Value
			}
		case "prompt":
			decl.Prompt = expr
		case "script":
			if list, ok := expr.(*ListLiteral); ok {
				decl.Script = list.Elements
			}
		case "live":
			if b, ok := expr.(*BooleanLiteral); ok {
				decl.Live = b.Value
			}
		case "runs":
			if il, ok := expr.(*IntegerLiteral); ok {
				decl.Runs = int(il.Value)
			}
		case "pass_rate":
			switch n := expr.(type) {
			case *FloatLiteral:
				decl.PassRate = n.Value
			case *IntegerLiteral:
				decl.PassRate = float64(n.Value)
			}
		default:
			p.errors = append(p.errors, fmt.Sprintf("unknown eval key %q (line %d, col %d)", key, line, col))
			return nil
		}
		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}
	return decl
}

func (p *Parser) parseEvalEntries() []EvalEntry {
	entries := []EvalEntry{}
	p.nextToken()
	for !p.curTokenIs(lexer.RBRACE) && !p.curTokenIs(lexer.EOF) {
		key := p.curToken.Literal
		line, col := p.curToken.Line, p.curToken.Col
		if !p.expectPeek(lexer.COLON) {
			return nil
		}
		p.nextToken()
		entries = append(entries, EvalEntry{Key: key, Value: p.parseExpression(LOWEST), Line: line, Col: col})
		p.nextToken()
		if p.curTokenIs(lexer.COMMA) {
			p.nextToken()
		}
	}
	return entries
}
