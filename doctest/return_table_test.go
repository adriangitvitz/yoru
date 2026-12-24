package doctest

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/typechecker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookReturnTableMatchesBuiltinContracts(t *testing.T) {
	src, err := os.ReadFile("../docs/book/src/effects/built-in-effects.md")
	require.NoError(t, err)
	row := regexp.MustCompile("(?m)^\\| `([A-Za-z]+)\\.([a-z_0-9]+)` \\| `(.+)` \\|$")
	documented := map[string]string{}
	for _, m := range row.FindAllStringSubmatch(string(src), -1) {
		documented[m[1]+"."+m[2]] = strings.ReplaceAll(m[3], `\|`, "|")
	}
	for _, ns := range typechecker.BuiltinOperationNamespaces() {
		for _, op := range typechecker.BuiltinOperationNames(ns) {
			want, _ := typechecker.BuiltinReturnContract(ns, op)
			assert.Equal(t, want, documented[ns+"."+op], "%s.%s in the book's return table", ns, op)
			delete(documented, ns+"."+op)
		}
	}
	assert.Empty(t, documented, "rows for operations that do not exist")
}
