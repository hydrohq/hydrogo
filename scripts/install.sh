#!/usr/bin/env sh
# Install the hydro CLI on Linux or macOS.
#   curl -fsSL https://github.com/hydrohq/hydrogo/releases/latest/download/install.sh | sh
# Environment: HYDRO_VERSION (default: latest, e.g. v0.10.0), HYDRO_INSTALL_DIR
# (default: /usr/local/bin when writable, else ~/.local/bin),
# HYDRO_INSTALL_GO (1 = install Go automatically if missing, 0 = skip prompt),
# HYDRO_GO_VERSION (default: 1.27.5).
set -eu

repo="hydrohq/hydrogo"
version="${HYDRO_VERSION:-latest}"
go_version="${HYDRO_GO_VERSION:-1.27.5}"

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in linux|darwin) ;; *) echo "unsupported OS: $os (use the Windows installer on Windows)" >&2; exit 1;; esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

install_go_toolchain() {
  target_dir="${HOME}/.local/go"
  archive="go${go_version}.${os}-${arch}.tar.gz"
  url="https://dl.google.com/go/${archive}"
  echo "Downloading Go ${go_version} (${os}/${arch})..."
  curl -fsSL "$url" -o "${tmp}/${archive}"
  expected_go="$(curl -fsSL "${url}.sha256" | tr -d '[:space:]')"
  actual_go="$(sha256_file "${tmp}/${archive}")"
  [ -n "$expected_go" ] && [ "$expected_go" = "$actual_go" ] || { echo "Go checksum mismatch, aborting" >&2; return 1; }

  mkdir -p "${HOME}/.local"
  rm -rf "$target_dir"
  tar -xzf "${tmp}/${archive}" -C "${HOME}/.local"
  if [ -w "$dir" ]; then
    ln -sf "${target_dir}/bin/go" "${dir}/go"
    ln -sf "${target_dir}/bin/gofmt" "${dir}/gofmt"
  fi
  echo "Installed Go ${go_version} to ${target_dir}/bin/go ($("${target_dir}/bin/go" version))"
  case ":$PATH:" in
    *":${target_dir}/bin:"*|*":${dir}:"*) ;;
    *) echo "Add Go to your PATH: export PATH=\"${target_dir}/bin:\$PATH\"" ;;
  esac
}

use_custom_go_path() {
  raw_path="$1"
  [ -n "$raw_path" ] || { echo "No path entered; skipping Go setup."; return 0; }
  if [ -d "$raw_path" ]; then
    if [ -x "${raw_path%/}/go" ]; then
      raw_path="${raw_path%/}/go"
    elif [ -x "${raw_path%/}/bin/go" ]; then
      raw_path="${raw_path%/}/bin/go"
    fi
  fi
  if [ ! -x "$raw_path" ]; then
    echo "Executable go binary not found at: $raw_path" >&2
    return 1
  fi
  ver_out="$("$raw_path" version 2>/dev/null || true)"
  [ -n "$ver_out" ] || { echo "$raw_path is not a valid go binary" >&2; return 1; }
  echo "Using Go: ${ver_out} (${raw_path})"
  if [ -w "$dir" ] && [ ! -e "${dir}/go" ]; then
    ln -sf "$raw_path" "${dir}/go"
  fi
  go_bin_dir="$(dirname "$raw_path")"
  echo "Tip: export PATH=\"${go_bin_dir}:\$PATH\" (or set HYDRO_GO_BIN=\"${raw_path}\")"
}

check_and_offer_go() {
  if command -v go >/dev/null 2>&1; then
    echo "Go toolchain detected: $(go version)"
    return 0
  fi
  for candidate in "${HOME}/.local/go/bin/go" "/usr/local/go/bin/go" "/opt/homebrew/bin/go"; do
    if [ -x "$candidate" ]; then
      echo "Go toolchain found at ${candidate} ($("$candidate" version)), outside current PATH."
      echo "Add it to PATH: export PATH=\"$(dirname "$candidate"):\$PATH\" (or use HYDRO_GO_BIN=\"${candidate}\")"
      return 0
    fi
  done

  echo "Go toolchain not found in PATH (only needed if you compile custom Go plugins with 'hydro build --with')."
  case "${HYDRO_INSTALL_GO:-}" in
    1|true|yes)
      install_go_toolchain
      return 0
      ;;
    0|false|no)
      echo "Skipped Go installation (HYDRO_INSTALL_GO=${HYDRO_INSTALL_GO})."
      return 0
      ;;
  esac

  if [ -n "${CI:-}" ] || [ ! -t 1 ] || [ ! -r /dev/tty ]; then
    echo "Tip: re-run with HYDRO_INSTALL_GO=1 to install Go automatically, or pass --go-bin / HYDRO_GO_BIN to 'hydro build'."
    return 0
  fi

  printf "Choose Go setup: [1] Install Go %s into ~/.local/go  [2] Enter custom Go path  [3] Skip [3]: " "$go_version" >/dev/tty
  IFS= read -r choice </dev/tty || choice=""
  case "$choice" in
    1)
      install_go_toolchain
      ;;
    2)
      printf "Enter path to go binary or its bin directory: " >/dev/tty
      IFS= read -r custom_go </dev/tty || custom_go=""
      use_custom_go_path "$custom_go" || true
      ;;
    *)
      echo "Skipped Go setup. Run 'HYDRO_INSTALL_GO=1' or use 'hydro build --go-bin /path/to/go' later."
      ;;
  esac
}

if [ "$version" = latest ]; then
  version="$(curl -fsSL "https://api.github.com/repos/${repo}/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)"
  [ -n "$version" ] || { echo "could not determine the latest release" >&2; exit 1; }
fi

name="hydrogo_${version}_${os}_${arch}"
base="https://github.com/${repo}/releases/download/${version}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading HydroGo ${version} (${os}/${arch})..."
curl -fsSL "${base}/${name}.tar.gz" -o "${tmp}/${name}.tar.gz"
curl -fsSL "${base}/SHA256SUMS" -o "${tmp}/SHA256SUMS"
expected="$(grep " ${name}.tar.gz\$" "${tmp}/SHA256SUMS" | cut -d' ' -f1)"
actual="$(sha256_file "${tmp}/${name}.tar.gz")"
[ -n "$expected" ] && [ "$expected" = "$actual" ] || { echo "checksum mismatch, aborting" >&2; exit 1; }

tar -xzf "${tmp}/${name}.tar.gz" -C "$tmp"

dir="${HYDRO_INSTALL_DIR:-}"
if [ -z "$dir" ]; then
  if [ -w /usr/local/bin ]; then dir=/usr/local/bin; else dir="$HOME/.local/bin"; fi
fi
mkdir -p "$dir"
install -m 0755 "${tmp}/${name}/hydro" "${dir}/hydro"
echo "Installed ${dir}/hydro"
case ":$PATH:" in
  *":${dir}:"*) ;;
  *) echo "Add ${dir} to your PATH: export PATH=\"${dir}:\$PATH\"" ;;
esac

check_and_offer_go
echo "Next: run 'hydro serve' for instant zero-config start, or 'hydro new mysite --preset saas'"
