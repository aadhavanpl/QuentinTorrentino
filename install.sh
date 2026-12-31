#!/usr/bin/env bash
# Installs the latest release of qt into ~/.local/bin.
# Set QT_INSTALL_DIR to install somewhere else.
set -euo pipefail

fail() {
  echo "error: $1" >&2
  exit 1
}

# Everything runs from main, so a partial download of this script does nothing
main() {
  local releases="https://github.com/aadhavanpl/QuentinTorrentino/releases/latest/download"
  local dir="${QT_INSTALL_DIR:-$HOME/.local/bin}"
  local os arch file expected actual

  case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail "only macOS and Linux are supported" ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "unsupported processor: $(uname -m)" ;;
  esac
  file="qt-$os-$arch.tar.gz"

  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT

  echo "Downloading $file"
  curl -fsSL "$releases/$file" -o "$tmp/$file" || fail "could not download $file"
  curl -fsSL "$releases/checksums.txt" -o "$tmp/checksums.txt" || fail "could not download the checksums"

  expected="$(awk -v file="$file" '$2 == file { print $1 }' "$tmp/checksums.txt")"
  if command -v sha256sum >/dev/null; then
    actual="$(sha256sum "$tmp/$file")"
  else
    actual="$(shasum -a 256 "$tmp/$file")"
  fi
  actual="${actual%% *}"
  if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
    fail "the checksum of $file does not match, so nothing was installed"
  fi

  tar -xzf "$tmp/$file" -C "$tmp" qt
  mkdir -p "$dir"
  install -m 755 "$tmp/qt" "$dir/qt"
  echo "Installed qt to $dir/qt"

  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      echo
      echo "$dir is not in your PATH. Add this line to your shell profile:"
      echo "  export PATH=\"$dir:\$PATH\""
      ;;
  esac
}

main "$@"
