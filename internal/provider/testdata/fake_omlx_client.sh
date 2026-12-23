#!/bin/sh
# fake omlx-client for PIP tests — emits a canned chat envelope and exit
# code; never touches the real binary, the network or any machine state.
#
# Responses live in $FAKE_OMLX_DIR:
#   chat.out  — stdout of `chat --envelope ...` (one {model,text,usage} object)
#   chat.exit — process exit code (0 success, 1 error per the omlx-client contract)
#   chat.err  — optional stderr content for the failure case
# The script records, per invocation:
#   calls.log — one line per call: the argv, space-joined
dir="${FAKE_OMLX_DIR:?FAKE_OMLX_DIR not set}"
printf '%s\n' "$*" >> "$dir/calls.log"
cmd="$1"
if [ "$cmd" = "chat" ]; then
	if [ -f "$dir/chat.err" ]; then
		cat "$dir/chat.err" >&2
	fi
	cat "$dir/chat.out"
	exit "$(cat "$dir/chat.exit")"
fi
echo "fake omlx-client: unknown command: $cmd" >&2
exit 1