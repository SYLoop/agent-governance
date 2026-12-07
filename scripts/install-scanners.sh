#!/usr/bin/env bash
# Installs pinned scanner binaries. Checksums are the upstream release checksums.
set -euo pipefail

dest=${SCANNER_BIN:-/usr/local/bin}
if [[ $# -eq 0 ]]; then
	echo "usage: install-scanners.sh gitleaks|syft|grype ..." >&2
	exit 2
fi
mkdir -p "$dest"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

install_one() {
	local url=$1 sum=$2 archive=$3 bin=$4
	curl -fsSL -o "$tmp/$archive" "$url"
	echo "$sum  $tmp/$archive" | sha256sum -c -
	tar -xzf "$tmp/$archive" -C "$tmp" "$bin"
	install -m 0755 "$tmp/$bin" "$dest/$bin"
}

for name in "$@"; do
	case "$name" in
	gitleaks)
		install_one \
			"https://github.com/gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_x64.tar.gz" \
			"551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb" \
			"gitleaks.tar.gz" "gitleaks"
		;;
	syft)
		install_one \
			"https://github.com/anchore/syft/releases/download/v1.57.2/syft_1.57.2_linux_amd64.tar.gz" \
			"ad92bd3ec1b94a3df01d4d0aec199afa9c42b72e86da436ff5f837914d32706b" \
			"syft.tar.gz" "syft"
		;;
	grype)
		install_one \
			"https://github.com/anchore/grype/releases/download/v0.122.1/grype_0.122.1_linux_amd64.tar.gz" \
			"f1ba7e2917ee1395618de20a98da0aa7c0fb1788927797651047c50502a37538" \
			"grype.tar.gz" "grype"
		;;
	*)
		echo "unknown scanner: $name" >&2
		exit 2
		;;
	esac
done
