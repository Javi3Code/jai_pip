# internal/agent — the mini loop

The provider-agnostic mini loop: receive a prompt, resolve the working
repo's contract, retrieve memory, plan, act, report. One loop
implementation (`runLoop`, `resumeLoop`) serves every wiring; the wavings
are seams, never duplicated loops.

## Seams

- **ContractResolver** (`Resolve(ctx, repoPath) (Contract, error)`): how the
  repo's contract is resolved. `StubResolver` reads `TASK.md` (tests and
  determinism); `FaustResolver` resolves through jai_faust's public
  interfaces (production).
- **Provider** (`Name` / `Plan` / `Act`): how work is planned and acted on.
  The loop calls only this interface and never references a concrete
  provider. `StubProvider` is the deterministic stand-in; the declared
  connectors (`internal/provider`) fill the role in production.
- **MemorySink** (optional `SetMemoryContext(memoryContext string)`): the
  loop's memory-context capability (S3). A provider that consumes the
  retrieved memory context implements it; the loop hands the bundle through
  it before the first model call. A provider without the capability receives
  no memory context and builds byte-identical prompts.
- **memory.Adapter** (nil = not resolved): how the loop reaches a memory
  backend (`internal/memory`). The loop speaks only the interface, never a
  backend.
- **Executor** (gated wiring, `faust.go`): how command lines execute —
  every line passes the faust guard gate first (`GatedExecutor`), then the
  inner executor (the jai_sandbox MCP boundary by default, the local shell
  on explicit opt-out).

## Loop order

`SESSION_STARTED` → resolve contract → `CONTEXT_RESOLVED` → memory
retrieval → `MEMORY_RETRIEVED` → plan → `PLAN_CREATED` → per step:
`TOOL_PROPOSED` → (guard verdict on the gated path: `GUARD_ALLOWED` /
`GUARD_DENIED`) → execute → `TOOL_EXECUTED` → `RESULT_VERIFIED` →
`SESSION_COMPLETED`. The resumed loop mirrors it (the plan is rehydrated,
never re-planned).

## Memory retrieval (S3)

When the memory adapter resolves (the declared `PIP_MEMORY_ADAPTER` /
`ResolveSet` rules), the loop retrieves the memory context bundle through
`memory.Adapter.Context(ctx, query, MemoryMaxTokens)` before the first
model call — the user's (or the record's) request as the query, the
documented `MemoryMaxTokens` (2048) budget — and hands it to a provider
that consumes it (`MemorySink`). Retrieval is best-effort and reported
honestly in the event stream:

- `MEMORY_RETRIEVED` outcome `ok` with the retrieved size when retrieval
  succeeds;
- outcome `error` with the failure detail when the adapter fails — the loop
  continues; an adapter error is never reported as an empty `ok` and never
  fails the run;
- outcome `skipped` with retrieved 0 only when memory is not resolved
  (nil adapter).

Every run — fresh and resumed — sets the provider's memory context to its
own retrieval result, the empty string included: a provider instance reused
across runs never carries a previous run's context.

A provider without `MemorySink` (or an unresolved memory role) builds
prompts byte-identical to a run without memory retrieval.

## Honesty and neutrality

- Event emission is behavior-neutral: a nil emitter is silent, a broken
  sink is counted and ignored; no event failure changes a loop decision or
  fails a run.
- Durable session persistence is behavior-neutral the same way: a nil store
  is a no-op (default off), records are written at step boundaries so a
  cancelled or crashed run leaves a resumable record, and completed steps
  are never discarded on failure.
- Cancellation surfaces as the named `ErrCancelled` through the failure
  paths — a cancelled run never reports success.