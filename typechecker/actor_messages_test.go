package typechecker

import "testing"

const counterSrc = "actor Counter {\n  state count: Int = 0\n  receive Increment { self.count += 1 }\n  receive Add(n: Int) { self.count += n }\n  receive GetCount -> Int { self.count }\n}\n"

func TestChecker_Send_UnknownReceive(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"let c = spawn Counter()\nc <- Nope", "actor Counter has no receive 'Nope'")
}

func TestChecker_Ask_UnknownReceive(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"let c = spawn Counter()\nc.ask(Nope)", "actor Counter has no receive 'Nope'")
}

func TestChecker_Send_UntypedTarget_UndefinedMessage(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"fn poke(a: Actor) {\n  a <- Nope\n}", "undefined message 'Nope'")
}

func TestChecker_Send_ArgumentType(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"let c = spawn Counter()\nc <- Add(n: \"x\")", "argument 'n' of message 'Add': expected Int, got String")
}

func TestChecker_Send_Arity(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"let c = spawn Counter()\nc <- Add(1, 2)", "message 'Add' expects 1 argument, got 2")
}

func TestChecker_Send_MissingArgument(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"let c = spawn Counter()\nc <- Add", "message 'Add' is missing argument 'n'")
}

func TestChecker_Ask_ReplyTypeFlowsThroughResult(t *testing.T) {
	checkErrorsExactly(t, counterSrc+"fn f(c: Counter) -> Result[String, Error] {\n  let n: String = c.ask(GetCount)?\n  Ok(n)\n}",
		"type mismatch: expected String, got Int")
}

func TestChecker_Send_ValidMessagesPass(t *testing.T) {
	checkOK(t, counterSrc+"let c = spawn Counter()\nc <- Increment\nc <- Add(n: 2)\nc <- Add(3)\nlet r = c.ask(GetCount) ?? 0")
}
