#!/usr/bin/env bash
# verify.sh – kompletter Nachweis aus frischem Checkout.
set -euo pipefail
cd "$(dirname "$0")"

echo "== gofmt =="
test -z "$(gofmt -l . | grep -v '^e2e/' || true)"

echo "== go vet =="
go vet ./...

echo "== go test =="
go test ./...

echo "== go test -race (wenn C-Compiler vorhanden) =="
if command -v gcc >/dev/null 2>&1; then
  CGO_ENABLED=1 go test -race ./...
else
  echo "SKIP: kein C-Compiler, -race nicht möglich"
fi

echo "== build (CGO_ENABLED=0) =="
CGO_ENABLED=0 go build ./...

echo "== e2e =="
cd e2e
npm ci --no-audit --no-fund
# Browser: auf Alpine das vorinstallierte Chromium (apk-Paket) nutzen,
# sonst den Playwright-Browser.
if [ -f /etc/alpine-release ]; then
  # Chromium ist im Tool-Container vorinstalliert (apk-Paket) — nur den
  # Pfad für Playwright setzen.
  CHROME_BIN="$(command -v chromium-browser || command -v chromium || true)"
  if [ -n "$CHROME_BIN" ]; then
    export PLAYWRIGHT_CHROMIUM_EXECUTABLE="$CHROME_BIN"
  fi
  # Fonts für fontconfig sichtbar machen (sonst crasht der Chromium-Renderer bei selects)
  mkdir -p "$HOME/.local/share/fonts"
  cp -rn /usr/share/fonts/* "$HOME/.local/share/fonts/" 2>/dev/null || true
  npx playwright install chromium || true
else
  npx playwright install chromium
fi
npx playwright test
cd ..

echo "== verify.sh OK =="