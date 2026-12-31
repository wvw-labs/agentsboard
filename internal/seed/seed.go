// Package seed füllt eine leere Datenbank mit aussagekräftigen Demo-Daten:
// 5 aktive Projekte + archiviertes LEGACY, je 10+ Tasks über alle Lanes,
// Owner, Label, Modul, Priorität, relative Deadlines (teils überfällig)
// und Resultate.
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
			var due *time.Time
			if t.dueDays != 0 {
				d := now.AddDate(0, 0, t.dueDays)
				due = &d
			}
			_, err := svc.CreateTask(ctx, p.Key, t.desc, t.result, t.owner, labelID[t.label], modID[t.module], prioID[t.prio], due, t.lane)
			if err != nil {
				return err
			}
		}
		return nil
	}

	if err := mk("WEBSIT", "Website Relaunch", []task{
		{"Hero-Section mit neuem Design bauen", "alice", "feature", "high", "In Bearbeitung", "frontend", "Design in Figma freigegeben, Umsetzung läuft", 20},
		{"Kontaktformular sendet doppelt", "bob", "bug", "urgent", "In Bearbeitung", "backend", "Behoben: doppelte Submit-Handler zusammengeführt", -10},
		{"SEO: Meta-Tags und Sitemap", "carol", "doc", "medium", "Offen", "frontend", "", 14},
		{"Nav-Menü responsive umbauen", "alice", "task", "medium", "In Bearbeitung", "frontend", "", 7},
		{"Bilder-Kompression für LCP", "dave", "feature", "low", "Review", "frontend", "WebP-Pipeline läuft, −40 % Ladezeit", 21},
		{"Footer mit Newsletter-Formular", "bob", "task", "low", "Offen", "frontend", "", 0},
		{"Alte Landingpage umziehen", "carol", "task", "medium", "Abgeschlossen", "backend", "301-Redirects stehen, alte URL leitet", -30},
		{"Font-Loading optimieren", "alice", "task", "low", "Abgeschlossen", "frontend", "font-display: swap + Preload", -14},
		{"Cookie-Banner mit Consent-Mode", "mira", "bug", "high", "Offen", "frontend", "", -3},
		{"Barrierefreiheit WCAG AA prüfen", "bonsai", "task", "medium", "Backlog", "frontend", "", 30},
		{"CMS-Anbindung für Redaktion", "james", "feature", "high", "Backlog", "backend", "", 45},
		{"Performance-Budget: LCP < 2,5 s", "picasso", "task", "urgent", "Review", "database", "Lighthouse 92, LCP 2,1 s auf Mobile", 10},
	}); err != nil {
		return err
	}
	if err := mk("MOBILE", "Mobile App", []task{
		{"Login mit OAuth", "dave", "feature", "high", "Offen", "backend", "", 14},
		{"Push-Notifications einbauen", "carol", "task", "medium", "In Bearbeitung", "backend", "FCM + APNs integriert, Rollout startet", 21},
		{"Crash-Reporting", "bob", "bug", "high", "Review", "backend", "Sentry-Anbindung im Review", 7},
		{"Offline-Modus für Bestellungen", "mira", "feature", "urgent", "In Bearbeitung", "database", "SQLite-Cache läuft, Sync offen", -5},
		{"Onboarding-Karussell", "bonsai", "task", "low", "Offen", "frontend", "", 28},
		{"Biometrischer Login", "james", "feature", "medium", "Backlog", "backend", "", 35},
		{"App-Icons für alle Größen", "picasso", "task", "low", "Review", "frontend", "", 12},
		{"Deep-Linking reparieren", "alice", "bug", "high", "Offen", "backend", "", -8},
		{"Rate-Limit für API-Calls", "bob", "task", "medium", "Backlog", "backend", "", 18},
		{"Testflight-Build automatisieren", "carol", "task", "medium", "Abgeschlossen", "database", "Fastlane-Lane läuft, Build #142 raus", 25},
		{"Dark Mode für alle Screens", "dave", "feature", "medium", "Backlog", "frontend", "", 40},
	}); err != nil {
		return err
	}
	if err := mk("TAPLIS", "Taplist Manager", []task{
		{"SQL-Schema für Zapfanlagen", "mira", "task", "high", "In Bearbeitung", "database", "Schema v2 steht, Migrationen laufen", 10},
		{"TV-Output: Chalkboard-Theme", "bonsai", "feature", "medium", "Review", "frontend", "", 17},
		{"Stripe-Webhooks für Abo", "james", "task", "urgent", "Offen", "backend", "", -2},
		{"Druck-PDF fürs Papiermenü", "picasso", "task", "low", "Backlog", "frontend", "", 24},
		{"Keg-Queue Dashboard", "mira", "feature", "medium", "Abgeschlossen", "frontend", "Tap-Dashboard live, Pour-Tracking läuft", -12},
		{"Onboarding-Tour", "carol", "doc", "low", "Backlog", "frontend", "", 31},
		{"REST-API für Zapf-Zähler", "bob", "task", "high", "In Bearbeitung", "backend", "", 13},
		{"Mehrsprachige Menüs (DE/EN)", "alice", "feature", "medium", "Offen", "frontend", "", 26},
		{"Websocket-Live-Updates für Taps", "dave", "task", "medium", "Review", "backend", "Socket läuft, Reconnect offen", 20},
		{"Backup der Stammdaten", "james", "task", "low", "Abgeschlossen", "database", "Nächtliches pg_dump + S3", 33},
	}); err != nil {
		return err
	}
	if err := mk("DATAPI", "Data Pipeline", []task{
		{"Kafka-Cluster aufsetzen", "bob", "task", "urgent", "In Bearbeitung", "database", "3 Broker laufen, Topics angelegt", 9},
		{"CDC aus PostgreSQL", "mira", "feature", "high", "In Bearbeitung", "database", "Dezium läuft, Snapshot offen", 16},
		{"dbt-Modelle für Revenue", "carol", "task", "medium", "Offen", "database", "", 23},
		{"Data-Quality-Tests", "dave", "task", "high", "Review", "backend", "Great-Expectations-Suite in CI", 12},
		{"Airflow-DAGs für ETL", "james", "task", "medium", "Backlog", "backend", "", 19},
		{"Schema-Registry einführen", "alice", "feature", "medium", "Backlog", "backend", "", 27},
		{"Realtime-Dashboard für Ops", "bonsai", "feature", "high", "In Bearbeitung", "frontend", "Grafana-Boards live, Alerts offen", -4},
		{"PII-Redaction in Stages", "picasso", "task", "urgent", "Offen", "database", "", -1},
		{"Cost-Tracking pro Pipeline", "carol", "task", "low", "Backlog", "database", "", 30},
		{"Runbook für Backfills", "mira", "doc", "medium", "Abgeschlossen", "frontend", "Runbook geschrieben, Team geschult", 21},
		{"SLA-Monitoring", "bob", "task", "medium", "Review", "backend", "", 14},
	}); err != nil {
		return err
	}
	if err := mk("DESSYS", "Design System", []task{
		{"Tokens: Farben + Typografie", "alice", "feature", "high", "In Bearbeitung", "frontend", "Tokens v1 in Figma + CSS-Vars", 8},
		{"Button-Komponente", "bonsai", "task", "medium", "Review", "frontend", "Alle Varianten in Storybook", 6},
		{"Form-Components", "carol", "task", "high", "In Bearbeitung", "frontend", "", 15},
		{"Dark-Theme-Tokens", "dave", "feature", "medium", "Offen", "frontend", "", 22},
		{"Icon-Set (48 Icons)", "picasso", "task", "low", "Abgeschlossen", "frontend", "48 Icons als SVG-Sprite", 18},
		{"Documentation-Seite", "james", "doc", "medium", "Backlog", "frontend", "", 25},
		{"A11y-Audit der Components", "mira", "task", "high", "Offen", "frontend", "", -6},
		{"Figma-Library synchronisieren", "bob", "task", "medium", "Review", "frontend", "", 11},
		{"Versioning + Changelog", "alice", "task", "low", "Backlog", "database", "", 28},
		{"Migration der Produkte auf DS", "carol", "feature", "urgent", "Backlog", "frontend", "", 35},
	}); err != nil {
		return err
	}
	if err := mk("LEGACY", "Legacy Migration", []task{
		{"Datenbank-Schema migrieren", "bob", "task", "", "Abgeschlossen", "database", "", 0},
		{"Alte URLs weiterleiten", "carol", "task", "", "Abgeschlossen", "backend", "", 0},
	}); err != nil {
		return err
	}
	if err := svc.ArchiveProject(ctx, "LEGACY", true); err != nil {
		return err
	}
	fmt.Println("seeded demo data: 5 aktive Projekte + LEGACY (archiviert)")
	return nil
}