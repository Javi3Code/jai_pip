# Version pinning and upgrade/readaptation policy

This document is tracked in the repo and is the single source of truth for
the version pins — the README "Built on" section and `internal/version`
point here. The durable mirrors are the **Built on** section of `README.md` and
the code-level pins — the constants in `internal/version` (`FaustVersion`,
`RhizomaVersion`, `IstariVersion`, `SandboxVersion`, `InferenceVersion`),
pinned by `internal/version/version_test.go`.

## Current pins

| Base | Pinned version | How PIP consumes it |
| --- | --- | --- |
| jai_faust | `v2.1.5` | separate binary; PIP reads the contract only through its public interfaces (`faust/v1` envelopes for `show`/`session`/`plan`/`validate`/`grant --propose`, exit codes 0-5, `guard --stage pre-tool --json` verdicts) |
| Rhizoma (jai_rizhoma) | `v2.5.0` | the memory adapter (`internal/memory`) consumes it through the public `rhiz` CLI (`rhiz search --query`, `rhiz context --query --max-tokens`), never its internal modules; Rhizoma is a Rust workspace (`rhizoma-cli` builds the `rhiz` binary) |
| jai_istari | `v1.4.0` | the trust adapter (`internal/trust`) consumes it through the public CLI (`python3 -m istari.saruman sbom` / `verify`), never its Python modules |
| jai_sandbox | commit `a723904` (pre-tag, no remote) | the isolated-exec consumption seam: at this commit jai_sandbox retired its MCP stdio surface (`cmd/jai-sandbox-mcp` deleted by user decision; only the `cmd/jai-sandbox` CLI remains); the adapter (`internal/sandboxmcp`) consumes the current CLI — one spawn per exec, `jai-sandbox exec [--timeout-ms N] -- <argv...>`, one JSON document on stdout, fail-closed exit mapping (exit 0 = success document `{exitCode,signal,stdout,stderr}`, a non-zero guest exit is data; exit 1 = denied verdict `{"isError":true,"denied"}`; exit 2 = usage error; everything else a named error, never a success); it never passes `--allow` or any egress policy (deny-by-default); binary resolution is Bin > `PIP_SANDBOX_BIN` > PATH `jai-sandbox`, the retired MCP names (`JAI_SANDBOX_MCP_BIN`/`jai_sandbox_mcp_server`/`jai-sandbox-mcp`) are deliberately not resolved, and an absent binary is a named `BinaryError` stating the retired seam and the owner action; the `PIP_EXEC_SANDBOX=0/off` opt-out and the guard-verdict-precedes-execution discipline are unchanged (the CLI seam landed in PIP commit `8156374`) |
| jai-inference (`omlx-client`) | `v0.4.0` | the provider adapter (`internal/provider`) consumes its public `omlx-client` CLI (`chat --envelope`, with `--system <system>` / `--model <id>` when declared, and `models --json` for the model catalogue); the STT/TTS/chat loopback forwarder default `127.0.0.1:8082` is `omlx-client serve`'s default port; `v0.4.0` is the latest release tag |

Verified (2026-12-23): jai_faust tag
`v1.7.1` (annotated tag → HEAD `b83205b`), Rhizoma tag `v0.7.0` (HEAD
`4a2854f` was 2 commits past the tag when the wave was recorded — the pin is
the tag; at verification time Rhizoma HEAD had advanced to `807ff0c`, 3
commits past the tag). Previous pins
were verified (2026-12-23): jai_faust tag
`v1.6.1` (HEAD `0c8a596`), Rhizoma tag `v0.6.7` (HEAD `4f59dc5`).

Verified (2026-12): jai_faust tag
`v1.8.0` (tag → HEAD `130e79f`), Rhizoma tag `v0.8.0` (tag → HEAD `c73fe52`).
The re-check checklist was executed against the real binaries built from
source at those tags (jai_faust `cmd/jai_faust` from a clean clone of the tag
commit; PIP at `123f79f`): the faust/v1 envelope holds on every contract read
(`validate --json`, `show --json`, `session --json`, `plan --json`,
`show --task --json`) — exactly one JSON document each, schema `faust/v1`,
every field PIP parses present, additive-only; exit codes 0/2/3/5 hold (0 ok,
2 invalid config, 3 not found, 5 guard deny / capability not granted); the
`guard --stage pre-tool` verdict shape is unchanged (stage/decision/violations/
limits/next/provenance; deny violations carry code/pattern/input/boundary/
rule/reason); `--profile` is additive and unused by PIP (base-manifest
behavior without it; profile failures reuse exit 2); end-to-end, one task
through the loop with the real binary as `-faust-bin`: a guard verdict
precedes every executed command line and a deny blocks execution (exit 2, the
command never runs). Rhizoma adapter surface: no adapter code exists in jai_pip
(the pin is documentation-only; go.mod has zero Rhizoma dependencies), so
there is no interface to re-verify in code; Rhizoma v0.8.0's delta (keyless
loopback inference, pinned preset) touches no PIP-consumed interface. No
readaptation points; the pins stand.

Verified (2026-12-24): jai_faust tag
`v1.9.0` (tag → HEAD `9edfbf5`, LTS consolidation), Rhizoma stays `v0.8.0`
(no tag beyond it; HEAD `0273009` is untagged refactor work). The re-check
checklist was executed against the real binary built from a clean clone at the
tag (jai_faust `cmd/jai_faust` at `9edfbf5`; PIP at the bump commit): the
faust/v1 envelope holds (`validate` exit 0, `jai_faust.yml: OK`; `show --json`
exit 0 with all sections); exit codes hold; `guard --stage pre-tool` verdict
shape unchanged — the six loop commands allow (exit 0) and the three deny
shapes deny (`deny_command` for `rm -rf`, `always_blocked` for `git push
--force` and `git reset --hard`); end-to-end, the six-command loop over
jai_pip with the real binary as `-faust-bin` reports `status: ok` exit 0 with
a guard verdict before every executed line. The v1.9.0 delta is additive
(root `SPEC.md`, v1.0–v1.8 compat fixtures, composition property tests) plus
defensive-copy fixes in manifest composition/agent-spec resolution (public
signatures, JSON output and fingerprint semantics unchanged) and one stale CLI
test token; no CLI surface, guard, exit-code or schema change; no
readaptation points; the pins stand.

Verified (2026-12-25): jai_istari tag
`v1.3.0` — pin added (jai_faust stays `v1.9.0`, Rhizoma stays `v0.8.0`).
What moved: the `IstariVersion` pin is added to `internal/version` with its
drift-test expectation and the README "Built on" row, in the same change.
Why: the trust adapter (`internal/trust`) consumes jai_istari through its
public CLI (`python3 -m istari.saruman sbom <dir> --out <manifest>` /
`verify <dir> --manifest <manifest>`, PYTHONPATH from `PIP_ISTARI_ROOT`),
never its Python modules; the pin records the version that consumption
surface was verified against. Verification: the consumption surface was
verified against v1.3.0's documented CLI — the `sbom` / `verify` commands and
the `istari.saruman.sbom/v1` manifest schema the adapter parses. No binary
re-check was performed and none is possible: jai_istari is a stdlib-only
Python package with no binary — its CLI is the module entry point
(`python3 -m istari.saruman`). The pin is a deliberate request per the rule
above; the re-check surface for this pin is the CLI contract itself.

Verified (2026-12-25): jai_faust `v2.1.2` (tag → `a96bcfda`), Rhizoma
`v0.9.0` (tag → `b50a565`), jai-inference `v0.4.0` (tag → `84712bd`),
jai_sandbox commit `6dc57e0` (pre-tag, no tags in the repo), jai_istari
stays `v1.3.0`. This is the dependency-sync wave: every dependency PIP
consumes is pinned to its current local release and the consumed contracts
were re-verified against the pinned local code. The wave's landed change is
repo-checkable: commit `6e40037` moves the pin constants in
`internal/version/version.go`, their drift test in
`internal/version/version_test.go`, the README "Built on" rows and this
record together (`git show 6e40037`); the pin values in the table above
mirror those constants. The wave's own tracking note lives under `odd/`,
which is local-only and gitignored per the repo convention, so it is not
checkable from the repo — the commit and this record are the checkable
anchors, and no evidence claim here cites a machine-local path.

- jai_faust v2.1.2: the re-check checklist was executed against the real
  binary built from the tag tree (`git archive v2.1.2` into a temp dir,
  `go build ./cmd/jai_faust`) and run against the jai_pip repo with
  `FAUST_STATE_DIR` redirected to the temp dir: `show --json`,
  `session --json`, `plan --json`, `show --task "build" --json` and
  `validate --manifest jai_faust.yml --json` each exit 0 with exactly one
  faust/v1 envelope carrying every member PIP parses (`schema`, `command`,
  `ok`, `data`, `warnings`, `error`, `meta`, `next`); `guard --stage
  pre-tool --json` serves the unchanged verdict shape (`stage`/
  `decision`/`violations`/`limits`/`provenance`; violations carry
  `code`/`pattern`/`input`/`boundary`/`rule`/`reason`) — allow (exit 0,
  `ok=true`) and deny (`rm -rf`, exit 5, `ok=false`, error
  `guard_violations`); exit codes hold live: 0 (reads), 1 (usage), 2
  (`validate` on an invalid manifest, with the `error.violations` wire
  shape), 3 (`show` in a repo without a manifest; `grant --propose` of an
  undeclared id), 5 (guard deny); exit 4 (`external_failure`) is verified
  at the source level (SPEC §4.4 registry; producers in
  `internal/cli/acp_cmd.go` and `internal/cli/audit_show.go`) — no safe
  live trigger without spawning an external tool. The v2.1.2 delta on the
  consumed surfaces is additive only: guard verdicts gained `data.next`
  (omitempty remediation text) and `data.would_deny` (omitempty
  observe-mode annotation) — PIP's `GuardVerdict` ignores unknown members
  and fails closed on an observe-mode annotated verdict, so no
  readaptation was needed. `grant --propose <declared-id>` exits 0 and
  writes the proposal under `FAUST_STATE_DIR` (propose-only preserved);
  grantable capability ids are the manifest's declared capabilities
  (e.g. `agents/pip`, `checks/declared`), matching the config flow's
  declaration source. No drift; the pin moves.
- Rhizoma v0.9.0: verified against the tag tree (`src/rhizoma_cli.py` at
  v0.9.0): the `search` and `context` subcommands exist with exactly the
  flags PIP's adapter invokes (`search --query`, `context --query
  --max-tokens <n>` with `--max-tokens` a required integer), every command
  prints one stable JSON document on stdout, and the exit codes are 0
  (success) / 1 (runtime or validation error) / 2 (usage). A live read-only
  run of the locally installed `rhiz` (the repo's own launcher) confirmed
  the served shapes: `rhiz search --query ...` → one JSON results document
  (exit 0); `rhiz context --query ... --max-tokens ...` → the bundle
  document `{text, items, dropped, tokens_used, max_tokens}` (exit 0).
  PIP's adapter returns the document verbatim and checks only exit code +
  non-empty stdout, so no field-level contract exists to drift; no
  readaptation was needed. Note: jai_rizhoma HEAD (`feat/rhizoma-2`) is a
  Rust CLI rewrite ahead of the tag — the pin is the v0.9.0 tag tree, not
  HEAD; moving to the rewrite is a future deliberate request with its own
  re-check.
- jai-inference v0.4.0: verified against the tag tree
  (`providers/omlx/src/`): the `chat` subcommand accepts `--envelope`
  (`src/chat.rs`: the flag parses and the run prints one JSON object
  `{model, text, usage}` — implying `--no-stream`), exactly what
  `internal/provider/jai_inference.go` invokes and parses; `serve`'s
  default port is 8082 (`src/serve/server.rs` usage line, `src/config.rs`
  `serve_defaults_to_8082` test), the loopback forwarder STT/TTS/chat
  target. No drift; no adapter change. (HEAD `feat/audit-hardening-wave`
  is ahead of the tag; the pin is the v0.4.0 tag tree.)
- jai_sandbox `6dc57e0`: verified against the commit tree: the MCP server
  is `cmd/jai-sandbox-mcp` (built binary `jai-sandbox-mcp`), the protocol
  version is `2025-06-18` (`internal/mcp/mcp.go` `ProtocolVersion`), and
  `sandbox_exec` takes `{command: [string] (required), allow: [string],
  timeoutMs?, image?, secrets?, snapshot?}` and returns the success result
  `{exitCode, signal, stdout, stderr}` or the deny result
  `{isError: true, denied}` — exactly the shapes `internal/sandboxmcp`
  sends and maps fail-closed. Recorded for the next wave (S2): the server
  binary name is `jai-sandbox-mcp` (hyphenated), while `internal/sandboxmcp`
  resolves PATH as `jai_sandbox_mcp_server` (underscored) — a binary-name
  alignment item, deliberately not changed here.
- jai_istari stays `v1.3.0`: the latest tag equals the pin, and the
  `saruman sbom|verify` CLI is unchanged since v1.3.0 (HEAD `a9145dd` on
  `main` is ahead with blue-wizard/radagast work; the only
  `istari/saruman` diff is a `capabilities.md` doc edit). No
  readaptation; the pin stands.

Verified (2026-12-26): Rhizoma `v2.1.0` (tag → `58287d1`) — the pin moves
from `v0.9.0` to the installed Rust release. jai_faust stays
`v2.1.2`, jai_istari stays `v1.3.0`, jai_sandbox stays `6dc57e0`,
jai-inference stays `v0.4.0`.

- Rhizoma v2.1.0: the pin is the jai_rizhoma tag `v2.1.0` (commit
  `58287d1`, a Rust workspace; `rhizoma-cli` builds the `rhiz` binary).
  The `rhiz` binary itself is installed separately by the user — it is not
  built from this repo and go.mod has zero Rhizoma dependencies — so the
  record below is what was observed on this machine against that installed
  binary; it cites no machine-local paths and no gitignored task notes — the
  one citation to a source path outside this repo (`rhizoma-cli/src/parser.rs`)
  is the dependency's own source at the pinned tag (`v2.1.0` = `58287d1`),
  intentional and checkable against that tag — and the observed
  envelope is executable-pinned in-repo (see below). The consumption
  contract is unchanged: the verbs PIP invokes exist with exactly the flags
  PIP's adapter uses (`search --query`, `context --query --max-tokens <n>`),
  each emits one JSON document on stdout, and the exit codes are 0
  (success) / 1 (runtime or validation error) / 2 (usage) — the CLI's own
  epilog states the same contract (`rhizoma-cli/src/parser.rs`: "one JSON
  document on stdout, exit codes 0/1/2"). Observed read-only probes
  (2026-12-26, installed binary resolved from PATH):
  - `rhiz doctor` → exit 0, one JSON document with `ok: true` and
    top-level members `command`, `embed`, `provider`, `rerank`,
    `local_store`, `local_only_guard`, `local_only_protected_by`,
    `settings_local_only`, `issues`.
  - `rhiz search --query "pip agent"` → exit 0, one JSON document;
    top-level members `abstain_reason`, `abstained`, `degraded_reason`,
    `degraded_reasons`, `explanations`, `features`, `plan_trace`,
    `results` (each result carries `id`, `title`, `content`, `tier`,
    `fusion_score` and the per-signal scores).
  - `rhiz context --query "pip agent" --max-tokens 500` → exit 0, the
    bundle document; top-level members `command`, `query`, `text`,
    `items`, `dropped`, `tokens_used`, `max_tokens`, `truncated`, `store`,
    `plan_id`, `semantic_provider` (the real CLI also emits
    `degraded_reason`/`degraded_reasons` on this document).
  - usage-error probes → exit 2: `rhiz --version` (not a verb), `rhiz
    search` without `--query`, unknown verb.
  Field-level drift only: the document envelopes gained members relative to
  the v0.9.0 shapes (`results[].score` → per-signal scores + `tier`;
  context gained `command`/`query`/`store`/`truncated` etc.) — PIP's adapter
  returns the document verbatim and checks only exit code + non-empty
  stdout, so no field-level contract exists to drift; no adapter code
  change. The observed envelope is executable-pinned in the repo:
  `internal/memory/rhizoma_test.go` carries the refreshed fixtures and
  `internal/memory/rhizoma_surface_test.go` parses them, asserting the
  members listed above — plus an opt-in live probe that re-runs the same
  assertions against the installed binary when it exists (`PIP_RHIZ_BIN` or
  PATH) — so envelope drift fails a test. Note: `rhiz context --max-tokens
  0` exits 0 on the real CLI; PIP still refuses a non-positive budget
  before invoking (its own stricter policy, unchanged). The honest-failure
  behavior (missing binary, non-zero exit, empty document, timeout) is
  unchanged and pinned by the memory tests.

Verified (2026-12-26): jai_faust `v2.1.5` (tag → `034d06d`), Rhizoma
`v2.5.0` (tag → `7f29107`), jai_istari `v1.4.0` (tag exists; the local
checkout is exactly the tag), jai_sandbox commit `a723904` (local HEAD,
pre-tag), jai-inference stays `v0.4.0` (still the latest release tag; the
local checkout carries untagged commits past it — the pin is the tag). This
is the local-install re-adaptation wave: every pin matches the sibling
version installed locally, and each consumption surface was re-verified
against it before the pin moved. The
re-check evidence below is repo-checkable: sibling tags/commits, commands
and exit codes — no machine-local or gitignored citations.

- jai_faust v2.1.5: the re-check checklist was executed against the
  installed binary on PATH and the tag tree. The installed binary reports
  `jai_faust --version` → `dev` (a dev build, not a tag build — recorded
  honestly); the local checkout is `v2.1.5-1-gaa522c4`, one docs commit past
  the tag. Live probes against the jai_pip repo: `validate --manifest
  jai_faust.yml --json` exit 0 with the faust/v1 envelope; `show --json`,
  `session --json`, `plan --json` each exit 0 with exactly one faust/v1
  document carrying the members PIP parses (`schema`, `command`, `ok`,
  `data`, `warnings`, `error`, `meta`, `next`); `guard --stage pre-tool` on
  stdin serves the unchanged verdict shape (`stage`/`decision`/
  `violations`/`limits`/`provenance`, allow exit 0 `ok=true`). Exit codes
  hold live: 0 (reads, guard allow), 1 (usage — too many arguments),
  2 (`validate` on an invalid manifest), 3 (`show` in a repo without a
  manifest). The deny verdict shape was verified at the source level at
  tag v2.1.5 (`internal/guard/guard.go`: violation members
  `code`/`pattern`/`input`/`boundary`/`rule`/`reason`; `always_blocked`
  tier in `internal/guard/always_blocked.go`) — the live deny probe was
  not run because the harness safety policy blocks the destructive command
  literals the deny corpus needs, even though guard only judges and never
  executes them. The v2.1.3–v2.1.5 delta on the consumed surfaces is
  additive or faust-side only: v2.1.3 lands the composition→profiles chain
  with `show`/`session --profile` faces PIP does not invoke (the envelope
  members are additive); v2.1.4 is a README stability-tier docs change;
  v2.1.5 moves the module path to `/v2` and commits `faust.lock` — both
  faust-side (Go semantic import versioning; the module path and the lock
  are not PIP consumption surfaces), a mechanical path move with no
  behavior, flag, exit code, fingerprint or schema change. No
  readaptation points; the pin moves.
- Rhizoma v2.5.0: the consumption contract is unchanged and was re-verified
  against the installed `rhiz` binary on PATH and the tag tree. `rhiz
  --help` states the same contract the v2.1.0 record pinned (one JSON
  document on stdout, exit codes 0/1/2). Live read-only probes: `rhiz
  search --query "pip agent"` exit 0 with the top-level members
  `abstain_reason`, `abstained`, `degraded_reason`, `degraded_reasons`,
  `explanations`, `features`, `plan_trace`, `results` (identical to the
  executable-pinned fixtures in `internal/memory`); `rhiz context --query
  "pip agent" --max-tokens 500` exit 0 with the bundle document
  (`command`, `query`, `text`, `items`, `dropped`, `tokens_used`,
  `max_tokens`, `truncated`, `store`, `plan_id`, `semantic_provider`,
  `degraded_reason`/`degraded_reasons`); usage error (`rhiz search` without
  `--query`) exit 2. The parser delta `v2.1.0..v2.5.0`
  (`rhizoma-cli/src/parser.rs`) leaves the exit-code epilogue byte-identical
  and adds only the usage-ledger subcommands (`usage` readout, query
  mining, compact, prune) — the `search`/`context` flags, envelopes and
  exit codes are untouched; the repo skill records the CLI JSON/exit
  contract as frozen. PIP's adapter returns the document verbatim and
  checks only exit code + non-empty stdout, so no field-level contract
  exists to drift; no readaptation was needed; the pin moves.
- jai_istari v1.4.0: the pin is the tag (the local checkout is exactly
  `v1.4.0`). The consumption surface was re-verified live from the repo
  source with the module entry point (`PYTHONPATH` at the jai_istari root):
  `python3 -m istari.saruman --help` exit 0 with the `sbom` / `verify`
  subcommands; a read-only round-trip over a temp tree — `sbom <dir> --out
  <manifest>` exit 0 emitting the manifest with schema
  `istari.saruman.sbom/v1`, then `verify <dir> --manifest <manifest>` exit
  0 (`verify ok`) — the exact surface `internal/trust` drives. The
  fail-closed discipline is visible too: `sbom` refuses to write the
  manifest inside the verified tree (exit 2, named). The `v1.3.0..v1.4.0`
  diff on `istari/saruman` is additive only — the `resolved-sbom`
  subcommand (`resolved_sbom.py`, operator-granted Syft grants) plus docs;
  `sbom.py` is untouched and the `sbom`/`verify` commands and the manifest
  schema the adapter parses are unchanged. No readaptation; the pin moves.
- jai_sandbox `a723904`: the re-check found the MCP stdio surface retired
  at this commit by user decision — the jai_sandbox README/ROADMAP record
  it («No quiero MCP, me gustaría que integraran los que nos usen por
  CLI»), `internal/mcp`, `cmd/jai-sandbox-mcp` and the MCP integration test
  were deleted (commit `35f75e6`), and `cmd/` holds only `jai-sandbox`. The
  pin moves to the locally installed/checked-out commit `a723904` (S2:
  pins match the local install), with the honest representation recorded
  here and in `internal/version`: the surface PIP's current `internal/
  sandboxmcp` adapter consumes (MCP over stdio, protocol `2025-06-18`,
  `sandbox_exec`) no longer exists at this commit, so the isolated-exec seam
  was adapted to the `jai-sandbox` CLI surface (PIP commit `8156374`,
  recorded in the Current pins row and the CLI re-check bullet below): the
  adapter (`internal/sandboxmcp`) invokes `jai-sandbox exec`, never the
  retired MCP names, and an absent binary fails honestly with a named
  error — never a fake success, never a silent unsandboxed fallback
  (`PIP_EXEC_SANDBOX=0` opt-out and the guard-gate discipline unchanged).
- jai-inference stays `v0.4.0`: `v0.4.0` is the latest release tag (the
  local checkout is untagged commits past it — the pin is the tag, per the
  rule). The consumed surface was spot-checked at the tag tree: `chat`
  carries `--envelope` (`providers/omlx/src/chat.rs`) and `serve` defaults
  to port 8082 (`providers/omlx/src/config.rs`, `serve_defaults_to_8082`).
  The `omlx-client` crate version (`omlx-client --version` prints `0.1.0`)
  is internal to the repo, not a pin surface. No drift; the pin stands.

## The rule: the pin is a deliberate request, never silent

A base-version pin changes only when a **future wave explicitly requests the
bump**. No wave, refactor, or dependency update may move a pin silently:

1. The request names the new version of the pinned base(s) (jai_faust,
   Rhizoma, jai_istari, jai_sandbox, jai-inference) and why.
2. The wave updates, in the same change: the constant in `internal/version`,
   the pin test's expected values (so the test fails first on drift), and the
   **Built on** section of `README.md`.
3. The re-check checklist below is executed and its results recorded before
   the wave closes.

If a base version moves upstream without a request, PIP stays on the pin;
the drift is reported, not absorbed.

## Re-check checklist when moving to a new base version

For each surface PIP consumes, re-verify against the new version before and
after the bump:

- **faust/v1 envelope shape** — every contract read (`show --json`,
  `session --json`, `plan --json`, `show --task`) still emits the faust/v1
  envelope PIP's harness parses. Any field added, renamed, removed, or
  restructured is a readaptation point.
- **Exit codes 0-5** — the full exit-code contract still holds for every
  command PIP invokes; PIP's handling of each code (success, not-found,
  invalid input, etc.) still matches the new version's behavior.
- **`guard --stage pre-tool` verdict shape** — the guard verdict PIP consumes
  as its decision gate (allow/deny and its payload) is unchanged. The guard
  is a decision gate, not a sandbox; PIP is the PEP, faust is the PDP. Any
  change to the verdict shape blocks execution semantics and must be
  readapted before the bump lands.
- **ACP/connector surface** — the declared provider connector seam (ACP and
  the default `jai_inference` wiring) still connects through the same
  interfaces; changing the connector must still change the provider without
  a code change in the loop.
- **Rhizoma adapter surface** — the memory adapter (`internal/memory`)
  consumes Rhizoma through its public `rhiz` CLI (`rhiz search --query <q>`
  and `rhiz context --query <q> --max-tokens <n>`, each emitting one stable
  JSON document on stdout with exit codes 0/1/2). This bullet applies to
  that adapter: its contract with Rhizoma must still match; any interface
  change in the new Rhizoma version is readapted in the adapter, never
  leaked into the loop (the pin itself remains a deliberate request per the
  rule above).
- **Istari CLI surface** — the trust adapter (`internal/trust`) consumes
  jai_istari through its public CLI (`python3 -m istari.saruman sbom <dir>
  --out <manifest>` and `verify <dir> --manifest <manifest>`, PYTHONPATH
  from `PIP_ISTARI_ROOT`). jai_istari is a stdlib-only Python package with
  no binary — there is no binary to re-check against: this bullet is
  re-verified against a real source checkout of the pinned version, running
  the module entry point itself. The `sbom` / `verify` commands and the
  `istari.saruman.sbom/v1` manifest schema the adapter parses must still
  match; any interface change in the new jai_istari version is readapted in
  the adapter, never leaked into the loop (the pin itself remains a
  deliberate request per the rule above).
- **jai-inference CLI surface** — the provider adapter
  (`internal/provider`) consumes jai-inference through its public
  `omlx-client` CLI: `chat --envelope <prompt>` (plus `--system <system>` and
  `--model <id>` when declared) emitting one `{model, text, usage}` JSON
  object (implying `--no-stream`), exit 0 on success and 1 on any error,
  `models --json` printing the model array the model selector projects, and
  the loopback forwarder default `127.0.0.1:8082` being `omlx-client serve`'s
  default port (the STT/TTS upstreams in `internal/serve`). Any change to the
  flag set, the envelope shape, the catalogue document or the default port is
  readapted in the adapter, never leaked into the loop.
- **jai_sandbox CLI surface** — the sandbox adapter
  (`internal/sandboxmcp`) consumes the `jai-sandbox` CLI jai_sandbox builds
  (`cmd/jai-sandbox`): one spawn per exec,
  `jai-sandbox exec [--timeout-ms N] -- <argv...>`, one JSON document on
  stdout, and the fail-closed exit mapping (exit 0 = success document
  `{exitCode, signal, stdout, stderr}` — a non-zero guest exit is data;
  exit 1 = denied verdict `{"isError": true, "denied"}`; exit 2 = usage
  error; everything else an error, never a success). The client never
  passes `--allow` or any egress policy: the egress policy is derived
  server-side and an empty allow list means no egress at all
  (deny-by-default). Binary resolution is Bin > `PIP_SANDBOX_BIN` > PATH
  `jai-sandbox`; the retired MCP resolution surfaces (`JAI_SANDBOX_MCP_BIN`,
  `jai_sandbox_mcp_server`, `jai-sandbox-mcp`) are deliberately not
  consulted, and an absent binary is a named `*BinaryError`. Any change to
  the CLI contract, the exit mapping or the result shape is readapted in
  the adapter, never leaked into the loop. jai_sandbox is pre-tag (no tags,
  no remote): its pin is a commit sha, and the re-check is against that
  commit's tree.

## Readaptation procedure

1. Build the new jai_faust from source (it is a Go module, `cmd/jai_faust`;
   it is not expected on PATH) and the target Rhizoma version; for the
   other pins, check out the pinned ref of the sibling repo (tag or commit)
   and build/inspect its consumption surface from that tree — never from a
   branch HEAD that moved past the pin.
2. Bump the pins per the rule above (test first: watch the pin test fail on
   the old values, then update).
3. Walk the re-check checklist; fix every readaptation point in the harness,
   the guard gate, the connector seam, or the Rhizoma adapter.
4. Re-run the end-to-end verification against the real `jai_faust` binary on
   the fixture repo: one task through the loop with a
   guard verdict before every executed command.
5. Record the outcome in the wave that requested the bump.

## Out of scope

- Forking, patching, or vendoring jai_faust, Rhizoma, jai_istari,
  jai_sandbox or jai-inference into PIP: PIP is a consumer only.
- Bumping pins as a side effect of unrelated work.