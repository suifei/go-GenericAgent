#!/usr/bin/env bash
# scripts/install-macos.sh — macOS installer for go-GenericAgent.
# Mirrors assets/install-macos-app.sh.
#
# Builds the go-GenericAgent binary and adds it to the user's PATH.
# Usage: bash scripts/install-macos.sh

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

echo ""
echo "  ╔══════════════════════════════════════════╗"
echo "  ║      go-GenericAgent macOS Installer            ║"
echo "  ╚══════════════════════════════════════════╝"
echo ""
echo "  Project directory: $PROJECT_DIR"
echo ""

# Check Go
if ! command -v go &>/dev/null; then
  echo "  [!] Go is not installed. Get it from https://go.dev/dl/"
  exit 1
fi

GO_VER=$(go version)
echo "  Go: $GO_VER"

# Build
echo ""
echo "  Building go-GenericAgent..."
cd "$PROJECT_DIR"
go build -o go-GenericAgent ./cmd/go-GenericAgent/...
echo "  [✓] Build complete: $PROJECT_DIR/go-GenericAgent"

# PATH setup
SHELL_RC=""
case "${SHELL:-}" in
  *zsh)  SHELL_RC="$HOME/.zshrc" ;;
  *bash) SHELL_RC="$HOME/.bashrc" ;;
esac

EXPORT_LINE="export PATH=\"\$PATH:$PROJECT_DIR:$PROJECT_DIR/scripts\""

if [[ -n "$SHELL_RC" ]]; then
  if grep -qF "$PROJECT_DIR" "$SHELL_RC" 2>/dev/null; then
    echo "  [✓] PATH already configured in $SHELL_RC"
  else
    read -r -p "  Add $PROJECT_DIR to PATH in $SHELL_RC? (Y/n): " yn
    if [[ "${yn:-Y}" =~ ^[Yy] ]]; then
      echo "" >> "$SHELL_RC"
      echo "# go-GenericAgent" >> "$SHELL_RC"
      echo "$EXPORT_LINE" >> "$SHELL_RC"
      echo "  [✓] Added to $SHELL_RC"
      echo "  Run: source $SHELL_RC  (or open a new terminal)"
    fi
  fi
fi

echo ""
echo "  ────────────────────────────────────────────"
echo "  Installation complete!"
echo ""
echo "  After sourcing your shell config, you can use:"
echo "    go-GenericAgent          # start CLI agent"
echo "    ga list           # list all sub-commands (after new terminal)"
echo "  ────────────────────────────────────────────"
