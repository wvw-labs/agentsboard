# AgentsBoard

Produktionsreife Kanban-WebApp für Projektmanagement in Go, mit integriertem
MCP-Server (Streamable HTTP + stdio), über den LLMs alle Entitäten verwalten
können.

## Start

```bash
go run ./cmd/server
```

Die App legt bei leerer Datenbank automatisch alles an (Migrationen +
Demo-freier Startzustand). Ohne Flags:

- Web-UI auf `http://127.0.0.1:8080`
- MCP unter `http://127.0.0.1:8080/mcp` (Streamable HTTP)
- SQLite unter `./data/agentsboard.db`

## Flags

| Flag | Default | Beschreibung |
|---|---|---|
| `--addr` | `127.0.0.1:8080` | Listen-Adresse des Webservers |
| `--db` | `$AGENTSBOARD_DB` oder `./data/agentsboard.db` | SQLite-Datei |
| `--mcp` | aus | MCP-Server auf stdio betreiben (nur Protokoll auf stdout, Logs auf stderr) |

Webserver und stdio-MCP können gleichzeitig auf derselben DB-Datei arbeiten
(WAL + busy_timeout).

## Sicherheit / Netzwerk

Es gibt **keine Authentifizierung**. Standardmässig wird nur an `127.0.0.1`
gebunden. Wer das Board im Netz freigeben will, setzt `--addr 0.0.0.0:8080`
hinter einen Reverse-Proxy mit Auth. Cross-Origin-Schreibzugriffe werden
über `http.CrossOriginProtection` bzw. Origin-Prüfung für `/mcp` abgewiesen.

## Docker

```bash
docker build -t agentsboard .
docker run -p 127.0.0.1:8080:8080 -v agentsboard-data:/data agentsboard
# oder:
docker compose up -d
```

Das Image ist zweistufig (Go-Build → Alpine-Runtime, non-root, Healthcheck).
Beim ersten Start füllt `AGENTSBOARD_SEED=1` (per ENV im Image gesetzt) Demo-Daten,
sofern die DB leer ist; abschaltbar mit `AGENTSBOARD_SEED=0` bzw. `--seed` weglassen.
Die SQLite-Datei liegt im Volume `/data` (`AGENTSBOARD_DB=/data/agentsboard.db`).
Port-Binding bewusst auf `127.0.0.1` — die App hat keine Authentifizierung.

## Tests

```bash
go test ./...          # Go-Tests (Service, DB, Web, MCP inkl. stdio-Subprozess und HTTP)
go test -race ./...    # mit CGO-Compiler verfügbar
cd e2e && npm ci && npx playwright install chromium && npx playwright test
./verify.sh            # alles zusammen aus frischem Checkout
```

Die E2E-Tests starten die App selbst (`webServer` in `playwright.config.ts`)
mit temporärer Datenbank und fester Zeitzone `TZ=Europe/Zurich`.

Auf Alpine/musl ohne Root: Playwrights Chromium braucht glibc-Bibliotheken.
 workaround: Alpine-Pakete nach `/tmp/chromroot` extrahieren und
`executablePath` + `LD_LIBRARY_PATH=/tmp/chromroot/usr/lib` setzen (siehe
DECISIONS.md).

## MCP-Konfiguration

### Claude Desktop (stdio, absoluter DB-Pfad)

```json
{
  "mcpServers": {
    "agentsboard": {
      "command": "/pfad/zu/agentsboard/bin/server",
      "args": ["--mcp", "--db", "/home/user/boards/agentsboard.db"]
    }
  }
}
```

Vorher bauen: `CGO_ENABLED=0 go build -o bin/server ./cmd/server`

### Cursor (stdio)

`.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "agentsboard": {
      "command": "/pfad/zu/agentsboard/bin/server",
      "args": ["--mcp", "--db", "/home/user/boards/agentsboard.db"]
    }
  }
}
```

### HTTP (Streamable HTTP)

Wenn der Webserver läuft:

```json
{
  "mcpServers": {
    "agentsboard": {
      "url": "http://127.0.0.1:8080/mcp"
    }
  }
}
```

## Tools

`list_projects`, `create_project`, `update_project`, `delete_project`,
`get_project_board`, `configure_project_metadata` (add/update/delete/reorder
für Lanes, Labels, Module, Prioritäten), `create_task`, `get_task`,
`update_task` (weggelassene Felder bleiben unverändert, `""` leert sie),
`move_task`, `delete_task`, `search_tasks`.

Tasks sind immer über ID **oder** `KEY-n` (z.B. `KAN-3`) ansprechbar.