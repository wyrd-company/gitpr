#!/usr/bin/env bash
# ---
# relationships:
#   validates: release
# ---
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
temporary="$(mktemp -d)"
trap 'rm -rf "$temporary"' EXIT
version=1.2.3
checksums="$temporary/checksums.txt"
for target in darwin_arm64 darwin_x86_64 linux_arm64 linux_x86_64; do
  printf '%s' "$target" > "$temporary/gitpr_${version}_$target.tar.gz"
done
(
  cd "$temporary"
  sha256sum ./*.tar.gz | sed 's|  ./|  |' > "$checksums"
)

# The defaults name the repository this script lives in, whatever the
# environment of the caller.
env -u GITHUB_SERVER_URL -u GITHUB_REPOSITORY \
  bash "$root/scripts/render-homebrew-formula.sh" "$version" "$checksums" "$temporary/gitpr.rb"
awk '/^[[:space:]]*url / {url=$2} /^[[:space:]]*sha256 / {print url, $2}' \
  "$temporary/gitpr.rb" > "$temporary/mapping"
while read -r digest filename; do
  if ! grep -Fxq "\"https://github.com/wyrd-company/gitpr/releases/download/$version/$filename\" \"$digest\"" \
    "$temporary/mapping"; then
    echo "FAIL url/checksum mapping: $filename" >&2
    exit 1
  fi
done < "$checksums"
[[ "$(wc -l < "$temporary/mapping")" -eq 4 ]]
if grep -q '^[[:space:]]*version ' "$temporary/gitpr.rb"; then
  echo "FAIL redundant version statement" >&2
  exit 1
fi
grep -Fq 'shell_output("#{bin}/gitpr --version")' "$temporary/gitpr.rb"
echo "PASS platform URL/checksum mapping and version smoke test"

# A copy of the repository renders URLs under its own repository and the
# release tag the chain names, as the chain's Homebrew smoke test requires.
GITHUB_SERVER_URL=https://github.com GITHUB_REPOSITORY=example-owner/gitpr-copy \
  bash "$root/scripts/render-homebrew-formula.sh" "$version" "$checksums" "$temporary/copy.rb" "staging-$version"
awk '/^[[:space:]]*url / {print $2}' "$temporary/copy.rb" > "$temporary/copy-urls"
[[ "$(wc -l < "$temporary/copy-urls")" -eq 4 ]]
if grep -v '^"https://github.com/example-owner/gitpr-copy/releases/download/staging-1.2.3/gitpr_1.2.3_' "$temporary/copy-urls"; then
  echo "FAIL copy URL is not under the copy's repository and release tag" >&2
  exit 1
fi
grep -Fq 'homepage "https://github.com/example-owner/gitpr-copy"' "$temporary/copy.rb"
if grep -q 'wyrd-company' "$temporary/copy.rb"; then
  echo "FAIL copy formula names wyrd-company" >&2
  exit 1
fi
echo "PASS a copy renders its own repository's URLs"

# Missing or corrupt inputs must fail before replacing the existing output.
for fault in missing corrupt; do
  if [[ "$fault" == missing ]]; then
    sed '/linux_x86_64/d' "$checksums" > "$temporary/bad-checksums.txt"
  else
    sed 's/^[^ ]*/invalid/' "$checksums" > "$temporary/bad-checksums.txt"
  fi
  printf sentinel > "$temporary/output.rb"
  if bash "$root/scripts/render-homebrew-formula.sh" \
    "$version" "$temporary/bad-checksums.txt" "$temporary/output.rb" 2> "$temporary/error"; then
    echo "FAIL $fault checksum accepted" >&2
    exit 1
  fi
  [[ "$(cat "$temporary/output.rb")" == sentinel ]]
  grep -q 'Missing or invalid checksum' "$temporary/error"
  echo "PASS $fault checksum rejects before replacing output"
done
