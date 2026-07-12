package lexer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenTypes extracts just the TokenType from a slice of tokens (excluding EOF).
func tokenTypes(tokens []Token) []TokenType {
	var types []TokenType
	for _, t := range tokens {
		if t.Type == EOF {
			continue
		}
		types = append(types, t.Type)
	}
	return types
}

// =============================================================================
// Group 1: Basic Keywords (tests 1-8)
// =============================================================================

func TestLexer_ObjectKeyword_ProducesOBJECTToken(t *testing.T) {
	tokens := CollectAll(New("object"))
	require.Len(t, tokens, 2)
	assert.Equal(t, OBJECT, tokens[0].Type)
	assert.Equal(t, "object", tokens[0].Literal)
}

func TestLexer_ActorKeyword_ProducesACTORToken(t *testing.T) {
	tokens := CollectAll(New("actor"))
	require.Len(t, tokens, 2)
	assert.Equal(t, ACTOR, tokens[0].Type)
	assert.Equal(t, "actor", tokens[0].Literal)
}

func TestLexer_PipelineKeyword_ProducesPIPELINEToken(t *testing.T) {
	tokens := CollectAll(New("pipeline"))
	require.Len(t, tokens, 2)
	assert.Equal(t, PIPELINE, tokens[0].Type)
	assert.Equal(t, "pipeline", tokens[0].Literal)
}

func TestLexer_FnKeyword_ProducesFNToken(t *testing.T) {
	tokens := CollectAll(New("fn"))
	require.Len(t, tokens, 2)
	assert.Equal(t, FN, tokens[0].Type)
	assert.Equal(t, "fn", tokens[0].Literal)
}

func TestLexer_LetKeyword_ProducesLETToken(t *testing.T) {
	tokens := CollectAll(New("let"))
	require.Len(t, tokens, 2)
	assert.Equal(t, LET, tokens[0].Type)
	assert.Equal(t, "let", tokens[0].Literal)
}

func TestLexer_EffectKeyword_ProducesEFFECTToken(t *testing.T) {
	tokens := CollectAll(New("effect"))
	require.Len(t, tokens, 2)
	assert.Equal(t, EFFECT, tokens[0].Type)
	assert.Equal(t, "effect", tokens[0].Literal)
}

func TestLexer_HandleKeyword_ProducesHANDLEToken(t *testing.T) {
	tokens := CollectAll(New("handle"))
	require.Len(t, tokens, 2)
	assert.Equal(t, HANDLE, tokens[0].Type)
	assert.Equal(t, "handle", tokens[0].Literal)
}

func TestLexer_AllStructuralKeywords_ProduceCorrectTokens(t *testing.T) {
	input := "object blueprint actor agent tool mcp service pipeline protocol impl effect handle flow"
	tokens := CollectAll(New(input))
	expected := []TokenType{
		OBJECT, BLUEPRINT, ACTOR, AGENT, TOOL, MCP, SERVICE, PIPELINE,
		PROTOCOL, IMPL, EFFECT, HANDLE, FLOW,
	}
	assert.Equal(t, expected, tokenTypes(tokens))
}

// =============================================================================
// Group 2: Reference Capability Keywords (tests 9-14)
// =============================================================================

func TestLexer_IsoKeyword_ProducesISOToken(t *testing.T) {
	tokens := CollectAll(New("iso"))
	require.Len(t, tokens, 2)
	assert.Equal(t, ISO, tokens[0].Type)
	assert.Equal(t, "iso", tokens[0].Literal)
}

func TestLexer_TrnKeyword_ProducesTRNToken(t *testing.T) {
	tokens := CollectAll(New("trn"))
	require.Len(t, tokens, 2)
	assert.Equal(t, TRN, tokens[0].Type)
}

func TestLexer_RefKeyword_ProducesREFToken(t *testing.T) {
	tokens := CollectAll(New("ref"))
	require.Len(t, tokens, 2)
	assert.Equal(t, REF, tokens[0].Type)
}

func TestLexer_ValKeyword_ProducesVALToken(t *testing.T) {
	tokens := CollectAll(New("val"))
	require.Len(t, tokens, 2)
	assert.Equal(t, VAL, tokens[0].Type)
}

func TestLexer_BoxKeyword_ProducesBOXToken(t *testing.T) {
	tokens := CollectAll(New("box"))
	require.Len(t, tokens, 2)
	assert.Equal(t, BOX, tokens[0].Type)
}

func TestLexer_AllCapabilityKeywords_ProduceCorrectTokens(t *testing.T) {
	input := "iso trn ref val box tag"
	tokens := CollectAll(New(input))
	expected := []TokenType{ISO, TRN, REF, VAL, BOX, TAG}
	assert.Equal(t, expected, tokenTypes(tokens))
}

// =============================================================================
// Group 3: Control Flow Keywords (tests 15-19)
// =============================================================================

func TestLexer_MatchKeyword_ProducesMATCHToken(t *testing.T) {
	tokens := CollectAll(New("match"))
	require.Len(t, tokens, 2)
	assert.Equal(t, MATCH, tokens[0].Type)
}

func TestLexer_IfElseKeywords_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("if else"))
	expected := []TokenType{IF, ELSE}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_ForInKeywords_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("for in"))
	expected := []TokenType{FOR, IN}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_WhileDoKeywords_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("while do"))
	expected := []TokenType{WHILE, DO}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_AllControlFlowKeywords_ProduceCorrectTokens(t *testing.T) {
	input := "match if else for in while do return spawn receive send emit yield"
	tokens := CollectAll(New(input))
	expected := []TokenType{
		MATCH, IF, ELSE, FOR, IN, WHILE, DO, RETURN,
		SPAWN, RECEIVE, SEND, EMIT, YIELD,
	}
	assert.Equal(t, expected, tokenTypes(tokens))
}

// =============================================================================
// Group 4: Yoru-Specific Operators (tests 20-26)
// =============================================================================

func TestLexer_ArrowOperator_ProducesARROWToken(t *testing.T) {
	tokens := CollectAll(New("->"))
	require.Len(t, tokens, 2)
	assert.Equal(t, ARROW, tokens[0].Type)
	assert.Equal(t, "->", tokens[0].Literal)
}

func TestLexer_FatArrowOperator_ProducesFATARROWToken(t *testing.T) {
	tokens := CollectAll(New("=>"))
	require.Len(t, tokens, 2)
	assert.Equal(t, FAT_ARROW, tokens[0].Type)
	assert.Equal(t, "=>", tokens[0].Literal)
}

func TestLexer_PipeForwardOperator_ProducesPIPEFORWARDToken(t *testing.T) {
	tokens := CollectAll(New("|>"))
	require.Len(t, tokens, 2)
	assert.Equal(t, PIPE_FORWARD, tokens[0].Type)
	assert.Equal(t, "|>", tokens[0].Literal)
}

func TestLexer_SendOperator_ProducesSENDOPToken(t *testing.T) {
	tokens := CollectAll(New("<-"))
	require.Len(t, tokens, 2)
	assert.Equal(t, SEND_OP, tokens[0].Type)
	assert.Equal(t, "<-", tokens[0].Literal)
}

func TestLexer_DoubleQuestionOperator_ProducesDOUBLEQUESTIONToken(t *testing.T) {
	tokens := CollectAll(New("??"))
	require.Len(t, tokens, 2)
	assert.Equal(t, DOUBLE_QUESTION, tokens[0].Type)
	assert.Equal(t, "??", tokens[0].Literal)
}

func TestLexer_SpreadOperator_ProducesSPREADToken(t *testing.T) {
	tokens := CollectAll(New("..."))
	require.Len(t, tokens, 2)
	assert.Equal(t, SPREAD, tokens[0].Type)
	assert.Equal(t, "...", tokens[0].Literal)
}

func TestLexer_AllOperators_ProduceCorrectTokens(t *testing.T) {
	input := "-> => |> <- ? ?? ... + - * / % == != < > <= >= && || ! = += -="
	tokens := CollectAll(New(input))
	expected := []TokenType{
		ARROW, FAT_ARROW, PIPE_FORWARD, SEND_OP, QUESTION, DOUBLE_QUESTION, SPREAD,
		PLUS, MINUS, STAR, SLASH, PERCENT,
		EQ, NEQ, LT, GT, LTE, GTE,
		AND, OR, BANG,
		ASSIGN, PLUS_ASSIGN, MINUS_ASSIGN,
	}
	assert.Equal(t, expected, tokenTypes(tokens))
}

// =============================================================================
// Group 5: Literals (tests 27-31)
// =============================================================================

func TestLexer_IntegerLiteral_ProducesINTLITToken(t *testing.T) {
	tokens := CollectAll(New("42"))
	require.Len(t, tokens, 2)
	assert.Equal(t, INT_LIT, tokens[0].Type)
	assert.Equal(t, "42", tokens[0].Literal)
}

func TestLexer_FloatLiteral_ProducesFLOATLITToken(t *testing.T) {
	tokens := CollectAll(New("3.14"))
	require.Len(t, tokens, 2)
	assert.Equal(t, FLOAT_LIT, tokens[0].Type)
	assert.Equal(t, "3.14", tokens[0].Literal)
}

func TestLexer_StringLiteral_ProducesSTRINGLITToken(t *testing.T) {
	tokens := CollectAll(New(`"hello world"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, "hello world", tokens[0].Literal)
}

func TestLexer_BooleanLiterals_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("true false"))
	expected := []TokenType{TRUE, FALSE}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_NilLiteral_ProducesNILToken(t *testing.T) {
	tokens := CollectAll(New("nil"))
	require.Len(t, tokens, 2)
	assert.Equal(t, NIL, tokens[0].Type)
	assert.Equal(t, "nil", tokens[0].Literal)
}

// =============================================================================
// Group 6: Identifiers vs Keywords (tests 32-34)
// =============================================================================

func TestLexer_Identifier_ProducesIDENTToken(t *testing.T) {
	tokens := CollectAll(New("myVariable"))
	require.Len(t, tokens, 2)
	assert.Equal(t, IDENT, tokens[0].Type)
	assert.Equal(t, "myVariable", tokens[0].Literal)
}

func TestLexer_StateIsIdentifier_NotKeyword(t *testing.T) {
	tokens := CollectAll(New("state"))
	require.Len(t, tokens, 2)
	assert.Equal(t, IDENT, tokens[0].Type)
	assert.Equal(t, "state", tokens[0].Literal)
}

func TestLexer_IdentifierWithKeywordPrefix_ProducesIDENTToken(t *testing.T) {
	// "letx" should be IDENT, not LET + IDENT("x")
	tokens := CollectAll(New("letx"))
	require.Len(t, tokens, 2)
	assert.Equal(t, IDENT, tokens[0].Type)
	assert.Equal(t, "letx", tokens[0].Literal)
}

// =============================================================================
// Group 7: Delimiters and Punctuation (tests 35-38)
// =============================================================================

func TestLexer_Parentheses_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("()"))
	expected := []TokenType{LPAREN, RPAREN}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_Braces_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("{}"))
	expected := []TokenType{LBRACE, RBRACE}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_Brackets_ProduceCorrectTokens(t *testing.T) {
	tokens := CollectAll(New("[]"))
	expected := []TokenType{LBRACKET, RBRACKET}
	assert.Equal(t, expected, tokenTypes(tokens))
}

func TestLexer_AllDelimiters_ProduceCorrectTokens(t *testing.T) {
	input := "( ) { } [ ] , : ; . @"
	tokens := CollectAll(New(input))
	expected := []TokenType{
		LPAREN, RPAREN, LBRACE, RBRACE, LBRACKET, RBRACKET,
		COMMA, COLON, SEMICOLON, DOT, AT,
	}
	assert.Equal(t, expected, tokenTypes(tokens))
}

// =============================================================================
// Group 8: Position Tracking (tests 39-40)
// =============================================================================

func TestLexer_SingleLine_TracksColumnPositions(t *testing.T) {
	tokens := CollectAll(New("let x = 42"))
	// let(1:1) x(1:5) =(1:7) 42(1:9)
	require.Len(t, tokens, 5) // + EOF
	assert.Equal(t, 1, tokens[0].Line)
	assert.Equal(t, 1, tokens[0].Col) // let
	assert.Equal(t, 1, tokens[1].Line)
	assert.Equal(t, 5, tokens[1].Col) // x
	assert.Equal(t, 1, tokens[2].Line)
	assert.Equal(t, 7, tokens[2].Col) // =
	assert.Equal(t, 1, tokens[3].Line)
	assert.Equal(t, 9, tokens[3].Col) // 42
}

func TestLexer_MultiLine_TracksLineAndColumnPositions(t *testing.T) {
	input := "let x = 42\nlet y = 10"
	tokens := CollectAll(New(input))
	// Line 1: let(1:1) x(1:5) =(1:7) 42(1:9) NEWLINE
	// Line 2: let(2:1) y(2:5) =(2:7) 10(2:9)
	types := tokenTypes(tokens)
	assert.Contains(t, types, NEWLINE)

	// Find second "let" — it should be on line 2
	var secondLet *Token
	count := 0
	for i := range tokens {
		if tokens[i].Type == LET {
			count++
			if count == 2 {
				secondLet = &tokens[i]
				break
			}
		}
	}
	require.NotNil(t, secondLet)
	assert.Equal(t, 2, secondLet.Line)
	assert.Equal(t, 1, secondLet.Col)
}

// =============================================================================
// Group 9: Comment Skipping (tests 41-43)
// =============================================================================

func TestLexer_SingleLineComment_IsSkipped(t *testing.T) {
	input := "let x // this is a comment\nlet y"
	tokens := CollectAll(New(input))
	types := tokenTypes(tokens)
	// Should have: LET, IDENT, NEWLINE, LET, IDENT — no comment tokens
	assert.Equal(t, []TokenType{LET, IDENT, NEWLINE, LET, IDENT}, types)
}

func TestLexer_MultiLineComment_IsSkipped(t *testing.T) {
	input := "let /* comment */ x"
	tokens := CollectAll(New(input))
	types := tokenTypes(tokens)
	assert.Equal(t, []TokenType{LET, IDENT}, types)
}

func TestLexer_MultiLineCommentSpanningLines_IsSkipped(t *testing.T) {
	input := "let /* multi\nline\ncomment */ x"
	tokens := CollectAll(New(input))
	types := tokenTypes(tokens)
	assert.Equal(t, []TokenType{LET, IDENT}, types)
	// x should be on line 3
	assert.Equal(t, 3, tokens[1].Line)
}

// =============================================================================
// Group 10: Real Yoru Programs (tests 44-45)
// =============================================================================

func TestLexer_ObjectDeclaration_ProducesCorrectTokenStream(t *testing.T) {
	input := `object User {
  id:    String,
  email: String,
}`
	tokens := CollectAll(New(input))
	types := tokenTypes(tokens)
	expected := []TokenType{
		OBJECT, IDENT, LBRACE, NEWLINE,
		IDENT, COLON, IDENT, COMMA, NEWLINE,
		IDENT, COLON, IDENT, COMMA, NEWLINE,
		RBRACE,
	}
	assert.Equal(t, expected, types)
}

func TestLexer_FunctionWithEffects_ProducesCorrectTokenStream(t *testing.T) {
	input := `fn fetch_user(id: String) -> Result[User, HttpError] effect [HTTP] {
  let resp = HTTP.get("/users/" + id)
  JSON.decode(resp.body)
}`
	tokens := CollectAll(New(input))
	types := tokenTypes(tokens)
	expected := []TokenType{
		// fn fetch_user ( id : String ) -> Result [ User , HttpError ] effect [ HTTP ] {
		FN, IDENT, LPAREN, IDENT, COLON, IDENT, RPAREN,
		ARROW, IDENT, LBRACKET, IDENT, COMMA, IDENT, RBRACKET,
		EFFECT, LBRACKET, IDENT, RBRACKET, LBRACE, NEWLINE,
		// let resp = HTTP . get ( "/users/" + id )
		LET, IDENT, ASSIGN, IDENT, DOT, IDENT, LPAREN, STRING_LIT, PLUS, IDENT, RPAREN, NEWLINE,
		// JSON . decode ( resp . body )
		IDENT, DOT, IDENT, LPAREN, IDENT, DOT, IDENT, RPAREN, NEWLINE,
		// }
		RBRACE,
	}
	assert.Equal(t, expected, types)
}

// =============================================================================
// Group 11: Delegate keyword (test 46)
// =============================================================================

func TestLexer_DelegateKeyword_ProducesDELEGATEToken(t *testing.T) {
	tokens := CollectAll(New("delegate"))
	require.Len(t, tokens, 2)
	assert.Equal(t, DELEGATE, tokens[0].Type)
	assert.Equal(t, "delegate", tokens[0].Literal)
}

// =============================================================================
// Group 12: String escape sequences (tests 47-53)
// =============================================================================

func TestLexer_StringEscape_Quote(t *testing.T) {
	tokens := CollectAll(New(`"say \"hi\""`))
	require.Len(t, tokens, 2) // STRING_LIT + EOF
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, `say "hi"`, tokens[0].Literal)
}

func TestLexer_StringEscape_Newline(t *testing.T) {
	tokens := CollectAll(New(`"line1\nline2"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, "line1\nline2", tokens[0].Literal)
}

func TestLexer_StringEscape_Tab(t *testing.T) {
	tokens := CollectAll(New(`"col1\tcol2"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, "col1\tcol2", tokens[0].Literal)
}

func TestLexer_StringEscape_Backslash(t *testing.T) {
	tokens := CollectAll(New(`"path\\to"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, `path\to`, tokens[0].Literal)
}

func TestLexer_StringEscape_CarriageReturn(t *testing.T) {
	tokens := CollectAll(New(`"a\rb"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, "a\rb", tokens[0].Literal)
}

func TestLexer_StringEscape_Mixed(t *testing.T) {
	tokens := CollectAll(New(`"hello\t\"world\"\n"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, "hello\t\"world\"\n", tokens[0].Literal)
}

func TestLexer_StringNoEscapes_StillWorks(t *testing.T) {
	tokens := CollectAll(New(`"plain string"`))
	require.Len(t, tokens, 2)
	assert.Equal(t, STRING_LIT, tokens[0].Type)
	assert.Equal(t, "plain string", tokens[0].Literal)
}

// ---------------------------------------------------------------------------
// DURATION_LIT — time-unit literals (Tier 3 GAPS.md)
//
// Valid suffixes: ns, us, ms, s, m, h. The suffix must immediately follow
// the numeric prefix and must not be followed by another identifier
// character (so `1seconds` lexes as `1` + `seconds`, not as a malformed
// duration).
// ---------------------------------------------------------------------------

func TestLexer_Duration_Seconds(t *testing.T) {
	tokens := CollectAll(New(`60s`))
	require.Len(t, tokens, 2) // DURATION_LIT, EOF
	assert.Equal(t, DURATION_LIT, tokens[0].Type)
	assert.Equal(t, "60s", tokens[0].Literal)
}

func TestLexer_Duration_Milliseconds(t *testing.T) {
	tokens := CollectAll(New(`500ms`))
	require.Len(t, tokens, 2)
	assert.Equal(t, DURATION_LIT, tokens[0].Type)
	assert.Equal(t, "500ms", tokens[0].Literal)
}

func TestLexer_Duration_Minutes(t *testing.T) {
	tokens := CollectAll(New(`5m`))
	require.Len(t, tokens, 2)
	assert.Equal(t, DURATION_LIT, tokens[0].Type)
	assert.Equal(t, "5m", tokens[0].Literal)
}

func TestLexer_Duration_Hours(t *testing.T) {
	tokens := CollectAll(New(`2h`))
	require.Len(t, tokens, 2)
	assert.Equal(t, DURATION_LIT, tokens[0].Type)
	assert.Equal(t, "2h", tokens[0].Literal)
}

func TestLexer_Duration_Float(t *testing.T) {
	tokens := CollectAll(New(`1.5s`))
	require.Len(t, tokens, 2)
	assert.Equal(t, DURATION_LIT, tokens[0].Type)
	assert.Equal(t, "1.5s", tokens[0].Literal)
}

func TestLexer_Duration_MicroAndNano(t *testing.T) {
	for _, lit := range []string{"100us", "100ns"} {
		tokens := CollectAll(New(lit))
		require.Len(t, tokens, 2, "lit %s", lit)
		assert.Equal(t, DURATION_LIT, tokens[0].Type, "lit %s", lit)
		assert.Equal(t, lit, tokens[0].Literal)
	}
}

func TestLexer_PlainInt_NoSuffix_StillInt(t *testing.T) {
	tokens := CollectAll(New(`60`))
	require.Len(t, tokens, 2)
	assert.Equal(t, INT_LIT, tokens[0].Type)
}

func TestLexer_NumberThenIdent_NotDuration(t *testing.T) {
	// `1seconds` (no whitespace) — `s` looks like a suffix but is
	// followed by more letters, so the lexer should split: INT 1, IDENT seconds.
	tokens := CollectAll(New(`1seconds`))
	require.Equal(t, INT_LIT, tokens[0].Type, "expected INT_LIT, got %s (%q)", tokens[0].Type, tokens[0].Literal)
	assert.Equal(t, "1", tokens[0].Literal)
	assert.Equal(t, IDENT, tokens[1].Type)
	assert.Equal(t, "seconds", tokens[1].Literal)
}

func TestLexer_NumberThenMsThenLetter_NotDuration(t *testing.T) {
	// `5msx` — `ms` looks like the millisecond suffix but is followed by
	// another letter; must split to INT 5 + IDENT msx.
	tokens := CollectAll(New(`5msx`))
	assert.Equal(t, INT_LIT, tokens[0].Type)
	assert.Equal(t, "5", tokens[0].Literal)
	assert.Equal(t, IDENT, tokens[1].Type)
	assert.Equal(t, "msx", tokens[1].Literal)
}

func TestLexer_Duration_InExpressionContext(t *testing.T) {
	// `backoff: 1s,` — duration as a contextual value, must lex cleanly.
	tokens := CollectAll(New(`backoff: 1s, max: 60s`))
	// IDENT(backoff), COLON, DURATION_LIT(1s), COMMA, IDENT(max), COLON, DURATION_LIT(60s), EOF
	require.GreaterOrEqual(t, len(tokens), 8)
	assert.Equal(t, DURATION_LIT, tokens[2].Type)
	assert.Equal(t, "1s", tokens[2].Literal)
	assert.Equal(t, DURATION_LIT, tokens[6].Type)
	assert.Equal(t, "60s", tokens[6].Literal)
}
