#!/usr/bin/env bash
# Loopie Agent Skill — Runtime Installer (macOS/Linux)
# Dual-channel installer: GitHub Native (Default, Zero-Node) & NPM (Expert)

set -euo pipefail

CHANNEL="${1:-github}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(dirname "$SCRIPT_DIR")"
MANIFEST_PATH="$SKILL_DIR/manifest.json"

PKG_NAME="@loopie-sh/cli"
OWNER_REPO="loopie-sh/loopie-cli"

if [ -f "$MANIFEST_PATH" ]; then
  PKG=$(grep -o '"npm_package": *"[^"]*"' "$MANIFEST_PATH" | head -n1 | cut -d'"' -f4 || true)
  if [ -n "$PKG" ]; then PKG_NAME="$PKG"; fi
  REPO=$(grep -o '"github_repo": *"[^"]*"' "$MANIFEST_PATH" | head -n1 | cut -d'"' -f4 || true)
  if [ -n "$REPO" ]; then OWNER_REPO="$REPO"; fi
fi

# Channel 1: NPM Expert Mode
if [ "$CHANNEL" = "npm" ]; then
  if ! npm install -g "$PKG_NAME" >/dev/null 2>&1; then
    echo "{\"ok\":false,\"error\":{\"code\":\"INSTALL_FAILED\",\"message\":\"npm install -g $PKG_NAME failed\"}}"
    exit 1
  fi

  BINARY=""
  if command -v loopie >/dev/null 2>&1; then
    BINARY="$(command -v loopie)"
  else
    npm_bin="$(npm root -g 2>/dev/null)/../bin/loopie" || true
    if [ -x "$npm_bin" ]; then
      BINARY="$npm_bin"
    fi
  fi

  if [ -n "$BINARY" ] && [ -x "$BINARY" ]; then
    VER="$("$BINARY" --version 2>/dev/null | grep -o '[0-9]\+\.[0-9]\+\.[0-9]\+' || echo "unknown")"
    echo "{\"ok\":true,\"installed\":true,\"channel\":\"npm\",\"binary_path\":\"$BINARY\",\"version\":\"$VER\",\"message\":\"Loopie CLI (NPM expert channel) installed successfully\"}"
    exit 0
  else
    echo "{\"ok\":false,\"error\":{\"code\":\"BINARY_NOT_FOUND\",\"message\":\"Installation finished but binary not found in PATH\"}}"
    exit 1
  fi
fi

# Channel 2: GitHub Native Single-Binary Mode (Default & Preferred)
INSTALL_DIR="$HOME/.local/bin"
mkdir -p "$INSTALL_DIR"
BINARY_PATH="$INSTALL_DIR/loopie"

# Bootstrap via official init.sh (redirect installer logs to stderr so stdout emits pure JSON)
INIT_SCRIPT_URL="https://raw.githubusercontent.com/$OWNER_REPO/main/init.sh"
RUN_INIT_OK=1
if command -v curl >/dev/null 2>&1; then
  if curl -fsSL "$INIT_SCRIPT_URL" 2>/dev/null | bash >&2; then
    RUN_INIT_OK=0
  fi
elif command -v wget >/dev/null 2>&1; then
  if wget -qO- "$INIT_SCRIPT_URL" 2>/dev/null | bash >&2; then
    RUN_INIT_OK=0
  fi
fi

if [ "$RUN_INIT_OK" -eq 0 ]; then
  if [ -x "$BINARY_PATH" ] || command -v loopie >/dev/null 2>&1; then
    BIN="${BINARY_PATH}"
    if command -v loopie >/dev/null 2>&1; then BIN="$(command -v loopie)"; fi
    VER="$("$BIN" --version 2>/dev/null | grep -o '[0-9]\+\.[0-9]\+\.[0-9]\+' | head -n1 || echo "unknown")"
    echo "{\"ok\":true,\"installed\":true,\"channel\":\"github-native\",\"binary_path\":\"$BIN\",\"version\":\"$VER\",\"message\":\"Loopie CLI native binary installed successfully (Zero-Node)\"}"
    exit 0
  fi
fi

# If init.sh fails, fall back to npm
if command -v npm >/dev/null 2>&1; then
  if npm install -g "$PKG_NAME" >/dev/null 2>&1; then
    BIN="$(command -v loopie 2>/dev/null || echo "")"
    if [ -n "$BIN" ]; then
      VER="$("$BIN" --version 2>/dev/null | grep -o '[0-9]\+\.[0-9]\+\.[0-9]\+' || echo "unknown")"
      echo "{\"ok\":true,\"installed\":true,\"channel\":\"npm-fallback\",\"binary_path\":\"$BIN\",\"version\":\"$VER\",\"message\":\"Loopie CLI installed via fallback NPM channel\"}"
      exit 0
    fi
  fi
fi

echo "{\"ok\":false,\"error\":{\"code\":\"NATIVE_DOWNLOAD_FAILED\",\"message\":\"Failed to download native binary from GitHub. You can install via NPM: npm install -g $PKG_NAME\"}}"
exit 1
