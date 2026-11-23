#!/usr/bin/env bash
# release.sh builds the release archives for the tag at HEAD, for linux and
# darwin on amd64 and arm64: dist/rpt-plugins_<tag>_<os>_<arch>.tar.gz, each
# holding every rpt-<command> plugin, chains/rpt-plugins.yaml, README.md and
# LICENSE, plus dist/SHA256SUMS. It refuses to run on a dirty tree, off a v*
# tag, or when the versions file names another version.
#
# Only the plugins carry the executable bit: gah installs every executable
# in an archive. The backends aren't included; `rpt plugins-setup` fetches
# them.
#
# The archives are reproducible: the same commit gives the same bytes.
# Binaries are built with -trimpath; every timestamp is the commit's;
# entries have fixed owners and order; gzip stores no name or time.
#
#   scripts/release.sh --snapshot   builds HEAD as version "snapshot",
#                                   for checking, without the tag checks
set -euo pipefail
cd "$(dirname "$0")/.."

pinned=$(sed -n 's/^rpt-plugins: *\([^ #]*\).*/\1/p' versions)
if [ "${1:-}" = --snapshot ]; then
	tag=snapshot
else
	if [ -n "$(git status --porcelain)" ]; then
		echo "release.sh: the working tree has changes; commit or stash them first" >&2
		exit 1
	fi
	tag=$(git describe --tags --exact-match --match 'v*' HEAD 2>/dev/null) || {
		echo "release.sh: HEAD is not on a v* tag" >&2
		exit 1
	}
	# Every plugin's --describe reports the versions file's version.
	if [ "$pinned" != "$tag" ]; then
		echo "release.sh: versions says rpt-plugins: $pinned, but the tag is $tag" >&2
		exit 1
	fi
fi
epoch=$(git log -1 --format=%ct HEAD)
plugins=$(cd plugins && ls -d rpt-*/ | tr -d /)

rm -rf dist
mkdir -p dist
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
	os=${target%/*}
	arch=${target#*/}
	name="rpt-plugins_${tag}_${os}_${arch}"
	dir=$(mktemp -d)
	mkdir -p "$dir/$name/chains"
	for p in $plugins; do
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
			-ldflags "-s -w -buildid=" -o "$dir/$name/$p" "./plugins/$p"
	done
	install -m 644 chains/rpt-plugins.yaml "$dir/$name/chains/"
	install -m 644 README.md LICENSE "$dir/$name/"
	find "$dir/$name" -type d -exec chmod 755 {} +
	chmod 755 "$dir/$name"/rpt-*
	find "$dir/$name" -exec touch -h -d "@$epoch" {} +
	tar -C "$dir" --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner \
		--format=gnu -cf - "$name" | gzip -n -9 > "dist/$name.tar.gz"
	rm -rf "$dir"
done
(cd dist && sha256sum ./*.tar.gz | sed 's# \./# #' > SHA256SUMS)
echo "release.sh: built $tag:"
ls -1 dist
