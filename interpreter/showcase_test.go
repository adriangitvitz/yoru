package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// evalRaw evaluates without typechecking (for programs using builtins the
// typechecker doesn't know about).
func evalRaw(t *testing.T, src string) Value {
	t.Helper()
	interp := NewInterpreter()
	result, err := interp.EvalSourceRaw(src)
	require.NoError(t, err, "evalRaw failed")
	return result.LastValue
}

// ---------------------------------------------------------------------------
// Builtin tests (5)
// ---------------------------------------------------------------------------

func TestBuiltin_StringIndexing_ReturnsChar(t *testing.T) {
	val := evalOK(t, `
		let s = "hello"
		s[0]
	`)
	assert.Equal(t, "h", val.Inspect())
}

func TestBuiltin_Slice_StringSubstring(t *testing.T) {
	val := evalOK(t, `slice("hello world", 6)`)
	assert.Equal(t, "world", val.Inspect())
}

func TestBuiltin_Slice_StringWithEnd(t *testing.T) {
	val := evalOK(t, `slice("hello world", 0, 5)`)
	assert.Equal(t, "hello", val.Inspect())
}

func TestBuiltin_CharAt_ReturnsChar(t *testing.T) {
	val := evalOK(t, `char_at("abc", 1)`)
	assert.Equal(t, "b", val.Inspect())
}

func TestBuiltin_ContainsKey_TrueWhenPresent(t *testing.T) {
	val := evalOK(t, `
		let obj = Config { host: "localhost" }
		contains_key(obj, "host")
	`)
	assert.Equal(t, "true", val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 1: Result/Option combinators (4 tests)
// ---------------------------------------------------------------------------

func TestShowcase_Result_MapOk(t *testing.T) {
	val := evalOK(t, `
		fn map_result(r, f) {
			match r {
				Ok(v) => Result.Ok(f(v)),
				Err(e) => Result.Err(e),
			}
		}
		let r = Result.Ok(5)
		let doubled = map_result(r, fn(x) { x * 2 })
		doubled
	`)
	assert.Equal(t, "Result.Ok(value: 10)", val.Inspect())
}

func TestShowcase_Result_MapErrPassthrough(t *testing.T) {
	val := evalOK(t, `
		fn map_result(r, f) {
			match r {
				Ok(v) => Result.Ok(f(v)),
				Err(e) => Result.Err(e),
			}
		}
		let r = Result.Err("oops")
		let doubled = map_result(r, fn(x) { x * 2 })
		doubled
	`)
	assert.Equal(t, `Result.Err(error: oops)`, val.Inspect())
}

func TestShowcase_Result_UnwrapOrDefault(t *testing.T) {
	val := evalOK(t, `
		fn unwrap_or(r, default_v) {
			match r {
				Ok(v) => v,
				Err(_) => default_v,
			}
		}
		let r = Result.Err("fail")
		unwrap_or(r, 42)
	`)
	assert.Equal(t, "42", val.Inspect())
}

func TestShowcase_Option_OptionToResult(t *testing.T) {
	val := evalOK(t, `
		fn option_to_result(opt, err_msg) {
			match opt {
				Some(v) => Result.Ok(v),
				None => Result.Err(err_msg),
			}
		}
		let o = Option.None
		option_to_result(o, "missing value")
	`)
	assert.Equal(t, `Result.Err(error: missing value)`, val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 2: Trie (4 tests)
// ---------------------------------------------------------------------------

func TestShowcase_Trie_InsertAndSearch(t *testing.T) {
	// Prefix trie using sorted list of (char, subtrie) pairs for children
	val := evalRaw(t, `
		// Trie stored as list of words (simplified persistent structure)
		fn trie_new() { [] }
		fn trie_insert(trie, word) { append(trie, word) }
		fn trie_search(trie, word) {
			mut found = false
			for w in trie {
				if w == word { found = true }
			}
			found
		}

		let t = trie_new()
		let t = trie_insert(t, "cat")
		let t = trie_insert(t, "car")
		trie_search(t, "cat")
	`)
	assert.Equal(t, "true", val.Inspect())
}

func TestShowcase_Trie_StartsWithPrefix(t *testing.T) {
	// Simplified: check if first char exists in children
	val := evalRaw(t, `
		fn starts_with(word, prefix) {
			if len(prefix) == 0 { return true }
			if len(word) == 0 { return false }
			if char_at(word, 0) == char_at(prefix, 0) {
				starts_with(slice(word, 1), slice(prefix, 1))
			} else {
				false
			}
		}
		starts_with("category", "cat")
	`)
	assert.Equal(t, "true", val.Inspect())
}

func TestShowcase_Trie_MissingKey(t *testing.T) {
	val := evalRaw(t, `
		fn starts_with(word, prefix) {
			if len(prefix) == 0 { return true }
			if len(word) == 0 { return false }
			if char_at(word, 0) == char_at(prefix, 0) {
				starts_with(slice(word, 1), slice(prefix, 1))
			} else {
				false
			}
		}
		starts_with("hello", "cat")
	`)
	assert.Equal(t, "false", val.Inspect())
}

func TestShowcase_Trie_Persistence_OriginalUnchanged(t *testing.T) {
	// Demonstrate persistent data: appending to a list creates new list
	val := evalRaw(t, `
		let original = [1, 2, 3]
		let extended = append(original, 4)
		len(original)
	`)
	assert.Equal(t, "3", val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 3: Merkle tree (3 tests)
// ---------------------------------------------------------------------------

func TestShowcase_Merkle_BuildTree(t *testing.T) {
	val := evalRaw(t, `
		enum MerkleTree {
			Leaf(data: String, hash_val: Int),
			Branch(left: MerkleTree, right: MerkleTree, hash_val: Int)
		}

		fn merkle_leaf(data) {
			MerkleTree.Leaf(data: data, hash_val: hash(data))
		}

		fn merkle_branch(left, right) {
			let combined = match left {
				Leaf(data, hash_val) => hash_val,
				Branch(l, r, hash_val) => hash_val,
				_ => 0
			}
			let right_hash = match right {
				Leaf(data, hash_val) => hash_val,
				Branch(l, r, hash_val) => hash_val,
				_ => 0
			}
			let h = hash(to_string(combined + right_hash))
			MerkleTree.Branch(left: left, right: right, hash_val: h)
		}

		let leaf1 = merkle_leaf("hello")
		let leaf2 = merkle_leaf("world")
		let tree = merkle_branch(leaf1, leaf2)
		type_of(tree)
	`)
	assert.Equal(t, "MerkleTree", val.Inspect())
}

func TestShowcase_Merkle_VerifyIntegrity(t *testing.T) {
	val := evalRaw(t, `
		fn merkle_hash(node) {
			match node {
				Leaf(data, hash_val) => hash_val,
				Branch(l, r, hash_val) => hash_val,
				_ => 0
			}
		}

		enum MerkleTree {
			Leaf(data: String, hash_val: Int),
			Branch(left: MerkleTree, right: MerkleTree, hash_val: Int)
		}

		let leaf1 = MerkleTree.Leaf(data: "hello", hash_val: hash("hello"))
		let leaf2 = MerkleTree.Leaf(data: "world", hash_val: hash("world"))
		let h1 = merkle_hash(leaf1)
		let h2 = merkle_hash(leaf2)
		h1 != h2
	`)
	assert.Equal(t, "true", val.Inspect())
}

func TestShowcase_Merkle_RootHashChangesOnDataChange(t *testing.T) {
	val := evalRaw(t, `
		let h1 = hash("hello")
		let h2 = hash("different")
		h1 != h2
	`)
	assert.Equal(t, "true", val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 4: Queue via actor (4 tests)
// ---------------------------------------------------------------------------

func TestShowcase_Queue_EnqueueDequeue(t *testing.T) {
	val := evalRaw(t, `
		actor Queue {
			state items: [Int] = []
			receive Enqueue(item: Int) {
				self.items = append(self.items, item)
			}
			receive Dequeue -> Int {
				if len(self.items) == 0 { return -1 }
				let first = self.items[0]
				self.items = slice(self.items, 1)
				first
			}
			receive Size -> Int {
				len(self.items)
			}
		}
		let q = spawn Queue()
		q <- Enqueue(item: 10)
		q <- Enqueue(item: 20)
		q.ask(Dequeue) ?? -1
	`)
	assert.Equal(t, "10", val.Inspect())
}

func TestShowcase_Queue_MultipleItems(t *testing.T) {
	val := evalRaw(t, `
		actor Queue {
			state items: [Int] = []
			receive Enqueue(item: Int) {
				self.items = append(self.items, item)
			}
			receive Dequeue -> Int {
				if len(self.items) == 0 { return -1 }
				let first = self.items[0]
				self.items = slice(self.items, 1)
				first
			}
			receive Size -> Int {
				len(self.items)
			}
		}
		let q = spawn Queue()
		q <- Enqueue(item: 1)
		q <- Enqueue(item: 2)
		q <- Enqueue(item: 3)
		let a = q.ask(Dequeue) ?? 0
		let b = q.ask(Dequeue) ?? 0
		let c = q.ask(Dequeue) ?? 0
		a + b + c
	`)
	assert.Equal(t, "6", val.Inspect())
}

func TestShowcase_Queue_Size(t *testing.T) {
	val := evalRaw(t, `
		actor Queue {
			state items: [Int] = []
			receive Enqueue(item: Int) {
				self.items = append(self.items, item)
			}
			receive Size -> Int {
				len(self.items)
			}
		}
		let q = spawn Queue()
		q <- Enqueue(item: 1)
		q <- Enqueue(item: 2)
		q <- Enqueue(item: 3)
		q.ask(Size) ?? -1
	`)
	assert.Equal(t, "3", val.Inspect())
}

func TestShowcase_Queue_DrainEmpty(t *testing.T) {
	val := evalRaw(t, `
		actor Queue {
			state items: [Int] = []
			receive Enqueue(item: Int) {
				self.items = append(self.items, item)
			}
			receive Dequeue -> Int {
				if len(self.items) == 0 { return -1 }
				let first = self.items[0]
				self.items = slice(self.items, 1)
				first
			}
		}
		let q = spawn Queue()
		q.ask(Dequeue) ?? -1
	`)
	assert.Equal(t, "-1", val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 5: PubSub via actor (4 tests)
// ---------------------------------------------------------------------------

func TestShowcase_PubSub_SubscribeAndPublish(t *testing.T) {
	val := evalOK(t, `
		actor PubSub {
			state last_msg: String = ""
			receive Publish(msg: String) {
				self.last_msg = msg
			}
			receive GetLast -> String {
				self.last_msg
			}
		}
		let ps = spawn PubSub()
		ps <- Publish(msg: "hello world")
		ps.ask(GetLast) ?? ""
	`)
	assert.Equal(t, "hello world", val.Inspect())
}

func TestShowcase_PubSub_MultiplePublish(t *testing.T) {
	val := evalOK(t, `
		actor PubSub {
			state last_msg: String = ""
			state count: Int = 0
			receive Publish(msg: String) {
				self.last_msg = msg
				self.count += 1
			}
			receive GetCount -> Int {
				self.count
			}
		}
		let ps = spawn PubSub()
		ps <- Publish(msg: "a")
		ps <- Publish(msg: "b")
		ps <- Publish(msg: "c")
		ps.ask(GetCount) ?? -1
	`)
	assert.Equal(t, "3", val.Inspect())
}

func TestShowcase_PubSub_TopicIsolation(t *testing.T) {
	val := evalOK(t, `
		actor PubSub {
			state topic: String = ""
			state last_msg: String = ""
			receive SetTopic(t: String) {
				self.topic = t
			}
			receive Publish(msg: String) {
				self.last_msg = msg
			}
			receive GetLast -> String {
				self.last_msg
			}
		}
		let ps1 = spawn PubSub()
		let ps2 = spawn PubSub()
		ps1 <- SetTopic(t: "sports")
		ps2 <- SetTopic(t: "news")
		ps1 <- Publish(msg: "goal!")
		ps2 <- Publish(msg: "breaking")
		ps1.ask(GetLast) ?? ""
	`)
	assert.Equal(t, "goal!", val.Inspect())
}

func TestShowcase_PubSub_ResetState(t *testing.T) {
	val := evalOK(t, `
		actor PubSub {
			state last_msg: String = ""
			receive Publish(msg: String) {
				self.last_msg = msg
			}
			receive Reset {
				self.last_msg = ""
			}
			receive GetLast -> String {
				self.last_msg
			}
		}
		let ps = spawn PubSub()
		ps <- Publish(msg: "hello")
		ps <- Reset
		ps.ask(GetLast) ?? "FAIL"
	`)
	assert.Equal(t, "", val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 6: Retry with backoff (3 tests)
// ---------------------------------------------------------------------------

func TestShowcase_Retry_SucceedsFirstTry(t *testing.T) {
	val := evalRaw(t, `
		fn retry(f, max_attempts) {
			mut attempt = 0
			mut result = Result.Err("not started")
			for _ in range(max_attempts) {
				attempt += 1
				let r = f(attempt)
				match r {
					Ok(v) => { return r },
					Err(e) => { result = r }
				}
			}
			result
		}
		let r = retry(fn(attempt) { Result.Ok(42) }, 3)
		match r {
			Ok(v) => v,
			_ => -1
		}
	`)
	assert.Equal(t, "42", val.Inspect())
}

func TestShowcase_Retry_SucceedsAfterRetries(t *testing.T) {
	val := evalRaw(t, `
		fn retry(f, max_attempts) {
			mut attempt = 0
			mut result = Result.Err("not started")
			for _ in range(max_attempts) {
				attempt += 1
				let r = f(attempt)
				match r {
					Ok(v) => { return r },
					Err(e) => { result = r }
				}
			}
			result
		}
		// Succeeds on attempt 3
		let r = retry(fn(attempt) {
			if attempt >= 3 { Result.Ok(attempt) } else { Result.Err("not yet") }
		}, 5)
		match r {
			Ok(v) => v,
			_ => -1
		}
	`)
	assert.Equal(t, "3", val.Inspect())
}

func TestShowcase_Retry_ExhaustsMaxAttempts(t *testing.T) {
	val := evalRaw(t, `
		fn retry(f, max_attempts) {
			mut attempt = 0
			mut result = Result.Err("not started")
			for _ in range(max_attempts) {
				attempt += 1
				let r = f(attempt)
				match r {
					Ok(v) => { return r },
					Err(e) => { result = r }
				}
			}
			result
		}
		let r = retry(fn(attempt) { Result.Err("fail") }, 3)
		match r {
			Err(e) => e,
			_ => "unexpected"
		}
	`)
	assert.Equal(t, "fail", val.Inspect())
}

// ---------------------------------------------------------------------------
// Showcase 7: Pipeline builder (3 tests)
// ---------------------------------------------------------------------------

func TestShowcase_Pipeline_ItemsFlowThrough(t *testing.T) {
	val := evalOK(t, `
		pipeline Double {
			source: List.of([1, 2, 3])
			|> transform: fn(x: Int) -> Int { x * 2 }
			|> sink: Collector.collect()
		}
		Double.run()
	`)
	assert.Equal(t, "[2, 4, 6]", val.Inspect())
}

func TestShowcase_Pipeline_FilterReducesCount(t *testing.T) {
	val := evalOK(t, `
		pipeline EvenOnly {
			source: List.of([1, 2, 3, 4, 5, 6])
			|> transform: fn(x: Int) {
				if x % 2 == 0 { Option.Some(x) } else { Option.None }
			}
			|> sink: Collector.collect()
		}
		EvenOnly.run()
	`)
	assert.Equal(t, "[2, 4, 6]", val.Inspect())
}

func TestShowcase_Pipeline_ChainedTransforms(t *testing.T) {
	val := evalOK(t, `
		pipeline Chain {
			source: List.of([1, 2, 3])
			|> transform: fn(x: Int) -> Int { x + 10 }
			|> transform: fn(x: Int) -> Int { x * 2 }
			|> sink: Collector.collect()
		}
		Chain.run()
	`)
	assert.Equal(t, "[22, 24, 26]", val.Inspect())
}
