# Entscheidungen (DECISIONS.md)

Unklarheiten wurden einfach gelöst; hier die Liste:

1. **Key-Ableitung**: Aus dem Projektnamen alle Nicht-Alphanumeriken
   entfernen, grossschreiben, max. 6 Zeichen; bei < 2 Zeichen `1` anhängen.
   Bei Kollision Zahl anhängen (Gesamtlänge ≤ 6).
2. **Task-Nummern**: `next_task_number` wird bei jedem Anlegen erhöht und
   niemals reduziert – Nummern werden nie wiederverwendet.
3. **Priorität „none“**: Neue Tasks ohne explizite Priorität haben
   `priority_id = NULL`, nicht die Priority „none“. „none“ ist eine gewöhnliche
   Prioritätszeile (rank 0) und muss explizit gesetzt werden.
4. **due_date**: Speicherung als UTC-RFC3339; Eingabe/Anzeige im Server-TZ
   (`TZ`), UI liefert `YYYY-MM-DD` (Startpunkt des Tages in Server-TZ).
   Überfällig = `due_date < now` und Lane nicht `is_done`.
5. **Drag & Drop mit Filter**: Client sendet die sichtbare Reihenfolge der
   Ziel-Lane (`ids`); verdeckte Tasks behalten ihre relative Reihenfolge und
   füllen die verbleibenden Positionen in ihren ursprünglichen Regionen.
6. **MCP `update_task`-Leeren-Semantik**: weggelassenes Feld = unverändert;
   `""` bei owner/label/module/priority = leeren; `clear_due_date: true` oder
   `due_date: ""` entfernt das Datum.
7. **MCP-Metadaten-`position`**: bei `delete` = Ziel-Lane-ID, bei `reorder` =
   Zielposition (0-basiert). Im Web-UI getrennte Formulare.
8. **SQLite `SetMaxOpenConns(1)`**: einfachste Garantie gegen
   `database is locked` innerhalb eines Prozesses; zwischen Prozessen
   (Web + stdio-MCP) greift `busy_timeout=10000`.
9. **htmx-Erfolgsmeldung**: Successful-Mutationen setzen den
   `Hx-Refresh`-Response-Header (htmx 2 reloadt die Seite); Fehler rendern
   das Modal mit erhaltenen Eingaben und HTTP 422.
10. **Theme**: Inline-Skript im `<head>` setzt `data-theme` aus
    `localStorage` vor dem ersten Paint (kein Aufblitzen); CSS-Fallback über
    `prefers-color-scheme` wenn nie umgeschaltet wurde.
11. **MCP-HTTP-Session**: offizielle SDK-`StreamableHTTPHandler` mit
    Origin-Prüfung (Origin-Host muss zum Request-Host passen).
12. **Alpine/musl E2E**: Playwrights Chromium ist glibc-linked; es wird
    Alpine-Chromium + libs nach `/tmp/chromroot` extrahiert und via
    `executablePath`/`LD_LIBRARY_PATH` gestartet (siehe verify.sh).
13. **`go run ./cmd/server` ohne Konfiguration** startet mit leerer DB und
    ohne weitere Schritte (Verzeichnis `data/` wird automatisch angelegt).
## MCP-Agent-Rolle (Owner)

- Owner sind global (`settings.global.owners`); jedes Projekt hat eine eigene
  Owner-Liste (`project_owners`), die beim Anlegen aus den globalen Ownern geseedet
  wird und in den Projekteinstellungen per Checkboxen gepflegt wird.
- UI: Owner überall als Select aus der Projekt-Owner-Liste (Task-Modal, Board-Filter),
  kein Freitext-Input mehr.
- MCP-Client schlüpft in die Owner-Rolle: Tool `set_agent(agent)` setzt den Agent
  (stdio: pro Verbindung/Prozess, HTTP: prozessweit); alternativ `agent`-Parameter
  pro Aufruf. `get_tasks(agent?)` liefert die Tasks dieses Owners; `create_task`
  setzt ohne Owner-Parameter den aktuellen Agent als Owner.
- Begründung: das go-sdk stellt dem Tool-Handler keine Session-ID bereit;
  sessiongebundener Agent-Zustand wäre nur über Workarounds sauber machbar.
