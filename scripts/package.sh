#!/bin/sh
# package.sh — build the single static pip artifact (feature
# odd/tasks/pip-packaging.md T1, S1): CGO_ENABLED=0, -trimpath, stripped
# ldflags. The artifact runs from anywhere over any repo's faust contract —
# isolated, and not necessarily installed (S1's exit criterion).
#
# Usage: scripts/package.sh <output-path> [--force]
#
# Builds ./cmd/pip into <output-path> and prints its sha256. Refuses to
# overwrite an existing artifact unless --force is given. No dependencies
# beyond the Go toolchain (plus a standard sha256 utility: shasum,
# sha256sum or openssl).
set -eu

usage() {
	echo "Usage: scripts/package.sh <output-path> [--force]" >&2
}

force=0
out=""
for arg in "$@"; do
	case "$arg" in
	--force)
		force=1
		;;
	-*)
		usage
		exit 1
		;;
	*)
		if [ -n "$out" ]; then
			usage
			exit 1
		fi
		out="$arg"
		;;
	esac
done

if [ -z "$out" ]; then
	usage
	exit 1
fi

# Resolve the output path against the caller's cwd BEFORE cd'ing to the
# repo root, so guard, build target and printed sha256 agree on one location.
case $out in
/*) out_abs=$out ;;
*) out_abs="$PWD/$out" ;;
esac

if [ -e "$out_abs" ] && [ "$force" -ne 1 ]; then
	echo "package.sh: refusing to overwrite existing artifact: $out_abs (use --force)" >&2
	exit 1
fi

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"

# Single static artifact: no cgo, trimmed paths, stripped symbol table.
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$out_abs" ./cmd/pip

# Print the artifact's sha256 (shasum on macOS/Perl systems, sha256sum on
# coreutils systems, openssl as the last resort).
if command -v shasum >/dev/null 2>&1; then
	sum=$(shasum -a 256 "$out_abs" | awk '{print $1}')
elif command -v sha256sum >/dev/null 2>&1; then
	sum=$(sha256sum "$out_abs" | awk '{print $1}')
elif command -v openssl >/dev/null 2>&1; then
	sum=$(openssl dgst -sha256 "$out_abs" | awk '{print $NF}')
else
	echo "package.sh: no sha256 utility found (shasum, sha256sum or openssl); artifact built at $out_abs" >&2
	exit 1
fi
printf '%s  %s\n' "$sum" "$out_abs"