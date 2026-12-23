#!/bin/sh
# fake jai_faust for PIP tests — emits canned faust/v1 documents and exit
# codes; never touches the real binary, the network or any machine state.
#
# Responses live in $FAKE_FAUST_DIR (one file pair per command):
#   show.out / show.exit        — `show --json`
#   session.out / session.exit  — `session --json`
#   plan.out / plan.exit        — `plan --json`
#   show_task.out / show_task.exit — `show --task <s> --json`
#   guard.out / guard.exit      — `guard --stage pre-tool --json`
#   validate.out / validate.exit — `validate --manifest <p> --json`
#   grant.out / grant.exit      — `grant --propose <cap> ... --json`
# The validate and grant commands also support numbered response sequences:
#   validate.<n>.out / validate.<n>.exit — served on the n-th invocation
#   (0-based); invocations beyond the numbered ones serve the base pair. The
#   per-command call count persists in validate.count / grant.count. This is
#   how tests serve a failing response once and an accepting one after.
# The script records, per invocation:
#   calls.log — one line per call: the argv, space-joined
#   pwd.log   — one line per call: the working directory the call ran in
#   guard.stdin — the exact stdin bytes the guard call received
dir="${FAKE_FAUST_DIR:?FAKE_FAUST_DIR not set}"
printf '%s\n' "$*" >> "$dir/calls.log"
printf '%s\n' "$PWD" >> "$dir/pwd.log"
cmd="$1"
# serve_seq serves the numbered response <prefix>.<n>.{out,exit} for the n-th
# invocation (0-based); invocations beyond the numbered responses serve the
# base <prefix>.{out,exit}. The counter persists in <prefix>.count.
serve_seq() {
	prefix="$1"
	n=0
	if [ -f "$prefix.count" ]; then n=$(cat "$prefix.count"); fi
	printf '%s\n' "$((n+1))" > "$prefix.count"
	if [ -f "$prefix.$n.out" ]; then
		cat "$prefix.$n.out"
		exit "$(cat "$prefix.$n.exit")"
	fi
	cat "$prefix.out"
	exit "$(cat "$prefix.exit")"
}
if [ "$cmd" = "show" ] && [ "$2" = "--task" ]; then
	cat "$dir/show_task.out"
	exit "$(cat "$dir/show_task.exit")"
fi
case "$cmd" in
show)
	cat "$dir/show.out"
	exit "$(cat "$dir/show.exit")"
	;;
session)
	cat "$dir/session.out"
	exit "$(cat "$dir/session.exit")"
	;;
plan)
	cat "$dir/plan.out"
	exit "$(cat "$dir/plan.exit")"
	;;
guard)
	cat >"$dir/guard.stdin"
	cat "$dir/guard.out"
	exit "$(cat "$dir/guard.exit")"
	;;
validate)
	serve_seq "$dir/validate"
	;;
grant)
	serve_seq "$dir/grant"
	;;
*)
	echo "fake faust: unknown command: $cmd" >&2
	exit 1
	;;
esac