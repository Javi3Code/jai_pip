#!/bin/sh
# fake omlx-client for PIP tests — emits a canned chat envelope and exit
# code; never touches the real binary, the network or any machine state.
#
# Responses live in $FAKE_OMLX_DIR:
#   chat.out   — stdout of `chat --envelope ...` (one {model,text,usage} object)
#   chat.exit  — process exit code (0 success, 1 error per the omlx-client contract)
#   chat.err   — optional stderr content for the failure case
#   chat.sleep — optional: sleep this many seconds before answering
#                (cancellation/deadline tests)
#   chat.seq.N — optional numbered replies: the N-th chat invocation answers
#                with chat.seq.N; invocations beyond the last numbered reply
#                repeat the last one. The conversational turn calls the
#                transport once per step (proposal, observation, answer), so
#                a test scripts each step's reply. Without any chat.seq.* file
#                the single chat.out reply answers every invocation — the
#                historical behavior, unchanged.
#   chat.fail_after — optional: invocations beyond this number fail with a
#                connection refused (exit 1) — a transport failure mid-
#                conversation (the resume tests script a failed, resumable
#                record this way; raising the file lifts the failure).
# The script records, per invocation:
#   calls.log — one line per call: the argv, space-joined. Newlines inside
#               arguments are replaced with spaces, so the one-line-per-call
#               invariant holds even for the multi-line chat prompt.
dir="${FAKE_OMLX_DIR:?FAKE_OMLX_DIR not set}"
printf '%s' "$*" | tr '\n' ' ' >> "$dir/calls.log"
printf '\n' >> "$dir/calls.log"
cmd="$1"
if [ "$cmd" = "models" ]; then
	# Canned `models --json` catalogue: models.out is stdout, models.exit the
	# exit status (default 0), models.err optional stderr. Missing models.out
	# fails honestly (the fake never invents a catalogue).
	if [ -f "$dir/models.err" ]; then
		cat "$dir/models.err" >&2
	fi
	if [ -f "$dir/models.out" ]; then
		cat "$dir/models.out"
	else
		echo "fake omlx-client: models.out not set" >&2
		exit 1
	fi
	exit "$(cat "$dir/models.exit" 2>/dev/null || echo 0)"
fi
if [ "$cmd" = "chat" ]; then
	if [ -f "$dir/chat.sleep" ]; then
		sleep "$(cat "$dir/chat.sleep")" </dev/null >/dev/null 2>&1
	fi
	if [ -f "$dir/chat.err" ]; then
		cat "$dir/chat.err" >&2
	fi
	# Sequential replies (chat.seq.1, chat.seq.2, ...): invocation N answers
	# with chat.seq.N; beyond the last numbered reply the last one repeats.
	n=$(( $(cat "$dir/chat.n" 2>/dev/null || echo 0) + 1 ))
	echo "$n" > "$dir/chat.n"
	# Phase-aware failure: invocations beyond chat.fail_after fail with a
	# connection refused — a transport failure mid-conversation.
	if [ -f "$dir/chat.fail_after" ]; then
		lim=$(cat "$dir/chat.fail_after")
		if [ "$n" -gt "$lim" ]; then
			echo "connection refused" >&2
			exit 1
		fi
	fi
	i=1
	while [ -f "$dir/chat.seq.$i" ]; do i=$((i+1)); done
	if [ "$i" -gt 1 ]; then
		idx=$n
		if [ "$idx" -gt "$((i-1))" ]; then idx=$((i-1)); fi
		cat "$dir/chat.seq.$idx"
		exit "$(cat "$dir/chat.exit")"
	fi
	cat "$dir/chat.out"
	exit "$(cat "$dir/chat.exit")"
fi
echo "fake omlx-client: unknown command: $cmd" >&2
exit 1