// Package seed füllt eine leere Datenbank mit Demo-Daten: ein Projekt
// „AgentsBoard" mit 32 Tasks über alle fünf Lanes, alle Label, Module und
// Prioritäten, jeden Default-Agenten mit mindestens zwei Tasks, Fälligkeiten
// (überfällig, heute, Zukunft, keine), Resultaten und Subtask-Schritten -
// alle Features also sichtbar.
package seed

import (
	"context"
	"fmt"

	"agentsboard/internal/service"
)

// demoMarkdown ist das Import-Format (siehe ExportMarkdown): feste §-Slots
// key § due § @owner § label § modul § prio § Titel, Subtask-Schritte als
// 4-Spaces-Eingerückte Zeilen, Resultate als „  - result:"-Block.
const demoMarkdown = `# Nimbus

Echtzeit-Sync für Teams - Dateien, Aufgaben und Chat an einem Ort.

## Backlog

- [ ] NIMBUS-1 §  § @mira § feature § frontend § medium § Offline-Modus
- [ ] NIMBUS-2 §  § @james § feature § backend § low § Versionierung
- [ ] NIMBUS-3 §  § @bonsai § feature § frontend § low § Team-Verwaltung
- [ ] NIMBUS-4 §  § @picasso § feature § backend § medium § API
- [ ] NIMBUS-5 §  § @mira § feature § backend § low § Audit-Log
- [ ] NIMBUS-6 §  § @james § feature § backend § low § SSO

## Offen

- [ ] NIMBUS-7 § 2027-01-20 § @bonsai § feature § frontend § high § Mobile App
- [ ] NIMBUS-8 § 2027-02-01 § @picasso § feature § frontend § medium § Desktop Client
- [ ] NIMBUS-9 § 2027-01-15 § @james § feature § database § medium § Volltextsuche
- [ ] NIMBUS-10 § 2027-02-10 § @mira § feature § backend § low § Benachrichtigungen
- [ ] NIMBUS-11 §  § @bonsai § feature § frontend § low § Board-Vorlagen

## In Arbeit

- [ ] NIMBUS-12 § 2027-01-08 § @james § feature § frontend § high § Echtzeit-Zusammenarbeit
    - [x] Präsenz
    - [ ] Konflikt-Erkennung
  - result: Präsenz läuft, Konflikt offen
- [ ] NIMBUS-13 §  § @picasso § feature § backend § high § Datei-Upload
    - [x] Upload
    - [ ] Resume
  - result: Upload läuft, Resume offen
- [ ] NIMBUS-14 § 2026-12-30 § @mira § feature § frontend § medium § Aufgaben-Board
    - [x] Drag & Drop
    - [ ] Filter
  - result: Drag & Drop läuft, Filter offen
- [ ] NIMBUS-15 §  § @bonsai § feature § backend § medium § Integrationen
    - [x] Slack
    - [ ] GitHub
  - result: Slack läuft, GitHub offen
- [ ] NIMBUS-16 §  § @james § feature § frontend § medium § Performance
    - [x] Rendering
    - [ ] Debounce
  - result: Rendering läuft, Debounce offen

## Review

- [ ] NIMBUS-17 §  § @picasso § feature § backend § high § Sync-Engine
    - [x] Delta
    - [x] Kompression
  - result: Läuft
- [ ] NIMBUS-18 §  § @mira § feature § backend § high § Encryption
    - [x] Verschlüsselung
    - [ ] Key-Rotation
  - result: Verschlüsselung läuft, Rotation offen
- [ ] NIMBUS-19 §  § @james § feature § backend § medium § WebDAV
- [ ] NIMBUS-20 §  § @bonsai § feature § database § medium § Permissions
- [ ] NIMBUS-21 §  § @picasso § feature § frontend § low § Onboarding

## Abgeschlossen

- [x] NIMBUS-22 §  § @james § feature § backend § high § Datei-Sync
  - result: Läuft
- [x] NIMBUS-23 §  § @mira § feature § frontend § high § Aufgaben-Board
  - result: Läuft
- [x] NIMBUS-24 §  § @bonsai § task § backend § medium § Markdown-Export
  - result: Läuft
- [x] NIMBUS-25 §  § @picasso § feature § backend § high § MCP-Server
  - result: Läuft
- [x] NIMBUS-26 §  § @james § feature § frontend § medium § Team-Boards
  - result: Läuft
- [x] NIMBUS-27 §  § @mira § bug § backend § medium § Suche
  - result: Läuft
- [x] NIMBUS-28 §  § @bonsai § bug § database § urgent § Fälligkeiten
  - result: Läuft
- [x] NIMBUS-29 §  § @picasso § feature § frontend § high § Live-Board
  - result: Läuft
- [x] NIMBUS-30 §  § @james § task § backend § high § Import
  - result: Läuft
- [x] NIMBUS-31 §  § @mira § feature § frontend § medium § Dashboard
  - result: Läuft
- [x] NIMBUS-32 §  § @bonsai § task § backend § none § Demo-Board
  - result: Seed erzeugt dieses Board`

// Run seeds demo data; called when the DB is empty and seeding is enabled.
func Run(ctx context.Context, svc *service.Service) error {
	p, err := svc.CreateProject(ctx, "AgentsBoard",
		"Demo-Board: alle Lanes, Label, Module, Prioritäten und Agenten sinnvoll genutzt - 32 Tasks mit Fälligkeiten, Resultaten und Subtask-Schritten.")
	if err != nil {
		return err
	}
	res, err := svc.ImportMarkdown(ctx, p.Key, demoMarkdown)
	if err != nil {
		return fmt.Errorf("seed: import: %w", err)
	}
	if res.Created != 32 {
		return fmt.Errorf("seed: %d von 32 Tasks angelegt", res.Created)
	}
	return nil
}
