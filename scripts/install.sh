#!/usr/bin/env bash
# install.sh builds the plugins from the working tree and installs them to a
# local bin directory: $1 if given, else $PREFIX/bin, else ~/.local/bin.
# Name plugins after the directory to install only those:
#
#   scripts/install.sh                      every plugin, to ~/.local/bin
#   scripts/install.sh ~/bin lint spag      rpt-lint and rpt-spag, to ~/bin
#
# Then run `rpt plugins-setup` to fetch the backends and install the
# rpt-tui chains.
set -euo pipefail
cd "$(dirname "$0")/.."

bindir=${1:-${PREFIX:-$HOME/.local}/bin}
[ $# -gt 0 ] && shift
if [ $# -gt 0 ]; then
	plugins=$(printf 'rpt-%s\n' "$@")
else
	plugins=$(cd plugins && ls -d rpt-*/ | tr -d /)
fi

mkdir -p "$bindir"
for p in $plugins; do
	if [ ! -d "plugins/$p" ]; then
		echo "install.sh: no plugin plugins/$p" >&2
		exit 2
	fi
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$bindir/$p" "./plugins/$p"
	echo "installed $p to $bindir/$p"
done
case ":$PATH:" in
*":$bindir:"*) ;;
*) echo "note: $bindir is not on your PATH" >&2 ;;
esac
