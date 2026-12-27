#!/bin/sh
# package-pet.sh — build the installable desktop-pet artifact (S3:
# «empaquetado para instalación»).
#
# Produces web/release/pip-pet/ (gitignored — never enters the repo):
#   app/      the packaged Electron app: main.cjs + preload.cjs (from
#             web/electron/) and a package.json with "main".
#   dist/     the built web assets — a SIBLING of app/, matching
#             main.cjs's shell-dir + sibling-dist convention (asset
#             references rewritten to relative so the app loads over
#             file://).
#   electron/ the Electron runtime copied from the distribution ALREADY
#             installed in web/node_modules/electron — no download, no new
#             dependency, no network.
#   bin/pip   the static pip CLI: CGO_ENABLED=0, -trimpath, "-s -w" (same
#             shape as scripts/package.sh).
#   pip-pet   the launcher: runs the bundled Electron runtime against app/.
#
# Usage: scripts/package-pet.sh [--force]
#
# Requires: node + npm (web build), the Go toolchain, and an installed
# Electron distribution (web/node_modules/electron with path.txt + dist/).
# The script never installs anything and needs no network: if the
# distribution is missing it fails honestly naming what to run. Refuses to
# overwrite an existing output unless --force is given (same discipline as
# scripts/package.sh).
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
if [ "$force" -eq 1 ]; then
	rm -rf -- "$out"
fi
mkdir -p "$out/app" "$out/bin"

# --- Build the web app (tsc --noEmit && vite build -> web/dist). ------------
echo "package-pet.sh: building web app (npm run build)..."
(cd web && npm run build)

# --- Assemble the packaged app. ---------------------------------------------
# dist/ sits beside app/: main.cjs loads path.join(__dirname, '..', 'dist',
# 'index.html'), i.e. the built assets are the shell dir's sibling.
cp -R web/dist "$out/dist"

# The vite build emits absolute asset refs (src="/assets/..."); under
# Electron's file:// load those resolve against the filesystem root. Make
# them relative so the packaged app loads its own assets.
idx="$out/dist/index.html"
sed -e 's|\(src=\)"/|\1"./|g' -e 's|\(href=\)"/|\1"./|g' "$idx" >"$idx.tmp" && mv "$idx.tmp" "$idx"

cp web/electron/main.cjs web/electron/preload.cjs "$out/app/"

version=$(node -p "require('./web/package.json').version")
cat >"$out/app/package.json" <<EOF
{
  "name": "pip-pet",
  "version": "$version",
  "private": true,
  "main": "main.cjs"
}
EOF

# --- Static pip artifact (same shape as scripts/package.sh). ----------------
echo "package-pet.sh: building static pip artifact..."
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$out/bin/pip" ./cmd/pip

# --- Electron runtime + launcher. -------------------------------------------
cp -R "$electron_pkg/dist" "$out/electron"

cat >"$out/pip-pet" <<EOF
#!/bin/sh
# pip-pet — desktop-pet launcher for the packaged artifact.
# Runs the bundled Electron distribution (electron/) against the packaged
# app directory (app/). The static pip CLI ships alongside at bin/pip.
dir=\$(CDPATH= cd -- "\$(dirname -- "\$0")" && pwd)
exec "\$dir/electron/$electron_rel" "\$dir/app" "\$@"
EOF
chmod +x "$out/pip-pet"

# --- Report: sha256 of the pip artifact (same utility chain as package.sh). -
if command -v shasum >/dev/null 2>&1; then
	sum=$(shasum -a 256 "$out/bin/pip" | awk '{print $1}')
elif command -v sha256sum >/dev/null 2>&1; then
	sum=$(sha256sum "$out/bin/pip" | awk '{print $1}')
elif command -v openssl >/dev/null 2>&1; then
	sum=$(openssl dgst -sha256 "$out/bin/pip" | awk '{print $NF}')
else
	sum=""
	echo "package-pet.sh: no sha256 utility found (shasum, sha256sum or openssl)." >&2
fi
printf 'package-pet.sh: packaged desktop-pet artifact at %s\n' "$out"
printf 'package-pet.sh: launcher %s/pip-pet (electron runtime: %s)\n' "$out" "$electron_rel"
printf 'package-pet.sh: pip artifact sha256: %s  %s/bin/pip\n' "${sum:-<unavailable>}" "$out"