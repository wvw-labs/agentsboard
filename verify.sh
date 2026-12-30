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
# Browser: Playwright-Chromium ist glibc-linked; auf Alpine musl die
# Alpine-Pakete als Ersatz nutzen, sonst Playwright-Browser.
if [ -f /etc/alpine-release ]; then
  if [ ! -x /tmp/chromroot/usr/lib/chromium/chrome ]; then
    echo "(chromium wird nach /tmp/chromroot installiert – einmalig)"
    mkdir -p /tmp/chromroot /tmp/dl /tmp/apkcache
    (cd /tmp && python3 - <<'PYEOF'
import urllib.request, os, subprocess
def parse_index(path):
    pkgs, cur = {}, {}
    for line in open(path, encoding='utf-8', errors='replace'):
        line = line.strip()
        if not line:
            if 'P' in cur: pkgs[cur['P']] = cur
            cur = {}
            continue
        k, _, v = line.partition(':')
        cur[k] = v
    if 'P' in cur: pkgs[cur['P']] = cur
    return pkgs
os.makedirs('/tmp/idx', exist_ok=True)
for repo in ('main', 'community'):
    urllib.request.urlretrieve(f'https://cdn.alpinelinux.org/edge/{repo}/x86_64/APKINDEX.tar.gz', f'/tmp/idx/{repo}.tgz')
    subprocess.run(['tar', 'xzf', f'/tmp/idx/{repo}.tgz', '-C', '/tmp/idx'], check=True)
    os.rename('/tmp/idx/APKINDEX', f'/tmp/idx/{repo}')
main = parse_index('/tmp/idx/main')
comm = parse_index('/tmp/idx/community') if os.path.exists('/tmp/idx/community') else {}
def resolve(name):
    if name in main: return ('main', main[name])
    if name in comm: return ('community', comm[name])
    for repo, idx in (('main', main), ('community', comm)):
        for p, info in idx.items():
            if name in info.get('D', '').split(','):
                return (repo, info)
    return None
seen, queue, tofetch = set(), ['chromium'], []
while queue:
    base = queue.pop(0).split('=')[0].split('>')[0].split('<')[0].split('~')[0]
    if base in seen or base.startswith(('so:', 'cmd:')): continue
    r = resolve(base)
    if not r: continue
    repo, info = r
    seen.add(base)
    tofetch.append((repo, f"{base}-{info['V']}.apk"))
    queue.extend(info.get('D', '').split(','))
os.makedirs('/tmp/dl', exist_ok=True)
for repo, fname in tofetch:
    dest = f'/tmp/dl/{fname}'
    if not os.path.exists(dest):
        urllib.request.urlretrieve(f'https://cdn.alpinelinux.org/edge/{repo}/x86_64/{fname}', dest)
    subprocess.run(['tar', 'xzf', dest, '-C', '/tmp/chromroot'], check=False)
PYEOF
    )
  fi
  export LD_LIBRARY_PATH=/tmp/chromroot/usr/lib:/tmp/chromroot/usr/lib/pulseaudio${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}
  export PLAYWRIGHT_CHROMIUM_EXECUTABLE=/tmp/chromroot/usr/lib/chromium/chrome
  # Fonts für fontconfig sichtbar machen (sonst crasht der Chromium-Renderer bei selects)
  mkdir -p "$HOME/.local/share/fonts"
  cp -rn /tmp/chromroot/usr/share/fonts/* "$HOME/.local/share/fonts/" 2>/dev/null || true
  npx playwright install chromium || true
else
  npx playwright install chromium
fi
npx playwright test
cd ..

echo "== verify.sh OK =="