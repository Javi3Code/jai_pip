#!/bin/sh
# fake istari saruman CLI for PIP tests — emits the documented sbom/verify
# artifacts and exit codes; never touches the real istari repo, real python3
# or the network.
#
# Invoked as: <python> -m istari.saruman <cmd> [args...]
#
# Responses live in $FAKE_ISTARI_DIR:
#   sbom.out   — stdout of `istari.saruman sbom <dir> --out <manifest>`
#   sbom.exit  — process exit code (0 ok / 2 usage-error / 5 mismatch per
#                the istari contract)
#   sbom.err   — optional stderr content for the failure case
#   sbom.nowrite — optional: when present, the sbom case does NOT write the
#                manifest to --out (the backend exits 0 without writing the
#                artifact — the transport must fail honestly)
#   verify.out / verify.exit / verify.err — the same surface for
#                `istari.saruman verify <dir> --manifest <manifest>`
#   sbom.artifact — optional: when present, the sbom case writes THIS file
#                   to --out (instead of sbom.out), so a test can make the
#                   manifest artifact large while the child's stdout stays
#                   small — the file-path ingestion-bound seam.
#   <cmd>.hang  — optional: when present, the invocation execs `sleep` for
#                 the number of seconds it names (the hung-transport seam
#                 for the timeout tests; exec keeps the kill immediate —
#                 the transport kills the call via its context)
# The script also records, per invocation:
#   calls.log — one line per call: the argv, space-joined. Newlines inside
#               arguments are replaced with spaces, so the one-line-per-call
#               invariant holds even for multi-line arguments.
#   pythonpath.log — one line per call: the PYTHONPATH the transport set
#                    ("<unset>" when the transport set none).
dir="${FAKE_ISTARI_DIR:?FAKE_ISTARI_DIR not set}"
cmd="$3"
printf '%s' "$*" | tr '\n' ' ' >> "$dir/calls.log"
printf '\n' >> "$dir/calls.log"
printf '%s\n' "${PYTHONPATH:-<unset>}" >> "$dir/pythonpath.log"
if [ -f "$dir/$cmd.hang" ]; then
	exec sleep "$(cat "$dir/$cmd.hang")"
fi
if [ "$cmd" = "sbom" ] || [ "$cmd" = "verify" ]; then
	if [ -f "$dir/$cmd.err" ]; then
		cat "$dir/$cmd.err" >&2
	fi
	if [ "$cmd" = "sbom" ]; then
		# the real CLI writes the manifest artifact to --out <path>
		out=""
		prev=""
		for a in "$@"; do
			if [ "$prev" = "--out" ]; then out="$a"; fi
			prev="$a"
		done
		artifact="$dir/sbom.out"
		if [ -f "$dir/sbom.artifact" ]; then artifact="$dir/sbom.artifact"; fi
		if [ -n "$out" ] && [ ! -f "$dir/sbom.nowrite" ]; then
			cat "$artifact" > "$out"
		fi
	fi
	cat "$dir/$cmd.out"
	exit "$(cat "$dir/$cmd.exit")"
fi
echo "fake istari: unknown command: $cmd" >&2
exit 2