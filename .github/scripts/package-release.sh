#!/usr/bin/env bash
set -euo pipefail

tag=$1
release=$2
out=$3
if [[ ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo 'Expected a stable release tag (vMAJOR.MINOR.PATCH).' >&2
  exit 1
fi
jq -e --arg tag "$tag" '.tag_name == $tag and .draft == false and .prerelease == false' "$release" >/dev/null
version=${tag#v}
base="https://github.com/lynicis/trbooksearch/releases/download/$tag"
archive="trbooksearch_$version"

digest() {
  jq -er --arg name "$1" '
    [.assets[] | select(.name == $name and .state == "uploaded" and .size > 0) | .digest]
    | if length == 1 and (.[0] | strings | test("^sha256:[a-f0-9]{64}$")) then
        .[0] | ltrimstr("sha256:")
      else error("missing verified digest for " + $name) end
  ' "$release"
}

mac_arm=$(digest "${archive}_darwin_arm64.tar.gz")
mac_amd=$(digest "${archive}_darwin_amd64.tar.gz")
linux_arm=$(digest "${archive}_linux_arm64.tar.gz")
linux_amd=$(digest "${archive}_linux_amd64.tar.gz")
win_arm=$(digest "${archive}_windows_arm64.zip")
win_amd=$(digest "${archive}_windows_amd64.zip")

mkdir -p "$out"
cat > "$out/trbooksearch.rb" <<FORMULA
class Trbooksearch < Formula
  desc "Search and compare Turkish book listings from the terminal"
  homepage "https://github.com/lynicis/trbooksearch"
  version "$version"
  license "MIT"

  on_macos do
    on_arm do
      url "$base/${archive}_darwin_arm64.tar.gz"
      sha256 "$mac_arm"
    end
    on_intel do
      url "$base/${archive}_darwin_amd64.tar.gz"
      sha256 "$mac_amd"
    end
  end

  on_linux do
    on_arm do
      url "$base/${archive}_linux_arm64.tar.gz"
      sha256 "$linux_arm"
    end
    on_intel do
      url "$base/${archive}_linux_amd64.tar.gz"
      sha256 "$linux_amd"
    end
  end

  def install
    bin.install "trbooksearch"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/trbooksearch version")
  end
end
FORMULA

jq -n \
  --arg version "$version" \
  --arg amd_url "$base/${archive}_windows_amd64.zip" --arg amd_hash "$win_amd" \
  --arg arm_url "$base/${archive}_windows_arm64.zip" --arg arm_hash "$win_arm" '
  {
    version: $version,
    architecture: {
      "64bit": {url: $amd_url, hash: $amd_hash},
      arm64: {url: $arm_url, hash: $arm_hash}
    },
    homepage: "https://github.com/lynicis/trbooksearch",
    license: "MIT",
    description: "Search and compare Turkish book listings from the terminal",
    bin: ["trbooksearch.exe"]
  }
' > "$out/trbooksearch.json"
