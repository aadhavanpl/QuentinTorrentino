#!/usr/bin/env bash
# Builds everything a release needs into dist/: a tarball per platform,
# checksums.txt, and the Homebrew formula that points at them.
# Usage: scripts/release.sh 0.1.0
set -euo pipefail

version="${1:-}"
if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "usage: $0 MAJOR.MINOR.PATCH" >&2
  exit 1
fi

cd "$(dirname "$0")/.."
rm -rf dist
mkdir dist

for platform in darwin-arm64 darwin-amd64 linux-arm64 linux-amd64; do
  CGO_ENABLED=0 GOOS="${platform%-*}" GOARCH="${platform#*-}" \
    go build -trimpath -ldflags="-s -w" -o dist/qt .
  tar -czf "dist/qt-$platform.tar.gz" -C dist qt -C .. LICENSE
  rm dist/qt
done

cd dist
if command -v sha256sum >/dev/null; then
  sha256sum qt-*.tar.gz > checksums.txt
else
  shasum -a 256 qt-*.tar.gz > checksums.txt
fi

sha() { awk -v file="qt-$1.tar.gz" '$2 == file { print $1 }' checksums.txt; }
url="https://github.com/aadhavanpl/QuentinTorrentino/releases/download/v$version"

cat > quentin-torrentino.rb <<RUBY
class QuentinTorrentino < Formula
  desc "Very simple BitTorrent client for the terminal"
  homepage "https://github.com/aadhavanpl/QuentinTorrentino"
  license "MIT"

  on_macos do
    on_arm do
      url "$url/qt-darwin-arm64.tar.gz"
      sha256 "$(sha darwin-arm64)"
    end
    on_intel do
      url "$url/qt-darwin-amd64.tar.gz"
      sha256 "$(sha darwin-amd64)"
    end
  end

  on_linux do
    on_arm do
      url "$url/qt-linux-arm64.tar.gz"
      sha256 "$(sha linux-arm64)"
    end
    on_intel do
      url "$url/qt-linux-amd64.tar.gz"
      sha256 "$(sha linux-amd64)"
    end
  end

  def install
    bin.install "qt"
  end

  test do
    assert_match "download this torrent", shell_output("#{bin}/qt -h")
  end
end
RUBY
