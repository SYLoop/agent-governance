#!/usr/bin/env bash
# Installs the pinned IaC tools. Checksums are the upstream release checksums.
set -euo pipefail

dest=${SCANNER_BIN:-/usr/local/bin}
mkdir -p "$dest"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

install_archive() {
  local url=$1 sum=$2 archive=$3 bin=$4
  curl -fsSL -o "$tmp/$archive" "$url"
  echo "$sum  $tmp/$archive" | sha256sum -c -
  case "$archive" in
  *.zip) unzip -q -o "$tmp/$archive" -d "$tmp/unpack" ;;
  *.tar.gz) tar -xzf "$tmp/$archive" -C "$tmp/unpack" ;;
  *)
    echo "unknown archive: $archive" >&2
    exit 2
    ;;
  esac
  install -m 0755 "$tmp/unpack/$bin" "$dest/$(basename "$bin")"
}

if [[ $# -eq 0 ]]; then
  set -- tofu terragrunt tflint trivy helm
fi

for name in "$@"; do
  rm -rf "$tmp/unpack"
  mkdir -p "$tmp/unpack"
  case "$name" in
  tofu)
    install_archive \
      "https://github.com/opentofu/opentofu/releases/download/v1.13.11/tofu_1.13.11_linux_amd64.zip" \
      "3bbd03884e96daa05e11c94ae3d785ba4506d945993c636868eb9b847e3298ba" \
      "tofu.zip" "tofu"
    ;;
  terragrunt)
    curl -fsSL -o "$tmp/terragrunt" "https://github.com/gruntwork-io/terragrunt/releases/download/v1.2.4/terragrunt_linux_amd64"
    echo "333353b0cf5de257062f8794028f6dafe3c321782776b3ae8462954afa740bf7  $tmp/terragrunt" | sha256sum -c -
    install -m 0755 "$tmp/terragrunt" "$dest/terragrunt"
    ;;
  tflint)
    install_archive \
      "https://github.com/terraform-linters/tflint/releases/download/v0.66.0/tflint_linux_amd64.zip" \
      "22be11cadc25cd02401e94c0ccc91aa63467debb8485c2a755d98f4c0a9d1e2e" \
      "tflint.zip" "tflint"
    ;;
  trivy)
    install_archive \
      "https://github.com/aquasecurity/trivy/releases/download/v0.77.0/trivy_0.77.0_Linux-64bit.tar.gz" \
      "c9504e6ff8184b91e8e7266c84ad8538f76347f1e5488e07cb083855883cd9a6" \
      "trivy.tar.gz" "trivy"
    ;;
  helm)
    install_archive \
      "https://get.helm.sh/helm-v3.16.4-linux-amd64.tar.gz" \
      "fc307327959aa38ed8f9f7e66d45492bb022a66c3e5da6063958254b9767d179" \
      "helm.tar.gz" "linux-amd64/helm"
    ;;
  *)
    echo "unknown tool: $name" >&2
    exit 2
    ;;
  esac
done
