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
	line int
	info string
	code string
}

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
		i = j
	}
	return blocks
}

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
