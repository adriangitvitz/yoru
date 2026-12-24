package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestList_IndexAssign_OnMut_ReplacesElement(t *testing.T) {
	assert.Equal(t, "[5, 2]", evalRawLast(t, "mut zs = [1, 2]\nzs[0] = 5\nzs").Inspect())
}

func TestList_IndexAssign_DoesNotAffectOtherBindings(t *testing.T) {
	assert.Equal(t, "[1, 2]", evalRawLast(t, "mut zs = [1, 2]\nlet keep = zs\nzs[0] = 5\nkeep").Inspect())
}

func TestList_IndexAssign_Nested(t *testing.T) {
	assert.Equal(t, "[[1, 9], [3]]", evalRawLast(t, "mut g = [[1, 2], [3]]\ng[0][1] = 9\ng").Inspect())
}

func TestList_IndexCompoundAssign(t *testing.T) {
	assert.Equal(t, "[11, 2]", evalRawLast(t, "mut zs = [1, 2]\nzs[0] += 10\nzs").Inspect())
}

func TestList_IndexAssign_OnLet_Panics(t *testing.T) {
	evalPanicExactly(t, "let zs = [1, 2]\nzs[0] = 5", "runtime error: cannot assign to immutable binding 'zs'")
}

func TestList_IndexAssign_OutOfRange_Panics(t *testing.T) {
	evalPanicExactly(t, "mut zs = [1, 2]\nzs[2] = 5", "runtime error: list index 2 out of range (len 2)")
}

func TestMap_IndexAssign_SetsKey(t *testing.T) {
	assert.Equal(t, "2", evalRawLast(t, "mut m = Map.of(\"a\", 1)\nm[\"b\"] = 2\nm.get(\"b\")").Inspect())
}

func TestMap_Index_ReadsLikeGet(t *testing.T) {
	assert.Equal(t, &IntVal{V: 2}, evalRawLast(t, `Map.of("a", 2)["a"]`))
	assert.Equal(t, &NilVal{}, evalRawLast(t, `Map.of("a", 2)["b"]`))
}

func TestMap_Size_IsAMethod(t *testing.T) {
	assert.Equal(t, &IntVal{V: 2}, evalRawLast(t, `Map.of("a", 1, "b", 2).size()`))
}

func TestMap_UnknownMethod_Panics(t *testing.T) {
	evalPanicExactly(t, `Map.of("a", 1).length()`, "runtime error: Map has no method 'length'")
}

func TestMap_Of_NonStringKey_NamesYoruType(t *testing.T) {
	evalPanicExactly(t, `Map.of(1, "one")`, "runtime error: expected String key for Map.of, got Int at position 0")
}

func TestForIn_OverMap_SuggestsEntries(t *testing.T) {
	evalPanicExactly(t, "for k in Map.of(\"a\", 1) { }", "runtime error: for-in requires a list, got Map (iterate m.keys() or m.entries())")
}

func TestDestructure_TooFewElements_Panics(t *testing.T) {
	evalPanicExactly(t, "let [x, y, z] = [1]", "runtime error: list destructuring expects 3 elements, got 1")
}

func TestDestructure_TooManyElementsWithoutRest_Panics(t *testing.T) {
	evalPanicExactly(t, "let [x, y] = [1, 2, 3]", "runtime error: list destructuring expects 2 elements, got 3")
}

func TestDestructure_WithRest_NeedsAtLeastNamedCount(t *testing.T) {
	assert.Equal(t, "[]", evalRawLast(t, "let [a, ...rest] = [1]\nrest").Inspect())
	evalPanicExactly(t, "let [a, b, ...rest] = [1]", "runtime error: list destructuring expects at least 2 elements, got 1")
}

func TestSort_Floats(t *testing.T) {
	assert.Equal(t, "[0.5, 1.5, 2.5]", evalRawLast(t, `sort([2.5, 0.5, 1.5])`).Inspect())
}

func TestSort_MixedTypes_Panics(t *testing.T) {
	evalPanicExactly(t, `sort([1, "a"])`, "runtime error: sort() requires elements of one type (Int, Float or String), got Int and String")
}

func TestSort_UnsortableType_Panics(t *testing.T) {
	evalPanicExactly(t, `sort([true, false])`, "runtime error: sort() requires elements of one type (Int, Float or String), got Bool")
}

func TestFind_ReturnsOption(t *testing.T) {
	assert.Equal(t, "Option.Some(value: 3)", evalRawLast(t, `find([1, 3], fn(x: Int) => x > 1)`).Inspect())
	assert.Equal(t, "Option.None", evalRawLast(t, `find([1, 3], fn(x: Int) => x > 9)`).Inspect())
}

func TestFilter_NonBoolPredicate_Panics(t *testing.T) {
	evalPanicExactly(t, `filter([1, 2], fn(x: Int) => x)`, "runtime error: filter() predicate must return Bool, got Int")
}

func TestString_Index_ByCodePoint(t *testing.T) {
	assert.Equal(t, &StringVal{V: "a"}, evalRawLast(t, `"ñandú"[1]`))
}
