#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(dirname "$SCRIPT_DIR")"
MANIFEST_PATH="$SKILL_DIR/manifest.json"

fail_pkg() {
  echo "{\"ok\":false,\"error\":{\"code\":\"INVALID_PACKAGE\",\"message\":\"$1\"}}"
  exit 7
}

[ -f "$MANIFEST_PATH" ] || fail_pkg "manifest.json is missing"

SKILL_VERSION=$(grep -o '"version": *"[^"]*"' "$MANIFEST_PATH" | head -n1 | cut -d'"' -f4 || true)
MIN_VERSION=$(grep -o '"min_version": *"[^"]*"' "$MANIFEST_PATH" | head -n1 | cut -d'"' -f4 || true)

find_binary() {
  # 1. Prefer GitHub standalone native binary path (Zero-Node)
  if [ -x "$HOME/.local/bin/loopie" ]; then
    echo "$HOME/.local/bin/loopie"
    return
  fi
  if [ -x "/usr/local/bin/loopie" ]; then
    echo "/usr/local/bin/loopie"
    return
  fi

  # 2. Check native binary in system PATH
  if command -v loopie >/dev/null 2>&1; then
    command -v loopie
    return
  fi

  # 3. Fallback to global NPM expert channel binary
  local npm_bin
  npm_bin="$(npm root -g 2>/dev/null)/../bin/loopie" || true
  if [ -x "$npm_bin" ]; then
    echo "$npm_bin"
    return
  fi
  echo ""
}

BINARY="$(find_binary)"

test_ready() {
  [ -n "$BINARY" ] && [ -x "$BINARY" ]
}

version_lt() {
  local a="$1" b="$2"
  [ -n "$b" ] || return 1
  local a1 a2 a3 b1 b2 b3
  IFS=. read -r a1 a2 a3 <<EOF
$a
EOF
  IFS=. read -r b1 b2 b3 <<EOF
$b
EOF
  a1="${a1:-0}"; a2="${a2:-0}"; a3="${a3:-0}"
  b1="${b1:-0}"; b2="${b2:-0}"; b3="${b3:-0}"
  if [ "$a1" -ne "$b1" ] 2>/dev/null; then [ "$a1" -lt "$b1" ]; return $?; fi
  if [ "$a2" -ne "$b2" ] 2>/dev/null; then [ "$a2" -lt "$b2" ]; return $?; fi
  if [ "$a3" -ne "$b3" ] 2>/dev/null; then [ "$a3" -lt "$b3" ]; return $?; fi
  return 1
}

get_cli_version() {
  "$BINARY" --version 2>/dev/null | grep -o '[0-9]\+\.[0-9]\+\.[0-9]\+' | head -n1 || echo "unknown"
}

if [ "${1:-}" = "status" ]; then
  if test_ready; then
    VER="$(get_cli_version)"
    MEETS="true"
    NEXT_ACT="ready"
    if [ "$VER" != "unknown" ] && [ -n "$MIN_VERSION" ] && version_lt "$VER" "$MIN_VERSION"; then
      MEETS="false"
      NEXT_ACT="upgrade_required"
    fi
    echo "{\"ok\":true,\"installed\":true,\"binary_path\":\"$BINARY\",\"version\":\"$VER\",\"meets_min_version\":$MEETS,\"skill\":{\"current_version\":\"$SKILL_VERSION\",\"min_cli_version\":\"$MIN_VERSION\"},\"next_action\":\"$NEXT_ACT\"}"
  else
    echo "{\"ok\":true,\"installed\":false,\"meets_min_version\":false,\"skill\":{\"current_version\":\"$SKILL_VERSION\",\"min_cli_version\":\"$MIN_VERSION\"},\"next_action\":\"request_install_consent\"}"
  fi
  exit 0
fi

if [ "${1:-}" = "setup" ]; then
  shift || true
  exec bash "$SCRIPT_DIR/setup.sh" "$@"
fi

if ! test_ready; then
  echo "{\"ok\":false,\"error\":{\"code\":\"CLI_NOT_INSTALLED\",\"message\":\"Run scripts/setup.sh after user approves installation\"}}"
  exit 7
fi

VER="$(get_cli_version)"
if [ "$VER" != "unknown" ] && [ -n "$MIN_VERSION" ] && version_lt "$VER" "$MIN_VERSION"; then
  echo "{\"ok\":false,\"error\":{\"code\":\"CLI_OUTDATED\",\"message\":\"Installed loopie $VER is older than required min_version $MIN_VERSION; run scripts/setup.sh to upgrade\"}}"
  exit 7
fi

exec "$BINARY" "$@"
