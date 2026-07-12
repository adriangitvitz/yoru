package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// ---------------------------------------------------------------------------
// Tier E — Match Guard Clauses
//
// `match x { pat if condition => body ... }` — guard runs after the pattern
// binds, with the bound vars in scope. If the guard is false, fall through
// to the next arm.
// ---------------------------------------------------------------------------

func Test_MatchGuard_PassesAndBranchTaken(t *testing.T) {
	src := `
fn label(n: Int) -> String {
  match n {
    x if x > 0 => "positive"
    _ => "zero or negative"
  }
}
label(5)
`
	assert.Equal(t, "positive", evalString(t, src))
}

func Test_MatchGuard_FailsFallsThrough(t *testing.T) {
	src := `
fn label(n: Int) -> String {
  match n {
    x if x > 0 => "positive"
    _ => "zero or negative"
  }
}
label(-3)
`
	assert.Equal(t, "zero or negative", evalString(t, src))
}

func Test_MatchGuard_AccessesBoundVariable(t *testing.T) {
	src := `
fn classify(temp: Int) -> String {
  match temp {
    t if t < 0     => "freezing"
    t if t < 15    => "cold"
    t if t < 25    => "mild"
    t if t < 35    => "warm"
    _              => "hot"
  }
}
classify(20)
`
	assert.Equal(t, "mild", evalString(t, src))
}

func Test_MatchGuard_OrderingPreserved(t *testing.T) {
	// Multiple guards could match; the first one in source order wins.
	src := `
fn first_match(n: Int) -> String {
  match n {
    x if x > 0 => "first-positive"
    x if x > -100 => "second-bigger-net"
    _ => "default"
  }
}
first_match(50)
`
	assert.Equal(t, "first-positive", evalString(t, src))
}

func Test_MatchGuard_NoGuard_StillWorks(t *testing.T) {
	// Regression: arms without guards should be unaffected.
	src := `
fn label(n: Int) -> String {
  match n {
    0 => "zero"
    1 => "one"
    _ => "other"
  }
}
label(0)
`
	assert.Equal(t, "zero", evalString(t, src))
}

func Test_MatchGuard_MixedWithGuardless(t *testing.T) {
	src := `
fn label(n: Int) -> String {
  match n {
    0 => "zero"
    x if x > 100 => "big"
    x if x > 0 => "small positive"
    _ => "negative"
  }
}
label(50)
`
	assert.Equal(t, "small positive", evalString(t, src))
}

func Test_MatchGuard_OnEnumDestructure(t *testing.T) {
	src := `
enum Status {
  Active(score: Int)
  Inactive
}

fn rank(s: Status) -> String {
  match s {
    Active(n) if n > 90 => "top"
    Active(n) if n > 50 => "mid"
    Active(_) => "low"
    Inactive => "out"
  }
}
rank(Status.Active(score: 95))
`
	assert.Equal(t, "top", evalString(t, src))
}

func Test_MatchGuard_AllFail_FallsToWildcard(t *testing.T) {
	src := `
fn label(n: Int) -> String {
  match n {
    x if x > 100 => "big"
    x if x > 50 => "medium"
    _ => "small"
  }
}
label(10)
`
	assert.Equal(t, "small", evalString(t, src))
}
