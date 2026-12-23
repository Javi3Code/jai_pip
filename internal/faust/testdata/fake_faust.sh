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
# The script records, per invocation:
#   calls.log — one line per call: the argv, space-joined
#   pwd.log   — one line per call: the working directory the call ran in
#   guard.stdin — the exact stdin bytes the guard call received
dir="${FAKE_FAUST_DIR:?FAKE_FAUST_DIR not set}"
printf '%s\n' "$*" >> "$dir/calls.log"
printf '%s\n' "$PWD" >> "$dir/pwd.log"
cmd="$1"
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
*)
	echo "fake faust: unknown command: $cmd" >&2
	exit 1
	;;
esac