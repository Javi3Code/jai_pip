# Version pinning and upgrade/readaptation policy

This document is tracked in the repo and is the single source of truth for
the version pins (R2-MISSING-CONTEXT-POLICY: the README "Built on" section
and `internal/version` point here, so the policy must be reachable from the
repo). The durable mirrors are the **Built on** section of `README.md` and
the code-level pins — the constants in `internal/version` (`FaustVersion`,
`RhizomaVersion`), pinned by `internal/version/version_test.go`.

## Current pins

| Base | Pinned version | How PIP consumes it |
| --- | --- | --- |
| jai_faust | `v1.9.0` | separate binary; PIP reads the contract only through its public interfaces |
| Rhizoma | `v0.8.0` | pinned base; the memory adapter (`internal/memory`) consumes it through the public `rhiz` CLI (`rhiz search` / `rhiz context`) |

Verified in `odd/tasks/pip-base-versions.md` (2026-12-23): jai_faust tag
`v1.7.1` (annotated tag → HEAD `b83205b`), Rhizoma tag `v0.7.0` (HEAD
`4a2854f` was 2 commits past the tag when the wave was recorded — the pin is
the tag; at verification time Rhizoma HEAD had advanced to `807ff0c`, 3
commits past the tag). Previous pins
were verified in `odd/tasks/pip-core.md` Log L4 (2026-12-23): jai_faust tag
`v1.6.1` (HEAD `0c8a596`), Rhizoma tag `v0.6.7` (HEAD `4f59dc5`).

Verified in `odd/tasks/pip-version-bump-v18.md` (2026-12): jai_faust tag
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

Verified in `odd/tasks/pip-version-bump-v19.md` (2026-12-24): jai_faust tag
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

## The rule: the pin is a deliberate request, never silent

A base-version pin changes only when a **future wave explicitly requests the
bump**. No wave, refactor, or dependency update may move a pin silently:

1. The request names the new jai_faust and/or Rhizoma version and why.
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

## Readaptation procedure

1. Build the new jai_faust from source (it is a Go module, `cmd/jai_faust`;
   it is not expected on PATH) and the target Rhizoma version.
2. Bump the pins per the rule above (test first: watch the pin test fail on
   the old values, then update).
3. Walk the re-check checklist; fix every readaptation point in the harness,
   the guard gate, the connector seam, or the Rhizoma adapter.
4. Re-run the end-to-end verification against the real `jai_faust` binary on
   the fixture repo (the T5-style check): one task through the loop with a
   guard verdict before every executed command.
5. Record the outcome in the wave that requested the bump.

## Out of scope

- Forking, patching, or vendoring jai_faust or Rhizoma into PIP: PIP is a
  consumer only.
- Bumping pins as a side effect of unrelated work.