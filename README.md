# AgentsBoard

Produktionsreife Kanban-WebApp für Projektmanagement in Go, mit integriertem
MCP-Server (Streamable HTTP + stdio), über den LLMs alle Entitäten verwalten
können.

![Dashboard](docs/screenshots/dashboard.png)

![Board](docs/screenshots/board.png)

![Task-Modal](docs/screenshots/task-modal.png)

![Einstellungen](docs/screenshots/settings.png)

## Warum AgentsBoard?

**Das Kanban-Board, das für Agenten gebaut wurde — und für Menschen, die
Agenten trauen.**

- **Ein Board, zwei Welten**: Web-UI für Menschen, MCP-Server für LLM-Agenten.
  Dieselben Daten, dieselbe Wahrheit, keine Double-Entry-Buchhaltung.
- **Rollen aus der URL**: `/mcp?agent=mira` liefert das Agent-Toolset und
  bindet die Session an diesen Owner — ein Agent kann nachweislich nur
  seine eigenen Tasks anfaassen (Board und Suche bleiben fuer alle lesbar).
  `/mcp` ohne Parameter: das volle Orchestrator-Toolset.
  **Achtung:** Die Bindung ist keine Authentifizierung — der Client waehlt
  den URL-Parameter selbst. Wer `?agent=bob` setzt, ist fuer das Board `bob`.
- **Markdown als Austauschformat**: Jede Projekt-Lane als eine Markdown-Datei —
  diff- und merge-fähig, in Git versionierbar, von Agenten UND Menschen lesbar.
  Feldtrenner `§`, Beschreibung mit `Titel: Beschreibung`.
- **Live ohne Reload**: SSE pusht jede Mutation in alle offenen Boards —
  Agent-Änderung erscheint, während der Mensch zuschaut.
- **Export/Import im UI**: Projekt-Settings haben einen ⬇ Export-Knopf
  (Markdown-Download); das New-Project-Modal nimmt eine Markdown-Datei an —
  optional mit „Überschreiben" (bestehendes Projekt annehmen) oder
  „Umbenennen" (neuer Key bei Kollision).
- **Lane-Focus**: ⤢ in jedem Lane-Header bläst eine Lane auf die volle
  Breite, nochmal Klick retour — überlebt Live-Refreshes.
- **Agent-Verwaltung**: globale Agent-Namen (je eigene MCP-URL mit
  `?agent=<name>`, Copy-Button) + Projekt-Zuweisung; Entfernen nur mit
  Übertragung offener Tasks auf einen anderen Agenten (Modal).
- **Null Dependencies**: Go-Binary + SQLite + Vanilla-CSS. Ein Container, ein
  Volume, kein npm, kein Framework, kein Build-Schmerz.
- **Keine Auth, kein Blödsinn**: LAN-Tool für Teams, die sich trauen. Wer es
  ins Netz stellt, stellt es absichtlich offen.

## Gebaut von einer KI

Das komplette AgentsBoard — Backend, Web-UI, MCP-Server, Tests und diese
Dokumentation — wurde von der KI **„Qwen4 35B A3B"** erstellt: Architektur,
Code, i18n, SSE-Live-Updates, Fix-Lane-Workflow, Test-Suiten (Go + Playwright-E2E)
und Screenshots. Ein Mensch hat nur die Anforderungen gestellt und das
Ergebnis abgenommen.

## Features

- **Kanban-Board** mit fixem 5-Lane-Workflow: **Backlog** (immer erste Lane,
  zählt nicht als „offen“) → Offen → In Arbeit → Review → Abgeschlossen.
  Alle Lanes sind fix, nicht löschbar, keine Custom-Lanes. Lane = Status:
  Drag & Drop (oder Select im Task-Modal) ändert den Status.
- **Live-Updates** via SSE (`GET /events`, gleicher Port): Jede Mutation —
  ob per UI oder per MCP-Agent — aktualisiert offene Boards sofort
  (EventSource + 5s-Polling-Fallback).
- **MCP-Server** für LLM-Agents: Tasks anlegen/ändern/verschieben, eigene
  Agent-Rolle (`set_agent`). Rollen per URL-Parameter: `/mcp?agent=<name>`
  liefert das Agent-Toolset und bindet die Session an diesen Owner
  (schreiben nur auf eigene Tasks; Board/Suche bleiben lesbar);
  `/mcp` ohne Parameter das volle Orchestrator-Toolset. Die Bindung ist
  keine Authentifizierung: der Client wählt den Parameter selbst.
- **Skills** für die Rollen: `agentsboard-orchestrator` und
  `agentsboard-agent` (Claude-kompatible SKILL.md mit Workflow- und
  Result-Konventionen).
- **Task-Felder**: Beschreibung (255), Owner, Label, Modul, Priorität,
  Fälligkeit, Lane/Status und **Result** (Freitext-Textarea fürs Ergebnis).
- **Mehrsprachig**: Deutsch/Englisch, umschaltbar in den globalen Settings
  (`Sprache`); alle UI-Texte übersetzt.
- **Owner-Verwaltung**: globale Owner-Liste + aktivierbare Owner pro Projekt.
- Keine externen Frontend-Dependencies: Vanilla-CSS, HTMX + SortableJS
  (vendored), reines Go-Backend, SQLite.

## Start

```bash
go run ./cmd/server
```

Die App legt bei leerer Datenbank automatisch das komplette Schema an
(reine CREATE-Statements, idempotent). Ohne Flags:

- Web-UI auf `http://localhost:8080`
- MCP unter `http://localhost:8080/mcp` (Streamable HTTP)
- SSE-Live-Updates unter `http://localhost:8080/events`
- SQLite unter `./data/agentsboard.db`

## Flags

| Flag | Default | Beschreibung |
|---|---|---|
| `--addr` | `0.0.0.0:8080` | Listen-Adresse des Webservers |
| `--allowed-hosts` | (leer) | Zusätzliche erlaubte Host-Header (Kommaliste); immer erlaubt: localhost, IP-Literale, host.docker.internal |
| `--db` | `$AGENTSBOARD_DB` oder `./data/agentsboard.db` | SQLite-Datei |
| `--mcp` | aus | MCP-Server auf stdio betreiben (nur Protokoll auf stdout, Logs auf stderr) |

Webserver und stdio-MCP können gleichzeitig auf derselben DB-Datei arbeiten
(WAL + busy_timeout).

## Sicherheit / Netzwerk

Es gibt **keine Authentifizierung**. Standardmässig wird an alle Interfaces
gebunden (`0.0.0.0:8080`) — das Board ist ein LAN-Tool. Gegen DNS-Rebinding
schützt die Host-Allowlist: erlaubt sind `localhost`, IP-Literale (LAN/Docker)
und `host.docker.internal`; eigene Domain per `--allowed-hosts` freischalten.
Wer ans öffentliche Netz will, stellt einen Reverse-Proxy mit Auth davor.
Cross-Origin-Schreibzugriffe werden über `http.CrossOriginProtection` bzw.
Origin-Prüfung für `/mcp` abgewiesen.

## Docker

```bash
docker build -t agentsboard .
docker run -p 8080:8080 -v agentsboard-data:/data agentsboard
# oder:
docker compose up -d
```

Das Image ist zweistufig (Go-Build → Alpine-Runtime, non-root, Healthcheck).
Beim ersten Start füllt `AGENTSBOARD_SEED=1` (per ENV im Image gesetzt) Demo-Daten,
sofern die DB leer ist; abschaltbar mit `AGENTSBOARD_SEED=0` bzw. `--seed` weglassen.
Die SQLite-Datei liegt im Volume `/data` (`AGENTSBOARD_DB=/data/agentsboard.db`).
Port-Mapping auf `0.0.0.0:8080` — die App hat keine Authentifizierung, sie ist
für das LAN gedacht. Im Container lauscht sie auf `0.0.0.0:8080`.

## Export / Import als Markdown

Jedes Projekt lässt sich als Markdown exportieren und wieder importieren —
Versionierbar, diff- und merge-fähig:

```bash
curl -O http://127.0.0.1:8080/projects/TAPLIS/export   # oder MCP export_project_markdown
```

```md
# Taplist Manager

Menü- & Zapfanlagen-Verwaltung für die Bar

## In Arbeit

- [+] MOBILE-2 § 2027-01-21 § @carol § task/backend/medium — Push-Notifications einbauen
  - result: FCM + APNs integriert, Rollout startet
```

Im UI: ⬇ Export in den Projekt-Settings; Import über das Datei-Feld im
New-Project-Modal (mit Überschreiben-Checkbox). Zeilengrammatik:
`- [marker] KEY § due § @owner § label § modul § priorität: Beschreibung`
(feste §-Slots; der Doppelpunkt lebt nur in der Beschreibung als
"Titel: Beschreibung"),
Marker `[-]` Backlog, `[ ]` Offen, `[+]` In Arbeit, `[~]` Review, `[x]`
Abgeschlossen; `- result:` als eingerückter Unterpunkt. Import (`import_project_markdown`):
bestehende Keys werden aktualisiert, neue Zeilen angelegt, nicht erwähnte Tasks
bleiben unangetastet.

## CI & Release

GitHub-Pipeline (`.github/workflows/ci.yml`): bei jedem Push/PR laufen
Go-Tests und die E2E-Suite; ein Tag wie `0.0.1` (`0.*`/`v*`) baut zusätzlich
statische Linux-Binaries (amd64/arm64), ein Multi-Arch-Docker-Image für
`ghcr.io` und legt einen GitHub-Release mit allen Assets an. Nötig ist nur
die Repo-Einstellung „Workflow permissions: Read and write" — kein Extra-Token.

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

### Rollen per URL-Parameter

- `/mcp` — Orchestrator: alle 21 Tools (Projekte, Metadaten, Global-Settings,
  Archivieren, Löschen, Markdown-Import).
- `/mcp?agent=mira` — Agent: 12 Tools (Queue, Tasks anlegen/ändern/bewegen,
  Board lesen) + Session-Bindung: Aufrufe mit fremdem `agent`-Namen (auch
  `set_agent`) scheitern; geschrieben wird nur auf eigene Tasks (Board
  und Suche bleiben lesbar). Die Bindung ist keine Authentifizierung —
  der Client wählt den URL-Parameter selbst.

Die zugehörigen Rollen-Prompts liegen als Skills vor
(`agentsboard-orchestrator`, `agentsboard-agent`).

## Tools

**Superadmin (21):** `list_projects`, `create_project`, `update_project`,
`delete_project`, `archive_project`, `get_project_board`,
`export_project_markdown`, `import_project_markdown`,
`configure_project_metadata` (add/update/delete/reorder für Labels,
Module, Prioritäten; Lanes sind fix), `create_task`, `get_task`, `update_task`
(weggelassene Felder bleiben unverändert, `""` leert sie; inkl. `result`),
`move_task`, `delete_task`, `search_tasks`, `get_global_settings`,
`update_global_settings` (Sektionen owners/labels/modules/priorities/
sprache via `language`), `set_agent`, `get_tasks`, `agent_get_tasks`,
`agent_get_task`.

**Agent (12):** `list_projects`, `get_project_board`, `export_project_markdown`,
`create_task`, `get_task`, `update_task`, `move_task`, `search_tasks`,
`set_agent`, `get_tasks`, `agent_get_tasks`, `agent_get_task`.

Tasks sind immer über ID **oder** `KEY-n` (z.B. `KAN-3`) ansprechbar.
Fixe Lanes (Backlog + Offen/In Arbeit/Review/Abgeschlossen) können nicht
gelöscht oder umbenannt werden; `lane` akzeptiert die Lane-Namen (z.B. `Backlog`).