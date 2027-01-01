// Package seed füllt eine leere Datenbank mit aussagekräftigen Demo-Daten:
// 5 Projekte mit guten Namen, Beschreibungen und je ~12 Tasks über alle
// Lanes, Owner, Label, Modul, Priorität und Fälligkeiten, die den
// Fälligkeits-Filter sinnvoll speisen (überfällig, heute, morgen, Woche,
// Monat, später) plus Resultate auf erledigten/laufenden Tasks.
package seed

import (
	"context"
	"fmt"
	"time"

	"agentsboard/internal/service"
)

// Run seeds demo data; called when the DB is empty and seeding is enabled.
func Run(ctx context.Context, svc *service.Service) error {
	g, err := svc.GetGlobalSettings(ctx)
	if err != nil {
		return err
	}
	for _, o := range []string{"dave"} {
		g, _ = service.MutateGlobal(g, "owners", "add", o, "", false)
	}
	g, _ = service.MutateGlobal(g, "labels", "add", "urgent", "#dc2626", false)
	if err := svc.SetGlobalSettings(ctx, g); err != nil {
		return err
	}

	type task struct {
		desc, owner, label, prio, lane, module, result string
		dueDays                                        int // relativ zu jetzt; negativ = überfällig
	}
	mk := func(name, desc string, ts []task) error {
		p, err := svc.CreateProject(ctx, name, desc)
		if err != nil {
			return err
		}
		board, err := svc.GetBoard(ctx, p.Key)
		if err != nil {
			return err
		}
		labelID := map[string]int64{}
		for _, l := range board.Labels {
			labelID[l.Name] = l.ID
		}
		prioID := map[string]int64{}
		for _, pr := range board.Priorities {
			prioID[pr.Name] = pr.ID
		}
		modID := map[string]int64{}
		for _, m := range board.Modules {
			modID[m.Name] = m.ID
		}
		now := time.Now()
		for _, t := range ts {
			// dueDays 0 = heute
			d := now.AddDate(0, 0, t.dueDays)
			due := &d
			_, err := svc.CreateTask(ctx, p.Key, t.desc, t.result, t.owner, labelID[t.label], modID[t.module], prioID[t.prio], due, t.lane)
			if err != nil {
				return err
			}
		}
		return nil
	}

	if err := mk("Webleitung", "Corporate Website: neuer Auftritt, CMS-Anbindung und Performance-Budget", []task{
		{"Hero-Section neu designen", "alice", "feature", "high", "In Arbeit", "frontend", "Entwurf in Figma freigegeben", 12},
		{"Kontaktformular sendet doppelt", "bob", "bug", "urgent", "In Arbeit", "backend", "Submit-Handler zusammengeführt", -3},
		{"Cookie-Banner mit Consent-Mode", "mira", "bug", "high", "Offen", "frontend", "", 0},
		{"Nav-Menü responsive umbauen", "alice", "task", "medium", "In Arbeit", "frontend", "", 2},
		{"Bilder-Kompression für LCP", "dave", "feature", "low", "Review", "frontend", "WebP-Pipeline läuft, −40 % Ladezeit", 9},
		{"Newsletter-Formular im Footer", "bob", "task", "low", "Offen", "frontend", "", 20},
		{"Alte Landingpage umziehen", "carol", "task", "medium", "Abgeschlossen", "backend", "301-Redirects stehen, alte URL leitet", -14},
		{"Font-Loading optimieren", "alice", "task", "low", "Abgeschlossen", "frontend", "font-display: swap + Preload", -7},
		{"WCAG-AA-Audit durchführen", "bonsai", "task", "high", "Offen", "frontend", "", 1},
		{"CMS-Anbindung für Redaktion", "james", "feature", "high", "Backlog", "backend", "", 30},
		{"Performance-Budget: LCP < 2,5 s", "picasso", "task", "urgent", "Review", "database", "Lighthouse 92, LCP 2,1 s auf Mobile", 5},
		{"Sitemap + Meta-Tags", "carol", "doc", "medium", "Offen", "frontend", "", -1},
	}); err != nil {
		return err
	}
	if err := mk("Mobile App", "iOS/Android Client mit Offline-Modus und Push", []task{
		{"Login mit OAuth", "dave", "feature", "high", "Offen", "backend", "", 10},
		{"Push-Notifications einbauen", "carol", "task", "medium", "In Arbeit", "backend", "FCM + APNs integriert, Rollout startet", 6},
		{"Crash-Reporting anbinden", "bob", "bug", "high", "Review", "backend", "Sentry-Anbindung im Review", 3},
		{"Offline-Modus für Bestellungen", "mira", "feature", "urgent", "In Arbeit", "database", "SQLite-Cache läuft, Sync offen", -2},
		{"Onboarding-Karussell", "bonsai", "task", "low", "Offen", "frontend", "", 14},
		{"Biometrischer Login", "james", "feature", "medium", "Backlog", "backend", "", 25},
		{"App-Icons für alle Größen", "picasso", "task", "low", "Review", "frontend", "", 8},
		{"Deep-Linking reparieren", "alice", "bug", "high", "Offen", "backend", "", -5},
		{"Rate-Limit für API-Calls", "bob", "task", "medium", "Backlog", "backend", "", 18},
		{"Testflight-Build automatisieren", "carol", "task", "medium", "Abgeschlossen", "database", "Fastlane-Lane läuft, Build #142 raus", -10},
		{"Dark Mode für alle Screens", "dave", "feature", "medium", "Backlog", "frontend", "", 21},
		{"Splash-Screen neu zeichnen", "bonsai", "task", "low", "In Arbeit", "frontend", "", 0},
	}); err != nil {
		return err
	}
	if err := mk("Taplist Manager", "Menü- & Zapfanlagen-Verwaltung für die Bar", []task{
		{"SQL-Schema für Zapfanlagen", "mira", "task", "high", "Abgeschlossen", "database", "Schema v2 steht, Migrationen laufen", -16},
		{"TV-Output: Chalkboard-Theme", "bonsai", "feature", "medium", "Abgeschlossen", "frontend", "tv-chalkboard im Superadmin-Katalog", -13},
		{"Payment: Gateway-Entscheidung", "james", "task", "medium", "Backlog", "backend", "Manuelle Abrechnung live: Admin markiert Rechnung bezahlt", 45},
		{"Druck-PDF fürs Papiermenü", "picasso", "feature", "low", "Abgeschlossen", "frontend", "print-littlethai: echtes Papiermenü als PDF", -3},
		{"Output-Typen als Superadmin-Katalog", "mira", "feature", "high", "Abgeschlossen", "backend", "Typ-Gruppen + Kunden-Zuweisungen", -11},
		{"Onboarding-Tour", "carol", "doc", "low", "Backlog", "frontend", "", 28},
		{"REST-API für Zapf-Zähler", "bob", "task", "high", "In Arbeit", "backend", "", 4},
		{"Mehrsprachige Menüs (DE/EN)", "alice", "feature", "medium", "Offen", "frontend", "", 16},
		{"Websocket-Live-Updates für Taps", "dave", "task", "medium", "Review", "backend", "Socket läuft, Reconnect offen", 7},
		{"Backup der Stammdaten", "james", "task", "low", "Abgeschlossen", "database", "Nächtliches pg_dump + S3", -9},
		{"Stripe-Webhooks für Abo", "james", "task", "urgent", "Offen", "backend", "", -1},
		{"Keg-Queue Dashboard", "mira", "feature", "medium", "Abgeschlossen", "frontend", "Tap-Dashboard live, Pour-Tracking läuft", -12},
	}); err != nil {
		return err
	}
	if err := mk("Data Pipeline", "CDC, Transformation und Quality für den Revenue-Report", []task{
		{"Kafka-Cluster aufsetzen", "bob", "task", "urgent", "In Arbeit", "database", "3 Broker laufen, Topics angelegt", 5},
		{"CDC aus PostgreSQL", "mira", "feature", "high", "In Arbeit", "database", "Dezium läuft, Snapshot offen", 9},
		{"dbt-Modelle für Revenue", "carol", "task", "medium", "Offen", "database", "", 15},
		{"Data-Quality-Tests", "dave", "task", "high", "Review", "backend", "Great-Expectations-Suite in CI", 2},
		{"Airflow-DAGs für ETL", "james", "task", "medium", "Backlog", "backend", "", 19},
		{"Schema-Registry einführen", "alice", "feature", "medium", "Backlog", "backend", "", 27},
		{"Realtime-Dashboard für Ops", "bonsai", "feature", "high", "In Arbeit", "frontend", "Grafana-Boards live, Alerts offen", -4},
		{"PII-Redaction in Stages", "picasso", "task", "urgent", "Offen", "database", "", 0},
		{"Cost-Tracking pro Pipeline", "carol", "task", "low", "Backlog", "database", "", 22},
		{"Runbook für Backfills", "mira", "doc", "medium", "Abgeschlossen", "frontend", "Runbook geschrieben, Team geschult", -8},
		{"SLA-Monitoring", "bob", "task", "medium", "Review", "backend", "", 6},
		{"Snapshot-Test für CDC", "dave", "task", "low", "Offen", "database", "", 1},
	}); err != nil {
		return err
	}
	if err := mk("Design System", "Tokens, Components und Doku für alle Produkte", []task{
		{"Tokens: Farben + Typografie", "alice", "feature", "high", "In Arbeit", "frontend", "Tokens v1 in Figma + CSS-Vars", 4},
		{"Button-Komponente", "bonsai", "task", "medium", "Review", "frontend", "Alle Varianten in Storybook", 2},
		{"Form-Components", "carol", "task", "high", "In Arbeit", "frontend", "", 8},
		{"Dark-Theme-Tokens", "dave", "feature", "medium", "Offen", "frontend", "", 13},
		{"Icon-Set (48 Icons)", "picasso", "task", "low", "Abgeschlossen", "frontend", "48 Icons als SVG-Sprite", -6},
		{"Documentation-Seite", "james", "doc", "medium", "Backlog", "frontend", "", 24},
		{"A11y-Audit der Components", "mira", "task", "high", "Offen", "frontend", "", -2},
		{"Figma-Library synchronisieren", "bob", "task", "medium", "Review", "frontend", "", 3},
		{"Versioning + Changelog", "alice", "task", "low", "Backlog", "database", "", 26},
		{"Migration der Produkte auf DS", "carol", "feature", "urgent", "Backlog", "frontend", "", 35},
		{"Spacing-Scale als Tokens", "dave", "task", "low", "In Arbeit", "frontend", "", 0},
		{"Changelog-Automation", "james", "task", "low", "Offen", "database", "", 10},
	}); err != nil {
		return err
	}
	fmt.Println("seeded demo data: 5 Projekte, je 12 Tasks")
	return nil
}
