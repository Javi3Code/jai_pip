#!/bin/sh
# package-pet.sh — build the installable desktop-pet artifact (S3:
# «empaquetado para instalación»).
#
# Produces web/release/pip-pet/ (gitignored — never enters the repo):
#   app/      the packaged Electron app: main.cjs + preload.cjs (from
#             web/electron/) and a package.json with "main".
#   dist/     the built web assets — a SIBLING of app/, matching
#             main.cjs's shell-dir + sibling-dist convention. Every
#             root-relative asset reference in the generated entry HTML
#             (single- and double-quoted src/href) and any root-relative
#             url() in the dist CSS is rewritten to relative so the app
#             loads over file://.
#   electron/ the Electron runtime copied from the distribution ALREADY
#             installed in web/node_modules/electron — no download, no new
#             dependency, no network.
#   bin/pip   the static pip CLI: CGO_ENABLED=0, -trimpath, "-s -w" (same
#             shape as scripts/package.sh).
#   pip-pet   the launcher: runs the bundled Electron runtime against app/.
#
# Usage: scripts/package-pet.sh [--force]
#
# Requires: node + npm (web build), the Go toolchain, one sha256 utility
# (shasum, sha256sum or openssl) and an installed Electron distribution
# (web/node_modules/electron with path.txt + dist/). The script never
# installs anything and needs no network: a missing prerequisite fails
# honestly, naming what is missing — including the hash utility, so the
# reported checksum is never "unavailable". Refuses to overwrite an existing
# output unless --force is given (same discipline as scripts/package.sh).
#
# Staged/atomic output: the npm build runs in web/ and writes its own build
# output (web/dist) outside staging; every other packaging step (app
# assembly, Go pip build, Electron copy, launcher) writes into a temp staging
# directory (web/release/.pip-pet-stage.*), copying web/dist into it. The
# staged output is moved into place only after ALL steps succeeded. With
# --force the previous output is replaced only after staging succeeded; a
# failed build leaves any previous output intact and removes its own staging
# directory, so no partial output is ever left in place and a following plain
# (non-force) invocation is not blocked by partial output.
# Concurrency: the final check+move is serialized by an atomic mkdir lock
# (web/release/.pip-pet-lock), so two simultaneous non-force invocations cannot
# both move into place — exactly one creates the output, the other refuses
# honestly (bounded wait; a stale lock left by a killed run is reported, not
# hung on forever).
set -eu

usage() {
	echo "Usage: scripts/package-pet.sh [--force]" >&2
}

force=0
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
		echo "package-pet.sh: unexpected argument: $arg" >&2
		usage
		exit 1
		;;
	esac
done

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"

# --- Prerequisites: fail honestly; never install, never download. -----------
for tool in node npm go; do
	command -v "$tool" >/dev/null 2>&1 || {
		echo "package-pet.sh: required tool not found: $tool" >&2
		exit 1
	}
done

# sha256 prerequisite (same utility chain as scripts/package.sh): the report
# must never claim an unavailable checksum — refuse up front when no hash
# utility exists, so packaging never exits 0 without one.
hash_tool=""
for tool in shasum sha256sum openssl; do
	if command -v "$tool" >/dev/null 2>&1; then
		hash_tool=$tool
		break
	fi
done
if [ -z "$hash_tool" ]; then
	echo "package-pet.sh: required tool not found: sha256 utility (shasum, sha256sum or openssl)" >&2
	exit 1
fi

electron_pkg=web/node_modules/electron
if [ ! -f "$electron_pkg/path.txt" ] || [ ! -d "$electron_pkg/dist" ]; then
	echo "package-pet.sh: Electron distribution not installed at $electron_pkg —" >&2
	echo "run 'npm install' in web/ first (this script never downloads anything)." >&2
	exit 1
fi
electron_rel=$(sed -n '1p' "$electron_pkg/path.txt")
if [ -z "$electron_rel" ] || [ ! -e "$electron_pkg/dist/$electron_rel" ]; then
	echo "package-pet.sh: Electron executable not found in $electron_pkg/dist (path.txt: '$electron_rel')." >&2
	exit 1
fi

out=web/release/pip-pet
if [ -e "$out" ] && [ "$force" -ne 1 ]; then
	echo "package-pet.sh: refusing to overwrite existing release output: $out (use --force)" >&2
	exit 1
fi
# --- Assemble into the staging dir; move into place only once all succeeded. -
stage="web/release/.pip-pet-stage.$$"
stage_done=0
lock="web/release/.pip-pet-lock"
lock_held=0
cleanup_on_exit() {
	if [ "$stage_done" -ne 1 ] && [ -n "$stage" ] && [ -d "$stage" ]; then
		rm -rf -- "$stage"
	fi
	# Release the finalize lock only when THIS invocation holds it — a waiter
	# that never acquired it must not remove the holder's lock.
	if [ "$lock_held" -eq 1 ] && [ -d "$lock" ]; then
		rmdir -- "$lock" 2>/dev/null || true
	fi
	return 0
}
trap cleanup_on_exit EXIT
mkdir -p web/release "$stage/app" "$stage/bin"

# --- Build the web app (tsc --noEmit && vite build -> web/dist). ------------
echo "package-pet.sh: building web app (npm run build)..."
(cd web && npm run build)

# --- Assemble the packaged app (into the staging dir). ----------------------
# dist/ sits beside app/: main.cjs loads path.join(__dirname, '..', 'dist',
# 'index.html'), i.e. the built assets are the shell dir's sibling.
cp -R web/dist "$stage/dist"

# The vite build emits root-relative asset refs (src="/assets/..."); under
# Electron's file:// load those resolve against the filesystem root. Rewrite
# EVERY root-relative asset reference to a relative one so the packaged app
# loads its own assets:
#   - single- and double-quoted src=/href= attributes in the entry HTML
#   - root-relative url() refs in every dist CSS file (bare and quoted)
idx="$stage/dist/index.html"
sed -e 's|\(src=\)"/|\1"./|g' \
	-e "s|\(src=\)'/|\1'./|g" \
	-e 's|\(href=\)"/|\1"./|g' \
	-e "s|\(href=\)'/|\1'./|g" \
	"$idx" >"$idx.tmp" && mv "$idx.tmp" "$idx"

find "$stage/dist" -name '*.css' -exec sh -c '
	for css do
		sed -e "s|url(/|url(./|g" \
		    -e "s|url('\''/|url('\''./|g" \
		    -e "s|url(\"/|url(\"./|g" \
		    "$css" >"$css.tmp" && mv "$css.tmp" "$css"
	done
' sh {} +

cp web/electron/main.cjs web/electron/preload.cjs "$stage/app/"

version=$(node -p "require('./web/package.json').version")
cat >"$stage/app/package.json" <<EOF
{
  "name": "pip-pet",
  "version": "$version",
  "private": true,
  "main": "main.cjs"
}
EOF

# --- Static pip artifact (same shape as scripts/package.sh). ----------------
echo "package-pet.sh: building static pip artifact..."
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$stage/bin/pip" ./cmd/pip

# --- Electron runtime + launcher. -------------------------------------------
cp -R "$electron_pkg/dist" "$stage/electron"

cat >"$stage/pip-pet" <<EOF
#!/bin/sh
# pip-pet — desktop-pet launcher for the packaged artifact.
# Runs the bundled Electron distribution (electron/) against the packaged
# app directory (app/). The static pip CLI ships alongside at bin/pip.
dir=\$(CDPATH= cd -- "\$(dirname -- "\$0")" && pwd)
exec "\$dir/electron/$electron_rel" "\$dir/app" "\$@"
EOF
chmod +x "$stage/pip-pet"

# --- Report: sha256 of the pip artifact (hash_tool verified in prereqs). ----
case "$hash_tool" in
shasum)
	sum=$(shasum -a 256 "$stage/bin/pip" | awk '{print $1}')
	;;
sha256sum)
	sum=$(sha256sum "$stage/bin/pip" | awk '{print $1}')
	;;
openssl)
	sum=$(openssl dgst -sha256 "$stage/bin/pip" | awk '{print $NF}')
	;;
esac

# --- Finalize: every step succeeded — replace the output with the staged one.
# The no-overwrite contract is re-checked at the last moment: an output that
# appeared while this build was staging (a concurrent run that finished first)
# aborts this run honestly — the staging tree is dropped by the trap and the
# existing output stays intact. With --force the previous output is removed
# here, only after staging succeeded; a failed build never reaches this point.
#
# The check+move is serialized against concurrent invocations (R1-001/R4-001/
# R3-001): the existence check alone is a TOCTOU — two non-force runs can both
# see no output, and the second `mv` would then nest its staged tree INSIDE the
# output the first run created, exit 0 and report its own staged checksum.
# mkdir(1) on a sibling lock path is atomic on POSIX filesystems, so exactly
# one invocation enters the critical section; the others wait (bounded) for the
# holder to finish and then re-run the same check against the output that now
# exists — refusing honestly instead of nesting. The lock is released by the
# exit trap on every path; a holder killed before its trap (kill -9) leaves a
# stale lock that the bounded wait reports honestly instead of hanging forever.
lock_wait=0
while ! mkdir "$lock" 2>/dev/null; do
	lock_wait=$((lock_wait + 1))
	if [ "$lock_wait" -ge 60 ]; then
		echo "package-pet.sh: timed out waiting for the finalize lock: $lock (another run may hold it; a killed run can leave it stale — remove it and retry)" >&2
		exit 1
	fi
	sleep 1
done
lock_held=1

if [ -e "$out" ]; then
	if [ "$force" -ne 1 ]; then
		echo "package-pet.sh: refusing to overwrite release output created during this build: $out (use --force)" >&2
		exit 1
	fi
	rm -rf -- "$out"
fi
mv "$stage" "$out"
stage_done=1

printf 'package-pet.sh: packaged desktop-pet artifact at %s\n' "$out"
printf 'package-pet.sh: launcher %s/pip-pet (electron runtime: %s)\n' "$out" "$electron_rel"
printf 'package-pet.sh: pip artifact sha256: %s  %s/bin/pip\n' "$sum" "$out"