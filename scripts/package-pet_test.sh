#!/bin/sh
# package-pet_test.sh — durable regression probes for scripts/package-pet.sh
# (pip-gadget-sdk-followups T1/S1: the durable probe proposed by verifier
# my694gdi-6-k61f).
#
# Static probes — executable bit, POSIX-sh syntax, argument parsing — need no
# toolchain, no Electron distribution and no network, so the suite stays
# environment-independent. The two behavioural probes (overwrite refusal and
# staged-build atomicity) are gated on the packaging prerequisites (node, npm,
# go, installed Electron distribution) and SKIP — they never fail — when those
# are absent.
#
# Usage: sh scripts/package-pet_test.sh   (or: scripts/package-pet_test.sh)
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
script="$script_dir/package-pet.sh"
repo_root=$(CDPATH= cd -- "$script_dir/.." && pwd)
out="$repo_root/web/release/pip-pet"

failures=0

ok() { printf 'ok - %s\n' "$1"; }
skip() { printf 'skip - %s\n' "$1"; }
fail() { printf 'FAIL - %s\n' "$1" >&2; failures=$((failures + 1)); }

# Remove this probe's own scratch directory on any exit path.
tmpdir=""
cleanup() {
	if [ -n "$tmpdir" ] && [ -d "$tmpdir" ]; then
		rm -rf -- "$tmpdir"
	fi
	return 0
}
trap cleanup EXIT

# Packaging prerequisites, mirrored from scripts/package-pet.sh. Used only to
# gate the behavioural probes; the script itself stays the source of truth.
prereqs_present() {
	command -v node >/dev/null 2>&1 || return 1
	command -v npm >/dev/null 2>&1 || return 1
	command -v go >/dev/null 2>&1 || return 1
	electron_pkg="$repo_root/web/node_modules/electron"
	[ -f "$electron_pkg/path.txt" ] && [ -d "$electron_pkg/dist" ] || return 1
	rel=$(sed -n '1p' "$electron_pkg/path.txt")
	[ -n "$rel" ] && [ -e "$electron_pkg/dist/$rel" ] || return 1
	return 0
}

# --- Static probes: no toolchain, no Electron, no network. -------------------

if [ -x "$script" ]; then
	ok "package-pet.sh is executable"
else
	fail "package-pet.sh is not executable"
fi

if sh -n "$script" 2>/dev/null; then
	ok "package-pet.sh parses as POSIX sh (sh -n)"
else
	fail "package-pet.sh fails sh -n"
fi

if sh -n "$0" 2>/dev/null; then
	ok "package-pet_test.sh parses as POSIX sh (sh -n)"
else
	fail "package-pet_test.sh fails sh -n"
fi

# Unknown flags and positional arguments must exit 1 (usage) before any build.
for bad in --bogus -x junk; do
	rc=0
	err=$("$script" "$bad" 2>&1 >/dev/null) || rc=$?
	if [ "$rc" -eq 1 ] && printf '%s' "$err" | grep -q "Usage"; then
		ok "rejects bad argument: $bad (exit 1 + usage)"
	else
		fail "bad argument '$bad': expected exit 1 + usage, got rc=$rc stderr=$err"
	fi
done

# --- Behavioural probe: overwrite refusal (gated on prerequisites). ----------

if prereqs_present; then
	created=0
	if [ ! -e "$out" ]; then
		mkdir -p "$out"
		created=1
	fi
	rc=0
	err=$("$script" 2>&1 >/dev/null) || rc=$?
	if [ "$created" -eq 1 ]; then
		# Remove only the empty scratch dir this probe just created.
		rmdir -- "$out" 2>/dev/null || rm -rf -- "$out"
	fi
	if [ "$rc" -eq 1 ] && printf '%s' "$err" | grep -q "refusing to overwrite"; then
		ok "refuses to overwrite existing output without --force"
	else
		fail "overwrite refusal: expected exit 1 + 'refusing to overwrite', got rc=$rc stderr=$err"
	fi
else
	skip "overwrite-refusal probe (packaging prerequisites absent)"
fi

# --- Behavioural probe: staged-build atomicity (gated on prerequisites). -----
# A failed build step (simulated with a fake `go` that exits 1, via PATH) must
# leave any previous output intact and leave NO partial output in place: the
# build stages into a temp dir and only moves it into place after every step
# succeeded. Consequently a following plain (non-force) invocation is never
# blocked by partial output — it either sees complete output (legitimate
# refusal) or nothing (proceeds to build).
if prereqs_present; then
	tmpdir=$(mktemp -d)
	mkdir -p "$tmpdir/bin"
	cat >"$tmpdir/bin/go" <<'EOF'
#!/bin/sh
echo "package-pet_test.sh: fake go invoked — simulating a failed Go build" >&2
exit 1
EOF
	chmod +x "$tmpdir/bin/go"

	existed=0
	before=""
	if [ -e "$out" ]; then
		existed=1
		before=$(cd "$out" && find . | LC_ALL=C sort)
	fi

	rc=0
	PATH="$tmpdir/bin:$PATH" "$script" --force >/dev/null 2>&1 || rc=$?

	if [ "$rc" -ne 0 ]; then
		ok "failed build step exits non-zero (rc=$rc)"
	else
		fail "failed build step exited 0 — dishonest success"
	fi

	if [ "$existed" -eq 1 ]; then
		if [ -e "$out" ]; then
			after=$(cd "$out" && find . | LC_ALL=C sort)
			if [ "$before" = "$after" ]; then
				ok "failed build leaves the previous output intact"
			else
				fail "failed build changed the existing output (missing/extra paths)"
			fi
		else
			fail "failed build destroyed the previous output"
		fi
	else
		if [ -e "$out" ]; then
			fail "failed build left partial output at $out"
		else
			ok "failed build leaves no partial output"
		fi
	fi

	if [ -d "$repo_root/web/release" ]; then
		stale=$(find "$repo_root/web/release" -maxdepth 1 -name '.pip-pet-stage-*' 2>/dev/null || true)
		if [ -z "$stale" ]; then
			ok "no staging leftovers after the failed build"
		else
			fail "staging leftovers after the failed build: $stale"
		fi
	else
		ok "no staging leftovers after the failed build"
	fi
else
	skip "staged-build atomicity probe (packaging prerequisites absent)"
fi

if [ "$failures" -ne 0 ]; then
	printf 'package-pet_test.sh: %d probe(s) failed\n' "$failures" >&2
	exit 1
fi
printf 'package-pet_test.sh: all probes passed\n'