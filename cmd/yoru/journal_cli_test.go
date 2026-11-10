package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const randomProgram = `println(Crypto.random_hex(8))
println(Crypto.random_hex(8))
`

func TestCLI_Run_JournalThenReplay_ReproducesNondeterministicEffects(t *testing.T) {
	dir := t.TempDir()
	f := writeEvalFile(t, dir, "random.yr", randomProgram)
	journalPath := filepath.Join(dir, "run.journal")

	t.Setenv("YORU_JOURNAL", journalPath)
	first := runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, first.exitCode, "stderr: %s", first.stderr)

	t.Setenv("YORU_JOURNAL", "")
	t.Setenv("YORU_REPLAY", journalPath)
	second := runYoru(t, []string{"run", f}, "")
	require.Equal(t, 0, second.exitCode, "stderr: %s", second.stderr)

	assert.Equal(t, first.stdout, second.stdout, "random values come back from the journal")
	assert.Len(t, strings.Fields(first.stdout), 2)
}

func TestCLI_Run_BothJournalVariables_IsAnError(t *testing.T) {
	dir := t.TempDir()
	f := writeEvalFile(t, dir, "random.yr", randomProgram)
	t.Setenv("YORU_JOURNAL", filepath.Join(dir, "a"))
	t.Setenv("YORU_REPLAY", filepath.Join(dir, "b"))

	r := runYoru(t, []string{"run", f}, "")

	assert.Equal(t, 1, r.exitCode)
	assert.Contains(t, r.stderr, "yoru: set YORU_JOURNAL or YORU_REPLAY, not both")
}

func TestCLI_Journal_VerifyAndShow(t *testing.T) {
	dir := t.TempDir()
	f := writeEvalFile(t, dir, "random.yr", randomProgram)
	journalPath := filepath.Join(dir, "run.journal")
	t.Setenv("YORU_JOURNAL", journalPath)
	require.Equal(t, 0, runYoru(t, []string{"run", f}, "").exitCode)
	t.Setenv("YORU_JOURNAL", "")

	verify := runYoru(t, []string{"journal", "verify", journalPath}, "")
	assert.Equal(t, 0, verify.exitCode, "stderr: %s", verify.stderr)
	assert.Equal(t, "journal "+journalPath+": 2 entries, chain intact\n", verify.stdout)

	show := runYoru(t, []string{"journal", "show", journalPath}, "")
	lines := strings.Split(strings.TrimSpace(show.stdout), "\n")
	require.Len(t, lines, 2)
	assert.Equal(t, "seq=0 key=main#1 effect Crypto.random_hex", lines[0])
	assert.Equal(t, "seq=1 key=main#2 effect Crypto.random_hex", lines[1])
}

func TestCLI_Build_CLITarget_JournalThenReplay(t *testing.T) {
	binPath := buildBinaryForAudit(t, "cli", randomProgram)
	journalPath := filepath.Join(t.TempDir(), "bin.journal")

	first := runBinaryWithEnv(t, binPath, map[string]string{"YORU_JOURNAL": journalPath})
	second := runBinaryWithEnv(t, binPath, map[string]string{"YORU_REPLAY": journalPath})

	assert.Equal(t, first, second, "a built binary replays its journal the same way yoru run does")
	assert.Len(t, strings.Fields(first), 2)
}

func TestCLI_Build_DoesNotExecuteTopLevelStatements(t *testing.T) {
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "app.yr")
	require.NoError(t, writeFileString(srcPath, "println(\"ran at build time\")\nprintln(Crypto.random_hex(4))\n"))
	binPath := filepath.Join(tmp, "app")

	r := runYoru(t, []string{"build", "--target", "cli", "--output", binPath, srcPath}, "")

	require.Equal(t, 0, r.exitCode, "stderr: %s", r.stderr)
	assert.NotContains(t, r.stdout+r.stderr, "ran at build time", "building must not run the program")
	assert.Contains(t, runBinaryWithEnv(t, binPath, nil), "ran at build time", "running the binary does")
}

func writeFileString(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}
