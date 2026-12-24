#!/bin/sh
# fake rhiz for PIP tests — emits a canned document and exit code for the
# `search`/`context` commands; never touches the real binary, the network
# or any machine state.
#
# Responses live in $FAKE_RHIZ_DIR:
#   search.out   — stdout of `rhiz search --query ...` (the one stable JSON
#                  document the public CLI emits)
#   search.exit  — process exit code (0 success, 1 runtime error, 2 usage
#                  per the rhiz contract)
#   search.err   — optional stderr content for the failure case
#   search.sleep — optional: sleep this many seconds before answering
#                  (cancellation/deadline tests)
#   context.out / context.exit / context.err / context.sleep — the same
#                  surface for `rhiz context --query ... --max-tokens ...`
# The script records, per invocation:
#   calls.log — one line per call: the argv, space-joined. Newlines inside
#               arguments are replaced with spaces, so the one-line-per-call
#               invariant holds even for multi-line queries.
dir="${FAKE_RHIZ_DIR:?FAKE_RHIZ_DIR not set}"
printf '%s' "$*" | tr '\n' ' ' >> "$dir/calls.log"
printf '\n' >> "$dir/calls.log"
cmd="$1"
if [ "$cmd" = "search" ] || [ "$cmd" = "context" ]; then
	if [ -f "$dir/$cmd.sleep" ]; then
		sleep "$(cat "$dir/$cmd.sleep")" </dev/null >/dev/null 2>&1
	fi
	if [ -f "$dir/$cmd.err" ]; then
		cat "$dir/$cmd.err" >&2
	fi
	cat "$dir/$cmd.out"
	exit "$(cat "$dir/$cmd.exit")"
fi
echo "fake rhiz: unknown command: $cmd" >&2
exit 1