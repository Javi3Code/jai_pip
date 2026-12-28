package main

// `pip config` subcommand tests (R4-propose-no-rollback at the CLI level):
// a failed validate iteration rolls back the manifest this run wrote, the
// failure stays honest, and the exit-code contract is unchanged (loop
// failure = exit 2).

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// TestRunConfigSubcommandLoopFailureRollsBack pins the CLI contract of the
// rollback rule: when the proposed manifest does not validate, `pip config`
// exits 2 (loop failure — unchanged), stderr names the violation and reports
// the rollback, and the repo is left with no manifest — the half-written
// state of the failed run is never stranded.
func TestRunConfigSubcommandLoopFailureRollsBack(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"unknown_section","message":"unknown section: frobnicator","field":""}]`,
	), 2)
	repo := t.TempDir()
	var out, errBuf bytes.Buffer
	code := run([]string{"config", "-repo", repo, "-faust-bin", f.Bin()}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure — the exit-code contract is unchanged; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "unknown_section") {
		t.Errorf("stderr does not name the violation:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "rolled back") {
		t.Errorf("stderr does not report the rollback honestly:\n%s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Errorf("the failed run stranded the manifest (stat err = %v); want it rolled back", err)
	}
}
