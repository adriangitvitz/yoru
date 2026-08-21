package interpreter

import (
	"fmt"
	"sort"

	"github.com/adriangitvitz/yoru/manifest"
)

// CheckManifestDivergence compares the statically-bound manifest (pre-eval,
// from the import AST walk) with the runtime-collected set (BuildManifest
// after evaluation). Any divergence means the static view missed something
// — the enforcement ceiling may have been wrong — so it panics loudly
// naming the first difference (close-governance-bypasses, task 4.3).
//
// Called by the CLI after EvalProgram in multi-file mode.
func CheckManifestDivergence(runtime, staticBound *manifest.Manifest) {
	rk := constructKeySet(runtime)
	sk := constructKeySet(staticBound)

	for _, k := range rk {
		if !containsStr(sk, k) {
			panic(fmt.Sprintf("governance: runtime declaration set diverges from statically-bound manifest: extra %s", k))
		}
	}
	for _, k := range sk {
		if !containsStr(rk, k) {
			panic(fmt.Sprintf("governance: runtime declaration set diverges from statically-bound manifest: missing %s", k))
		}
	}

	rg := grantKeySet(runtime)
	sg := grantKeySet(staticBound)
	for _, g := range rg {
		if !containsStr(sg, g) {
			panic(fmt.Sprintf("governance: runtime capability grants diverge from statically-bound manifest: extra %s", g))
		}
	}
	for _, g := range sg {
		if !containsStr(rg, g) {
			panic(fmt.Sprintf("governance: runtime capability grants diverge from statically-bound manifest: missing %s", g))
		}
	}
}

func containsStr(sorted []string, s string) bool {
	i := sort.SearchStrings(sorted, s)
	return i < len(sorted) && sorted[i] == s
}

func constructKeySet(m *manifest.Manifest) []string {
	keys := make([]string, 0, len(m.Constructs))
	for _, c := range m.Constructs {
		keys = append(keys, c.Kind+" '"+c.Name+"'")
	}
	sort.Strings(keys)
	return keys
}

func grantKeySet(m *manifest.Manifest) []string {
	keys := make([]string, 0, len(m.Capabilities))
	for _, g := range m.Capabilities {
		keys = append(keys, g.Name)
	}
	sort.Strings(keys)
	return keys
}

// manifestsEqual is a test-friendly boolean wrapper.
func manifestsEqual(a, b *manifest.Manifest) bool {
	if len(a.Constructs) != len(b.Constructs) || len(a.Capabilities) != len(b.Capabilities) {
		return false
	}
	ak := constructKeySet(a)
	bk := constructKeySet(b)
	for i := range ak {
		if ak[i] != bk[i] {
			return false
		}
	}
	ag := grantKeySet(a)
	bg := grantKeySet(b)
	for i := range ag {
		if ag[i] != bg[i] {
			return false
		}
	}
	return true
}
