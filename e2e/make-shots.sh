#!/usr/bin/env bash
# make-shots.sh — reproduzierbare Screenshots für docs/screenshots.
# Holt die Emoji-Font falls fehlt, baut den Server, startet ihn mit Seed,
# fährt shots.js, stoppt den Server.
set -euo pipefail
cd "$(dirname "$0")/.."

PORT="${SHOTS_PORT:-8125}"
DB="/tmp/shots-$$.db"
FONT_DIR="$HOME/.local/share/fonts"
FONT="$FONT_DIR/NotoColorEmoji.ttf"

# 1. Emoji-Font sicherstellen (GitHub-LFS, auto-resolved via raw)
mkdir -p "$FONT_DIR"
if [ ! -s "$FONT" ]; then
  echo "→ lade Noto Color Emoji …"
  curl -sL -o "$FONT" \
    "https://raw.githubusercontent.com/googlefonts/noto-emoji/main/2D/fonts/NotoColorEmoji.ttf"
  fc-cache -f "$FONT_DIR" 2>/dev/null || true
fi
fc-match emoji | grep -qi "noto color" || { echo "Font-Check fehlgeschlagen"; exit 1; }

# 2. Bauen
export PATH="$HOME/go-toolchain/go/bin:$HOME/node/node-v22.14.0-linux-x64-musl/bin:$PATH"
export LD_LIBRARY_PATH="/usr/lib:/usr/lib/pulseaudio${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
go build -o /tmp/ab-shots ./cmd/server

# 3. Server mit Seed starten
rm -f "$DB"
AGENTSBOARD_SEED=1 /tmp/ab-shots --db "$DB" --addr "127.0.0.1:$PORT" &
SRV=$!
trap 'kill $SRV 2>/dev/null; rm -f "$DB"' EXIT
sleep 2

# 4. Screenshots
cd e2e
PLAYWRIGHT_CHROMIUM_EXECUTABLE="${PLAYWRIGHT_CHROMIUM_EXECUTABLE:-/usr/bin/chromium}" \
  SHOTS_BASE="http://127.0.0.1:$PORT" node shots.js

echo "→ fertig: docs/screenshots/"