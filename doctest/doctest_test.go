// Package doctest type-checks the Yoru code blocks embedded in the mdBook
// documentation (docs/book/src) so the docs cannot drift out of sync with the
// language the compiler actually accepts.
//
// Every fenced block whose info string's first token is "yoru" is extracted and
// run through the same lex -> parse -> type-check pipeline as `yoru check`. A
// block that is an intentional fragment (a snippet that references undeclared
// surrounding context and is not meant to compile standalone) is opted out by
// marking its fence `yoru,ignore` — the grammar is still shown to readers, but
// the harness skips it.
//
// This is the doc-test harness: if a governance-era (or any) API change breaks
// a documented example, `go test ./doctest/` fails, exactly like a broken unit
// test.
package doctest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/typechecker"
)

type codeBlock struct {
	line int    // 1-indexed line of the opening fence
	info string // full info string after the backticks, e.g. "yoru,ignore"
	code string
}

// extractYoruBlocks pulls every fenced block whose language (the first token of
// the info string) is "yoru". Fences are not nested in the book, so a simple
// line scan is exact — and avoids RE2's lack of backreferences for matching
// indentation.
func extractYoruBlocks(src string) []codeBlock {
	lines := strings.Split(src, "\n")
	var blocks []codeBlock
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimLeft(lines[i], " \t")
		if !strings.HasPrefix(trimmed, "```") {
			continue
		}
		info := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
		start := i
		var body []string
		j := i + 1
		for ; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "```" {
				break
			}
			body = append(body, lines[j])
		}
		lang := info
		if k := strings.IndexAny(info, ", \t"); k >= 0 {
			lang = info[:k]
		}
		if lang == "yoru" {
			blocks = append(blocks, codeBlock{line: start + 1, info: info, code: strings.Join(body, "\n")})
		}
		i = j // resume after the closing fence
	}
	return blocks
}

// checkSource mirrors cmd/yoru/check.go's checkCmd: lex + parse, then type-check
// only if the parse produced a clean AST.
func checkSource(src string) []string {
	var errs []string
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	for _, e := range p.Errors() {
		errs = append(errs, "parse error: "+e)
	}
	if len(p.Errors()) == 0 && prog != nil {
		res := typechecker.NewChecker().Check(prog)
		for _, e := range res.Errors {
			errs = append(errs, "type error: "+strings.TrimPrefix(e, "parse error: "))
		}
	}
	return errs
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found walking up from cwd")
		}
		dir = parent
	}
}

func TestDocBookExamplesTypeCheck(t *testing.T) {
	root := repoRoot(t)
	bookDir := filepath.Join(root, "docs", "book", "src")

	var checked, ignored int
	err := filepath.WalkDir(bookDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for _, b := range extractYoruBlocks(string(data)) {
			if strings.Contains(b.info, "ignore") {
				ignored++
				continue
			}
			checked++
			if errs := checkSource(b.code); len(errs) > 0 {
				t.Errorf("%s:%d — documented yoru block does not type-check:\n    %s\n"+
					"    (if this is an intentional fragment, mark its fence ```yoru,ignore)",
					rel, b.line, strings.Join(errs, "\n    "))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no checkable yoru blocks found — extraction is likely broken")
	}
	t.Logf("checked %d yoru blocks (%d fragments ignored)", checked, ignored)
}
