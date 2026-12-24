package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const counterActor = "actor Counter {\n  state count: Int = 0\n  receive Increment { self.count += 1 }\n  receive Add(n: Int) { self.count += n }\n  receive GetCount -> Int { self.count }\n}\nlet c = spawn Counter()\n"

func TestActor_SendUnknownMessage_Panics(t *testing.T) {
	evalPanicExactly(t, counterActor+"c <- Nope", "runtime error: actor Counter has no receive 'Nope'")
}

func TestActor_AskUnknownMessage_Panics(t *testing.T) {
	evalPanicExactly(t, counterActor+"c.ask(Nope)", "runtime error: actor Counter has no receive 'Nope'")
}

func TestActor_PositionalMessageArgument_Binds(t *testing.T) {
	v := evalRawLast(t, counterActor+"c <- Add(5)\nc.ask(GetCount)")
	assert.Equal(t, "Result.Ok(value: 5)", v.Inspect())
}

func TestActor_MessageArity_Panics(t *testing.T) {
	evalPanicExactly(t, counterActor+"c <- Add(1, 2)", "runtime error: message 'Add' expects 1 argument, got 2")
}

func TestActor_MessageMissingArgument_Panics(t *testing.T) {
	evalPanicExactly(t, counterActor+"c <- Add", "runtime error: message 'Add' is missing argument 'n'")
}

func TestActor_MessageUnknownArgument_Panics(t *testing.T) {
	evalPanicExactly(t, counterActor+"c <- Add(m: 1)", "runtime error: message 'Add' has no parameter 'm'")
}

func TestActor_MessageArgumentType_Panics(t *testing.T) {
	evalPanicExactly(t, counterActor+"c <- Add(n: \"x\")", "runtime error: argument 'n' of message 'Add': expected Int, got String")
}

func TestActor_AskReceiveWithoutReplyType_IsOkNil(t *testing.T) {
	v := evalRawLast(t, counterActor+"c.ask(Increment)")
	assert.Equal(t, "Result.Ok(value: nil)", v.Inspect())
}
