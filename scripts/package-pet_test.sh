#!/bin/sh
# package-pet_test.sh — durable regression probes for scripts/package-pet.sh
# (pip-gadget-sdk-followups T1/S1: the durable probe proposed by verifier
# my694gdi-6-k61f).
#
# Static probes — executable bit, POSIX-sh syntax, argument parsing — and the
# no-sha256-utility probe (stubbed toolchain, restricted PATH) need no
# toolchain, no Electron distribution and no network, so the suite stays
# environment-independent. The concurrency probe (two simultaneous non-force
# invocations, pip-preset-followups T3/S3) is hermetic too: it runs the script
# from a throwaway fake repo with a stubbed node/npm/go/shasum toolchain, so
# it always runs and never touches the real release output. The two gated
# behavioural probes (overwrite refusal and staged-build atomicity) are gated
# on the packaging prerequisites (node, npm, go, one sha256 utility, installed
# Electron distribution) and SKIP — they never fail — when those are absent.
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
hashdir=""
concurrency_tmp=""
cleanup() {
	if [ -n "$tmpdir" ] && [ -d "$tmpdir" ]; then
		rm -rf -- "$tmpdir"
	fi
	if [ -n "$hashdir" ] && [ -d "$hashdir" ]; then
		rm -rf -- "$hashdir"
	fi
	if [ -n "$concurrency_tmp" ] && [ -d "$concurrency_tmp" ]; then
		rm -rf -- "$concurrency_tmp"
	fi
	return 0
}
trap cleanup EXIT

# Packaging prerequisites, mirrored from scripts/package-pet.sh (node, npm,
# go, one sha256 utility, installed Electron distribution). Used only to gate
# the behavioural probes; the script itself stays the source of truth.
prereqs_present() {
	command -v node >/dev/null 2>&1 || return 1
	command -v npm >/dev/null 2>&1 || return 1
	command -v go >/dev/null 2>&1 || return 1
	hash_tool=""
	for tool in shasum sha256sum openssl; do
		if command -v "$tool" >/dev/null 2>&1; then
			hash_tool=$tool
			break
		fi
	done
	[ -n "$hash_tool" ] || return 1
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

# --- Behavioural probe: honest failure when no sha256 utility is available. --
# Hermetic (gadget-sdk R2-002 / machine-preset R2-003/R3-003): node/npm/go are
# stubbed and the PATH is restricted so that none of shasum/sha256sum/openssl
# is reachable. package-pet.sh must refuse up front with the named sha256-
# prerequisite error — never a silent partial artifact: the release output
# stays untouched and no staging directory is left behind.
hashdir=$(mktemp -d)
mkdir -p "$hashdir/bin"
for tool in node npm go; do
	printf '#!/bin/sh\nexit 0\n' >"$hashdir/bin/$tool"
	chmod +x "$hashdir/bin/$tool"
done
if command -v dirname >/dev/null 2>&1; then
	ln -s "$(command -v dirname)" "$hashdir/bin/dirname"
fi

sh_bin=$(command -v sh)
out_before=0
if [ -e "$out" ]; then
	out_before=1
fi
rc=0
err=$(PATH="$hashdir/bin" "$sh_bin" "$script" 2>&1 >/dev/null) || rc=$?
if [ "$rc" -eq 1 ] && printf '%s' "$err" | grep -q "sha256 utility"; then
	ok "no sha256 utility on PATH: honest named failure (exit 1)"
else
	fail "no-sha256 probe: expected exit 1 + 'sha256 utility' message, got rc=$rc stderr=$err"
fi
out_after=0
if [ -e "$out" ]; then
	out_after=1
fi
if [ "$out_before" -eq "$out_after" ]; then
	ok "no-sha256 failure leaves the release output untouched"
else
	fail "no-sha256 failure changed the release output state (before=$out_before after=$out_after)"
fi
# The stage name is dot-separated (package-pet.sh: web/release/.pip-pet-stage.$$),
# so the probe must match '.pip-pet-stage.*' — a hyphen pattern could never
# match a real leftover and would prove nothing.
stale=$(find "$repo_root/web/release" -maxdepth 1 -name '.pip-pet-stage.*' 2>/dev/null || true)
if [ -z "$stale" ]; then
	ok "no-sha256 failure leaves no staging leftovers"
else
	fail "no-sha256 failure left staging leftovers: $stale"
fi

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
		stale=$(find "$repo_root/web/release" -maxdepth 1 -name '.pip-pet-stage.*' 2>/dev/null || true)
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

# --- Concurrency probe: two simultaneous non-force invocations (hermetic). ---
# R1-001/R4-001/R3-001: the finalize check+move used to be a TOCTOU — two
# concurrent non-force runs could both pass the existence check before either
# moved its staged tree; the second `mv` then nested its staging dir inside
# the output created by the first, exited 0 and reported its own staged
# checksum. The probe runs the script from a throwaway fake repo (stubbed
# node/npm/go/shasum toolchain: no real build, no network, no Electron needed)
# and launches two non-force invocations at the same time. Exactly one may
# succeed: the winner reports a checksum that matches the created output; the
# loser refuses with the existing 'refusing to overwrite' message, exits
# non-zero, drops its own staging dir and leaves no staging/lock leftovers.
ctmp=$(mktemp -d)
concurrency_tmp=$ctmp
mkdir -p "$ctmp/scripts" "$ctmp/stubbin" "$ctmp/cmd/pip" \
	"$ctmp/web/dist" "$ctmp/web/electron" \
	"$ctmp/web/node_modules/electron/dist"
cp "$script" "$ctmp/scripts/package-pet.sh"
chmod +x "$ctmp/scripts/package-pet.sh"

printf '#!/bin/sh\nexit 0\n' >"$ctmp/stubbin/node"
printf '#!/bin/sh\nexit 0\n' >"$ctmp/stubbin/npm"
cat >"$ctmp/stubbin/go" <<'EOF'
#!/bin/sh
# Stub `go build -o <out> <pkg>`: create the artifact so the packaging flow
# hashes a real file. The pid tags the content so the two concurrent
# invocations stage distinguishable binaries.
out=""
prev=""
for a; do
	if [ "$prev" = "-o" ]; then
		out=$a
	fi
	prev=$a
done
[ -n "$out" ] || exit 1
printf 'stub-pip-artifact-%s\n' "$$" >"$out"
EOF
cat >"$ctmp/stubbin/shasum" <<'EOF'
#!/bin/sh
# Stub sha256: deterministic content checksum (POSIX cksum), printed as a
# single field so the script's `awk '{print $1}'` picks it up. The probe
# recomputes it against the created output to prove the reported sum belongs
# to the tree that was actually moved into place.
file=""
for a; do
	file=$a
done
if [ -z "$file" ] || [ ! -f "$file" ]; then
	exit 1
fi
sum=$(cksum <"$file") || exit 1
printf '%s\n' "$sum" | awk '{print $1}'
EOF
chmod +x "$ctmp/stubbin/node" "$ctmp/stubbin/npm" "$ctmp/stubbin/go" "$ctmp/stubbin/shasum"

printf '{"name":"pip-web-probe","version":"0.0.0-probe"}\n' >"$ctmp/web/package.json"
printf '<html><body><script src="/assets/app.js"></script></body></html>\n' >"$ctmp/web/dist/index.html"
printf 'body { background: url(/img/bg.png); }\n' >"$ctmp/web/dist/app.css"
printf '// probe main\n' >"$ctmp/web/electron/main.cjs"
printf '// probe preload\n' >"$ctmp/web/electron/preload.cjs"
printf 'electron-bin\n' >"$ctmp/web/node_modules/electron/path.txt"
printf '#!/bin/sh\nexit 0\n' >"$ctmp/web/node_modules/electron/dist/electron-bin"
chmod +x "$ctmp/web/node_modules/electron/dist/electron-bin"

# Launch both invocations concurrently; each records its exit code in a file
# so the probe can read the results after both finished.
launch_invocation() {
	(
		rc=0
		PATH="$ctmp/stubbin:$PATH" "$ctmp/scripts/package-pet.sh" \
			>"$ctmp/$1.out" 2>"$ctmp/$1.err" || rc=$?
		printf '%s\n' "$rc" >"$ctmp/$1.rc"
	) &
}
launch_invocation a
pid_a=$!
launch_invocation b
pid_b=$!
wait "$pid_a"
wait "$pid_b"

rc_a=1
rc_b=1
if [ -f "$ctmp/a.rc" ]; then
	rc_a=$(cat "$ctmp/a.rc")
fi
if [ -f "$ctmp/b.rc" ]; then
	rc_b=$(cat "$ctmp/b.rc")
fi

win=""
los=""
if [ "$rc_a" -eq 0 ] && [ "$rc_b" -ne 0 ]; then
	win=a
	los=b
	ok "concurrent non-force pair: invocation A created the output (exit 0), B refused (exit $rc_b)"
elif [ "$rc_b" -eq 0 ] && [ "$rc_a" -ne 0 ]; then
	win=b
	los=a
	ok "concurrent non-force pair: invocation B created the output (exit 0), A refused (exit $rc_a)"
elif [ "$rc_a" -eq 0 ] && [ "$rc_b" -eq 0 ]; then
	fail "concurrent non-force pair: BOTH invocations succeeded (rc=0) — finalize is not serialized"
else
	fail "concurrent non-force pair: neither invocation succeeded (rc_a=$rc_a rc_b=$rc_b)"
fi

if [ -n "$win" ]; then
	if grep -q "packaged desktop-pet artifact" "$ctmp/$win.out"; then
		ok "winner reports the packaged artifact"
	else
		fail "winner stdout lacks 'packaged desktop-pet artifact': $(cat "$ctmp/$win.out")"
	fi
	reported=$(awk '/pip artifact sha256/ {print $(NF - 1)}' "$ctmp/$win.out")
	actual=""
	if [ -f "$ctmp/web/release/pip-pet/bin/pip" ]; then
		actual=$(cksum <"$ctmp/web/release/pip-pet/bin/pip" | awk '{print $1}')
	fi
	if [ -n "$reported" ] && [ "$reported" = "$actual" ]; then
		ok "winner's reported checksum matches the created output ($reported)"
	else
		fail "winner's reported checksum does not match the created output (reported='$reported' actual='$actual')"
	fi
	if grep -q "refusing to overwrite" "$ctmp/$los.err"; then
		ok "loser refuses with the existing 'refusing to overwrite' message"
	else
		fail "loser stderr lacks 'refusing to overwrite': $(cat "$ctmp/$los.err")"
	fi
fi

out_dir="$ctmp/web/release/pip-pet"
if [ -d "$out_dir" ]; then
	nested=$(find "$out_dir" -name '.pip-pet-stage.*' 2>/dev/null || true)
	if [ -z "$nested" ]; then
		ok "no nested staging tree inside the created output"
	else
		fail "a staged tree was nested inside the created output: $nested"
	fi
	entries=$(cd "$out_dir" && find . -mindepth 1 -maxdepth 1 | LC_ALL=C sort)
	expected=$(printf '%s\n' ./app ./bin ./dist ./electron ./pip-pet | LC_ALL=C sort)
	if [ "$entries" = "$expected" ]; then
		ok "output holds exactly one packaged tree (app/ bin/ dist/ electron/ pip-pet)"
	else
		fail "output top-level entries unexpected (nesting or leftovers): $entries"
	fi
else
	fail "no output directory at $out_dir"
fi

if [ -d "$ctmp/web/release" ]; then
	release_entries=$(cd "$ctmp/web/release" && find . -mindepth 1 -maxdepth 1 | LC_ALL=C sort)
	if [ "$release_entries" = "./pip-pet" ]; then
		ok "no staging or lock leftovers in the release dir after the race"
	else
		fail "release dir holds leftovers after the race: $release_entries"
	fi
else
	fail "release dir missing after the race"
fi

if [ "$failures" -ne 0 ]; then
	printf 'package-pet_test.sh: %d probe(s) failed\n' "$failures" >&2
	exit 1
fi
printf 'package-pet_test.sh: all probes passed\n'