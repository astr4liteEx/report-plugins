# shellcheck shell=bash
# Sourced by chainkit's shared release and install scripts.
# shellcheck disable=SC2034
package_name=report-plugins
# Release archives and binaries use the version without a leading v.
# shellcheck disable=SC2034
package_strip_v=1
# shellcheck disable=SC2034
package_version_var=github.com/astr4liteEx/report-plugins.BuildVersion
# Every plugin, listed explicitly so a missing or extra command is a review
# decision. scripts/test-packaging.sh checks this list against plugins/.
# shellcheck disable=SC2034
package_builds=(
	report-check=./plugins/report-check
	report-lint=./plugins/report-lint
	report-plugins-setup=./plugins/report-plugins-setup
	report-redact=./plugins/report-redact
	report-render-md=./plugins/report-render-md
	report-screenshot=./plugins/report-screenshot
	report-secrets=./plugins/report-secrets
	report-spag=./plugins/report-spag
	report-style=./plugins/report-style
)
# shellcheck disable=SC2034
package_files=(
	chains/report-plugins.yaml=chains/report-plugins.yaml
	README.md=README.md
	LICENSE=LICENSE
)

package_validate() {
	local tag=$1 snapshot=$3 pinned
	if [ "$snapshot" = 1 ]; then return 0; fi
	# Every plugin's --describe reports the versions file's version.
	pinned=$(sed -n 's/^report-plugins: *\([^ #]*\).*/\1/p' versions)
	if [ "$pinned" != "$tag" ]; then
		echo "release.sh: versions says report-plugins: $pinned, but the tag is $tag" >&2
		return 1
	fi
	return 0
}

package_stage() {
	local stage=$1
	# Directories are not data; keep their modes independent of the caller's umask.
	find "$stage" -type d -exec chmod 755 {} +
}
