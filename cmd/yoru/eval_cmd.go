package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/adriangitvitz/yoru/interpreter"
	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
	"github.com/adriangitvitz/yoru/stdlib"
)

type evalReport struct {
	Name     string   `json:"name"`
	File     string   `json:"file"`
	Passed   bool     `json:"passed"`
	Failures []string `json:"failures"`
	Runs     int      `json:"runs"`
	Passes   int      `json:"passes"`
}

func evalCmd(args []string) int {
	var target, jsonOut, junitOut string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json", "--junit":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "yoru eval: %s needs a file path\n", args[i])
				return 1
			}
			if args[i] == "--json" {
				jsonOut = args[i+1]
			} else {
				junitOut = args[i+1]
			}
			i++
		default:
			target = args[i]
		}
	}
	if target == "" {
		fmt.Fprintln(os.Stderr, "usage: yoru eval <file|dir> [--json <file>] [--junit <file>]")
		return 1
	}
	files, err := evalFiles(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "yoru eval: %s\n", err)
		return 1
	}

	var reports []evalReport
	for _, file := range files {
		rs, code := runEvalFile(file)
		if code != 0 {
			return code
		}
		reports = append(reports, rs...)
	}

	failed := 0
	for _, r := range reports {
		if r.Passed {
			fmt.Printf("PASS %s\n", r.Name)
		} else {
			failed++
			fmt.Printf("FAIL %s: %s\n", r.Name, strings.Join(r.Failures, "; "))
		}
	}
	fmt.Printf("%d evals, %d passed, %d failed\n", len(reports), len(reports)-failed, failed)

	if jsonOut != "" {
		if err := writeEvalJSON(jsonOut, reports); err != nil {
			fmt.Fprintf(os.Stderr, "yoru eval: %s\n", err)
			return 1
		}
	}
	if junitOut != "" {
		if err := writeEvalJUnit(junitOut, reports); err != nil {
			fmt.Fprintf(os.Stderr, "yoru eval: %s\n", err)
			return 1
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func evalFiles(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{target}, nil
	}
	var files []string
	err = filepath.WalkDir(target, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".yr") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func runEvalFile(filename string) (reports []evalReport, code int) {
	data, err := os.ReadFile(filename)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s\n", filename, err)
		return nil, 1
	}
	p := parser.New(lexer.New(string(data)))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		for _, e := range p.Errors() {
			fmt.Fprintf(os.Stderr, "%s: parse error: %s\n", filename, e)
		}
		return nil, 2
	}
	if !hasEvals(prog) {
		return nil, 0
	}
	if errs := typecheckProgram(filename, prog); len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintln(os.Stderr, e)
		}
		return nil, 2
	}

	interp := interpreter.NewInterpreter()
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", filename, r)
			reports, code = nil, 3
		}
	}()
	stdlib.InstallAll(interp, os.Stderr)
	if code := installLLMClient(interp); code != 0 {
		return nil, code
	}
	if code := loadProgram(interp, filename, prog); code != 0 {
		return nil, code
	}
	for _, decl := range interp.Evals() {
		o := interp.RunEval(decl)
		reports = append(reports, evalReport{
			Name: o.Name, File: filepath.Base(filename), Passed: o.Passed,
			Failures: o.Failures, Runs: o.Runs, Passes: o.Passes,
		})
	}
	return reports, 0
}

func hasEvals(prog *parser.Program) bool {
	for _, stmt := range prog.Statements {
		if _, ok := stmt.(*parser.EvalDecl); ok {
			return true
		}
	}
	return false
}

func writeEvalJSON(path string, reports []evalReport) error {
	for i := range reports {
		if reports[i].Failures == nil {
			reports[i].Failures = []string{}
		}
	}
	raw, err := json.MarshalIndent(reports, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

type junitSuite struct {
	XMLName  xml.Name    `xml:"testsuite"`
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	ClassName string        `xml:"classname,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
}

func writeEvalJUnit(path string, reports []evalReport) error {
	suite := junitSuite{Name: "yoru-eval", Tests: len(reports)}
	for _, r := range reports {
		c := junitCase{Name: r.Name, ClassName: r.File}
		if !r.Passed {
			suite.Failures++
			c.Failure = &junitFailure{Message: strings.Join(r.Failures, "; ")}
		}
		suite.Cases = append(suite.Cases, c)
	}
	raw, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), append(raw, '\n')...), 0o644)
}
