#!/bin/sh
# Hermetic fake jai_faust for the packaging isolation test (feature
# odd/tasks/pip-packaging.md T1, S3): like fake_faust.sh it emits canned
# faust/v1 documents from $FAKE_FAUST_DIR and records every call, but it
# uses SHELL BUILTINS ONLY — no external command — so it runs correctly
# with an empty PATH, which the hermetic packaging test gives the pip
# binary. Responses live in $FAKE_FAUST_DIR, same wire shape as
# fake_faust.sh:
#   show.out / show.exit        — `show --json`
#   session.out / session.exit  — `session --json`
#   plan.out / plan.exit        — `plan --json`
#   guard.out / guard.exit      — `guard --stage pre-tool --json`
# The script records, per invocation:
#   calls.log — one line per call: the argv, space-joined
#   pwd.log   — one line per call: the working directory the call ran in
#   guard.stdin — the exact stdin bytes the guard call received
dir="${FAKE_FAUST_DIR:?FAKE_FAUST_DIR not set}"
printf '%s\n' "$*" >> "$dir/calls.log"
printf '%s\n' "$PWD" >> "$dir/pwd.log"

# emit prints a file's contents using builtins only (no cat).
emit() {
	while IFS= read -r line || [ -n "$line" ]; do
		printf '%s\n' "$line"
	done < "$1"
}

cmd="$1"
case "$cmd" in
show)
	emit "$dir/show.out"
	IFS= read -r code < "$dir/show.exit"
	exit "$code"
	;;
session)
	emit "$dir/session.out"
	IFS= read -r code < "$dir/session.exit"
	exit "$code"
	;;
plan)
	emit "$dir/plan.out"
	IFS= read -r code < "$dir/plan.exit"
	exit "$code"
	;;
guard)
	IFS= read -r line
	printf '%s\n' "$line" > "$dir/guard.stdin"
	emit "$dir/guard.out"
	IFS= read -r code < "$dir/guard.exit"
	exit "$code"
	;;
*)
	printf 'fake faust (hermetic): unknown command: %s\n' "$cmd" >&2
	exit 1
	;;
esac