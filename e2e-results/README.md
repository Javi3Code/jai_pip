# e2e-results — PIP agentic-loop end-to-end result artifacts

Committed result artifacts of PIP's real agentic loop running end-to-end
over this repository (odd/tasks/pip-e2e-harness.md, S1/S3/S4/S5). The
harness itself is local-only scaffolding: it lives in the gitignored
`e2e/` directory and never enters the repo — only its results are
committed here (S3: «necesitamos pruebas con PiP (gitignoradas, salvo
resultados)»).

## What the artifacts are

Each `run-<UTC stamp>-<task>.json` is one machine-checkable result
artifact: one real `pip` loop run over one task. A task is one of the
repository's declared commands (resolved through `jai_faust show --json`,
the same read the production resolver uses), executed as a bare
command-line plan step by the real loop:

- real provider transport: the declared `jai_inference` connector over
  `omlx-client chat --envelope` against the local omlx server
  (http://127.0.0.1:8082);
- real faust guard gate: every command line passes
  `jai_faust guard --stage pre-tool` before execution (the harness runs
  the gate itself — plan steps are bare command lines, never a guard
  invocation, per the hard-won lessons in odd/tasks/pip-loop-e2e.md
  L5/L6);
- execution with `PIP_EXEC_SANDBOX=0` (the documented opt-out of the
  jai_sandbox MCP boundary; the guard verdict still precedes every
  command).

Each artifact records: the run status (pip exit code, pip status, report
status, loop `SESSION_COMPLETED` outcome), the per-step guard verdicts
(event, sequence, outcome, duration), the executed command lines with
their captured outputs, and the explicit latency numbers (S1 «super
agil»: harness-measured wall clock per task, the loop's own duration,
per-step and guard durations — measured, never implied).

**Mid-run git snapshots:** the artifacts whose task is a git
working-tree command (`git status --short`, `git diff --stat`) carry
`"git_snapshot": "mid-run"`. Their recorded outputs capture the
transient working tree at capture time — including this directory's own
churn from the run (the previous artifacts deleted, the new ones
untracked, `summary.json` not yet written) — and must not be read as
the final committed state.

`summary.json` carries the per-task outcomes and the total wall clock
across all tasks. `validation.txt` is the validator verdict over the
committed artifacts (see below).

## The validator

`e2e/cmd/pip-e2e-validate` (gitignored harness) reads each artifact and
checks: run status ok; a guard verdict precedes every executed command
(same command line, allow outcome, sequence number before the
execution); the expected commands executed (and nothing outside the
expected set); latency recorded; and for the gofmt task, the recorded
`gofmt -l` output is empty — the command ran AND the check is clean
(exit status alone is not a clean verdict, since `gofmt -l` exits 0
while listing unformatted files). A directory's `summary.json` is
checked separately for its schema id (`pip-e2e/v2-summary`). The id
marks the artifact family's evolution in commit b6f4565: the artifacts
gained the `git_snapshot` field and the validator gained the gofmt-clean
and summary-schema checks. (The separated ISO 8601 `timestamp_utc` form
was a separate earlier fix — commit 179fda0 — and the v1-summary
artifacts already carry it.) It prints PASS/FAIL per task and per
summary-schema check, and a closing tally that counts every visible
verdict (task artifacts + summary schema checks), and exits non-zero on
any FAIL. The committed `validation.txt` is its output over these
artifacts: 7 checks passed (6 task artifacts + 1 summary schema check),
0 failed.

The validator logic is unit-tested in the harness (`e2e/validate_test.go`,
`e2e/filter_test.go`; run `go test ./...` inside `e2e/`).

## How to regenerate

Prerequisites on the machine:

1. The Go toolchain (this repo builds with it).
2. `omlx-client` on PATH and the omlx server reachable at
   http://127.0.0.1:8082 (the provider transport pre-flight fails
   honestly otherwise — the harness never stubs the transport).
3. A `jai_faust` binary. Resolution is the same surface `cmd/pip` uses:
   `-faust-bin`, then env `PIP_FAUST_BIN`, then PATH. **Finding:** the
   binary is not on PATH on this machine; prior manual e2e runs
   (odd/tasks/pip-loop-e2e.md L2) resolved it by building the binary
   from a jai_faust tag in an isolated location and exporting
   `PIP_FAUST_BIN`. The committed run used jai_faust v2.1.2 built that
   way:
   `git -C <jai_faust repo> archive v2.1.2 | tar -x -C <tmpdir>` then
   `go build -o <tmpdir>/jai_faust ./cmd/jai_faust` inside it, then
   `export PIP_FAUST_BIN=<tmpdir>/jai_faust`. The harness never builds
   or downloads the binary itself.

Regenerate (from the repo root):

```sh
cd e2e
PIP_FAUST_BIN=<path to jai_faust> go run ./cmd/pip-e2e-run   # runs the loop, writes the artifacts here
go run ./cmd/pip-e2e-validate | tee ../e2e-results/validation.txt
```

The harness owns `run-*.json` and `summary.json` in this directory:
regeneration replaces them (this README is left untouched). Latency
numbers depend on cache warmth: a cold run (first `go build`/`go test`
of the session, cold omlx model) takes tens of seconds per task. The
committed run's `test` task ran against a cold build/test cache
(44.75s of the 51.20s total); the remaining tasks were warm (total
51.20s across 6 tasks).

## Task set

The six commands declared in `jai_faust.yml` (resolved through the
contract at run time, never hardcoded): `go build ./...`,
`go test ./... -count=1`, `go vet ./...`, `gofmt -l .`,
`git status --short`, `git diff --stat`.