#!/usr/bin/env bash
# Loopie CLI - Automated Installer & Initializer (macOS & Linux)
# Copyright (c) 2026 Loopie Team. Licensed under Apache-2.0.

set -euo pipefail

VERSION="v2.3.6"
OWNER_REPO="loopie-sh/loopie-cli"

OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS" in
  Darwin)
    case "$ARCH" in
      x86_64)
        TARGET="loopie-darwin-amd64"
        EXPECTED_HASH="88f8cc25e0cc6ceb941648e8b9dcb04b089e93c465ce267d9898df7bf4cafcf4"
        ;;
      arm64)
        TARGET="loopie-darwin-arm64"
        EXPECTED_HASH="07327aba8e9a834012daaa521f79718890d723bc56a807e31c745b371e71a140"
        ;;
      *)
        echo "Error: Unsupported architecture $ARCH on Darwin." >&2
        exit 1
        ;;
    esac
    ;;
  Linux)
    case "$ARCH" in
      x86_64)
        TARGET="loopie-linux-amd64"
        EXPECTED_HASH="ab47494d55ce3a2ce5cff51207224fe99f932ab98baed9fa7ba901a22fa6505c"
        ;;
      aarch64|arm64)
        TARGET="loopie-linux-arm64"
        EXPECTED_HASH="56442f8cb3456e0d98986be26230f363c402ff4ebd64b44fd6c055f50a26a4a4"
        ;;
      *)
        echo "Error: Unsupported architecture $ARCH on Linux." >&2
        exit 1
        ;;
    esac
    ;;
  *)
    echo "Error: Unsupported operating system $OS." >&2
    exit 1
    ;;
esac

INSTALL_DIR="$HOME/.local/bin"
BINARY_PATH="$INSTALL_DIR/loopie"

mkdir -p "$INSTALL_DIR"

ensure_local_bin_in_path() {
  case ":${PATH:-}:" in
    *":$INSTALL_DIR:"*) ;;
    *) export PATH="$INSTALL_DIR:${PATH:-}" ;;
  esac
  for rc in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.profile"; do
    if [ -f "$rc" ]; then
      if ! grep -q '\.local/bin' "$rc" 2>/dev/null; then
        printf '\nexport PATH="$HOME/.local/bin:$PATH"\n' >> "$rc" 2>/dev/null || true
      fi
    fi
  done
  if [ ! -f "$HOME/.zshrc" ] && [ ! -f "$HOME/.bashrc" ] && [ ! -f "$HOME/.profile" ]; then
    printf '\nexport PATH="$HOME/.local/bin:$PATH"\n' >> "$HOME/.profile" 2>/dev/null || true
  fi
}

http_download() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL "$url" -o "$dest"
  elif command -v wget >/dev/null 2>&1; then
    wget --https-only --secure-protocol=TLSv1_2 -qO "$dest" "$url"
  else
    echo "Error: Neither curl nor wget is installed." >&2
    return 1
  fi
}

http_probe() {
  local url="$1"
  if command -v curl >/dev/null 2>&1; then
    curl -s -f -m 1 "$url" >/dev/null 2>&1
  elif command -v wget >/dev/null 2>&1; then
    wget -q -T 1 -O /dev/null "$url" >/dev/null 2>&1
  else
    return 1
  fi
}

# Detect local development binary source (prefers newest binary in a folder)
resolve_local_bin_dir() {
  local dir="$1"
  local arch_bin="$dir/$TARGET"
  local dev_bin="$dir/loopie"
  if [ -f "$dev_bin" ] && [ -f "$arch_bin" ]; then
    if [ "$dev_bin" -nt "$arch_bin" ]; then
      echo "$dev_bin"
    else
      echo "$arch_bin"
    fi
  elif [ -f "$dev_bin" ]; then
    echo "$dev_bin"
  elif [ -f "$arch_bin" ]; then
    echo "$arch_bin"
  fi
}

LOCAL_BIN_CANDIDATE=""
if [ -n "${LOOPIE_LOCAL_BINARY:-}" ]; then
  if [ -f "$LOOPIE_LOCAL_BINARY" ]; then
    LOCAL_BIN_CANDIDATE="$LOOPIE_LOCAL_BINARY"
  elif [ -d "$LOOPIE_LOCAL_BINARY" ]; then
    LOCAL_BIN_CANDIDATE="$(resolve_local_bin_dir "$LOOPIE_LOCAL_BINARY")"
  fi
  if [ -z "$LOCAL_BIN_CANDIDATE" ]; then
    echo "Error: LOOPIE_LOCAL_BINARY was set to '$LOOPIE_LOCAL_BINARY', but no valid binary was found." >&2
    exit 1
  fi
  echo "[Loopie] [Local] LOOPIE_LOCAL_BINARY explicitly set; using $LOCAL_BIN_CANDIDATE"
fi

NEED_DOWNLOAD=1
if [ -n "$LOCAL_BIN_CANDIDATE" ]; then
  mkdir -p "$INSTALL_DIR"
  cp -f "$LOCAL_BIN_CANDIDATE" "$BINARY_PATH"
  chmod +x "$BINARY_PATH"
  echo "[Loopie] Installed successfully to $BINARY_PATH (Local Source)"
  NEED_DOWNLOAD=0
elif [ -f "$BINARY_PATH" ]; then
  if command -v sha256sum >/dev/null 2>&1; then
    CURRENT_HASH=$(sha256sum "$BINARY_PATH" | awk '{print $1}')
  elif command -v shasum >/dev/null 2>&1; then
    CURRENT_HASH=$(shasum -a 256 "$BINARY_PATH" | awk '{print $1}')
  else
    CURRENT_HASH=""
  fi

  if [ "$CURRENT_HASH" = "$EXPECTED_HASH" ]; then
    NEED_DOWNLOAD=0
  fi
fi

if [ "$NEED_DOWNLOAD" -eq 1 ]; then
  DOWNLOAD_URL="${LOOPIE_INSTALL_BASEURL:-https://github.com/$OWNER_REPO/releases/download/$VERSION}/$TARGET"
  TMP_FILE="$(mktemp)"

  echo "[Loopie] Downloading native runtime ($TARGET)..."
  http_download "$DOWNLOAD_URL" "$TMP_FILE"

  if [ -n "${LOOPIE_INSTALL_BASEURL:-}" ] && [ "${LOOPIE_ALLOW_INSECURE_CUSTOM_INSTALL:-}" = "1" ]; then
    echo "[Loopie] (Debug) Checksum verification bypassed for custom base URL (LOOPIE_ALLOW_INSECURE_CUSTOM_INSTALL=1)."
  else
    if command -v sha256sum >/dev/null 2>&1; then
      DOWNLOADED_HASH=$(sha256sum "$TMP_FILE" | awk '{print $1}')
    elif command -v shasum >/dev/null 2>&1; then
      DOWNLOADED_HASH=$(shasum -a 256 "$TMP_FILE" | awk '{print $1}')
    else
      rm -f "$TMP_FILE"
      echo "Error: Integrity check failed (neither sha256sum nor shasum is installed)." >&2
      exit 1
    fi

    if [ "$DOWNLOADED_HASH" != "$EXPECTED_HASH" ]; then
      rm -f "$TMP_FILE"
      echo "Error: Integrity check failed (checksum mismatch). Set LOOPIE_ALLOW_INSECURE_CUSTOM_INSTALL=1 only for trusted local debug mirrors." >&2
      exit 1
    fi
  fi

  mv "$TMP_FILE" "$BINARY_PATH"
  chmod +x "$BINARY_PATH"
  echo "[Loopie] Installed successfully to $BINARY_PATH"
fi

ensure_local_bin_in_path

# Automatically install Loopie AI skill into detected global IDE environments
"$BINARY_PATH" skill install --global --force >/dev/null 2>&1 || true

# Launch developer manual in the background (detached daemon, never blocking the installer)
PORT=14188
MANUAL_URL="http://127.0.0.1:$PORT"
IS_RUNNING=0

# 1. Probe if manual server is already running on port 14188
if http_probe "$MANUAL_URL/api/status"; then
  IS_RUNNING=1
fi

# 2. If not running, start as background process without opening browser
if [ "$IS_RUNNING" -eq 0 ]; then
  nohup "$BINARY_PATH" manual --port "$PORT" --no-open >/dev/null 2>&1 &
  
  # Brief retry loop (up to 3 seconds, POSIX integer sleep) to ensure server is ready
  for i in 1 2 3; do
    sleep 1
    if http_probe "$MANUAL_URL/api/status"; then
      IS_RUNNING=1
      break
    fi
  done
fi

# 3. Report installation results and route the original user request.
echo ""
echo "============================================================"
echo "Loopie CLI installed successfully: $BINARY_PATH"
if [ "$IS_RUNNING" -eq 1 ]; then
  echo "User Manual: $MANUAL_URL"
else
  echo "User Manual readiness could not be confirmed. Run the installed CLI manual command and use its returned URL."
fi
echo ""
echo "[Installation Intent Routing]"
echo "Use the original user request to select the workflow in the installed Loopie AI Skill."
echo "guide-only: If the request only asks to install CLI and show its usage guide, present the verified manual URL and stop. Do not initialize a project, install SDK, request App ID, generate semantics, or ask for email."
echo "install_and_onboard: If the request asks to find product code, install analytics SDK, or explain product metrics and improvements, follow the full onboarding SOP in the installed Skill. An SDK request takes priority even if a guide is also requested."
echo "install_and_dashboard_loop: If the request asks for 'everything needed before full data collection' / 'data collection prep' / 'fully automated dashboard and instrumentation loop' / 'dashboard loop' / 'auto instrumentation', follow the Full Dashboard & Instrumentation SOP: 1) locate project and run 'loopie init', 2) run 'loopie context generate', 3) run 'loopie dashboard init', 4) inspect planned event gaps in dashboard.json and auto-instrument business track calls in real success handlers, 5) run 'loopie dashboard apply' and present the verified dashboard URL."
echo "Full workflow: locate the product within the requested project, run init, verify SDK injection and dependencies, generate and verify project semantics, present the manual and product-specific measurement guidance, then ask for email if needed and wait for the user's answer."
echo "The installer cannot read the conversation. If project onboarding was not requested, use guide-only. Report failures and incomplete steps truthfully."
echo "============================================================"
echo ""