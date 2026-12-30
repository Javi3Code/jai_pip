# e2e-results — PIP agentic-loop end-to-end result artifacts

Committed result artifacts of PIP's real agentic loop running end-to-end
over this repository. The harness itself is local-only scaffolding: it is
kept out of version control and never enters the repo — only its results
are committed here («necesitamos pruebas con PiP (gitignoradas, salvo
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
  invocation, per the hard-won lessons of the earlier manual runs);
- execution with `PIP_EXEC_SANDBOX=0` (the documented opt-out of the
  jai_sandbox MCP boundary; the guard verdict still precedes every
  command).

Each artifact records: the run status (pip exit code, pip status, report
status, loop `SESSION_COMPLETED` outcome), the per-step guard verdicts
(event, sequence, outcome, duration), the executed command lines with
their captured outputs, and the explicit latency numbers (S1 «super
agil»: harness-measured wall clock per task, the loop's own duration,
per-step and guard durations — measured, never implied).

**Git snapshots:** the artifacts whose task is a git working-tree
command (`git status --short`, `git diff --stat`) carry
`"git_snapshot": "post-run"`. After the pip process exits, the harness
re-runs the git command in the repository and records that post-run
output in the artifact, so the snapshot reflects the working tree after
the run rather than the transient tree at the loop's capture time
(review finding R2-002, capture branch). The snapshot still includes
the harness's own artifact churn (the previous artifacts deleted, the
new ones untracked, `summary.json` not yet written at capture time), so
it is the honest post-run working tree — not the final committed state
either. When the post-run re-run fails, the artifact keeps the mid-run
capture and the `"mid-run"` annotation honestly; the harness never
fabricates a snapshot. Guard verdicts, sequence numbers, exit semantics
and latency numbers stay exactly as the run recorded them — only the
recorded git outputs are replaced.

**Portability of recorded paths:** the committed artifacts never carry
machine-local absolute paths, so a clean remote checkout records no local
machine detail:

- `events_file` records a portable reference to the local harness event
  log: the log's name inside the harness's own local-only run scratch,
  which never enters the repo. When a custom run directory places the log
  outside the repo, only its filename is recorded.
- `wiring.faust_bin` (and the summary's `faust_bin`) record a portable
  identifier of the jai_faust binary: its basename (e.g. `jai_faust`), or
  its repo-relative path when the binary lives inside the repo — never an
  absolute machine path. The harness still resolves and executes with the
  real path internally; only the recorded field is portable. The record
  proves the binary's name, not its machine location or version: no
  version string is claimed from the artifact itself.
- the summary's `repo` records `.`: the harness runs every task with the
  repo root as its working root by default, so the working root is the
  honest portable form of the repo identity.

The validator checks artifact content (status, guard precedence, expected
commands, latency, model identity, gofmt cleanliness, summary schema); it
never required absolute paths, so these portable records stay green.

`summary.json` carries the per-task outcomes and the total wall clock
across all tasks. `validation.txt` is the validator verdict over the
committed artifacts (see below).

## Voice live artifact

`voice-live.json` (schema `pip-voice-live/v1`) is a separate record, not a
harness run artifact: it records the real local-model voice round-trip
verification observed on 2026-12-28 against the local omlx server
(http://127.0.0.1:8082) — the serve bridge's frozen STT/TTS models
(`parakeet-tdt-0.6b-v3` / `Qwen3-TTS-12Hz-0.6B-Base-8bit`), the opt-in live
test `TestLiveAudioRoundTrip` (`internal/serve/audio_live_test.go`,
`PIP_AUDIO_LIVE=1`), the cold/warm observed durations and wav byte counts,
and the two observed transcripts verbatim (real-model transcription varies
across runs and versions, so the test asserts shape, not exact text). No
audio bytes are tracked — only durations, sizes and text. Regenerate by
running the live test against a reachable omlx server and recording the
observed numbers honestly:
`PIP_AUDIO_LIVE=1 go test -count=1 -run TestLiveAudioRoundTrip ./internal/serve/`.
The validator below checks `run-*.json` and `summary.json` only (other files
are skipped), so `voice-live.json` is never part of its tally — it stands as
its own record of this one verification.

## The validator

The harness's `pip-e2e-validate` command (local-only, never tracked) reads
each artifact and checks: run status ok; a guard verdict precedes every
executed command (same command line, allow outcome, sequence number before
the execution); the expected commands executed (and nothing outside the
expected set); latency recorded; the model that served the run is
recorded in every task artifact and checked present and non-empty
(`wiring.model` — captured from the provider reply envelope, never guessed;
an absent model is an honest failure, never a fake value), with a
run-level consistency annotation when the task artifacts disagree about
the model; and for the gofmt task, the recorded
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

The validator logic is unit-tested in the local harness (`validate_test.go`,
`filter_test.go`) and the post-run git snapshot capture in the harness
runner's `main_test.go` (run `go test ./...` inside the harness directory).

## How to regenerate

Prerequisites on the machine:

1. The Go toolchain (this repo builds with it).
2. `omlx-client` on PATH and the omlx server reachable at
   http://127.0.0.1:8082 (the provider transport pre-flight fails
   honestly otherwise — the harness never stubs the transport).
3. A `jai_faust` binary. Resolution is the same surface `cmd/pip` uses:
   `-faust-bin`, then env `PIP_FAUST_BIN`, then PATH. **Finding:** the
   binary is not on PATH on this machine; the earlier manual runs
   resolved it by building the binary from a jai_faust tag in an isolated
   location and exporting
   `PIP_FAUST_BIN`. The committed run used jai_faust v2.1.2 built that
   way:
   `git -C <jai_faust repo> archive v2.1.2 | tar -x -C <tmpdir>` then
   `go build -o <tmpdir>/jai_faust ./cmd/jai_faust` inside it, then
   `export PIP_FAUST_BIN=<tmpdir>/jai_faust`. The harness never builds
   or downloads the binary itself.

Regenerate from your local (untracked) harness checkout; the harness
writes its artifacts into this directory:

```sh
PIP_FAUST_BIN=<path to jai_faust> go run ./cmd/pip-e2e-run   # runs the loop, writes the artifacts here
go run ./cmd/pip-e2e-validate | tee <repo>/e2e-results/validation.txt
```

The harness owns `run-*.json` and `summary.json` in this directory:
regeneration replaces them (this README is left untouched). Latency
numbers depend on cache warmth: a cold run (first `go build`/`go test`
of the session, cold omlx model) takes tens of seconds per task — keep
that in mind when comparing runs. The committed run (stamp
20261228T175808Z) ran against the live local omlx Qwen 4 with the pinned
jai_faust v2.1.5: 15.84s total across 6 tasks (build 1.72s,
lint 0.988s, test 10.62s, x-git-diff 840ms, x-git-status 836ms,
x-gofmt 845ms), every task ok, validate 7 passed 0 failed, with the model
qwen4 recorded on every artifact, the post-run git snapshot on the two
git tasks, and no absolute machine path in any tracked artifact.

## Task set

The six commands declared in `jai_faust.yml` (resolved through the
contract at run time, never hardcoded): `go build ./...`,
`go test ./... -count=1`, `go vet ./...`, `gofmt -l .`,
`git status --short`, `git diff --stat`.