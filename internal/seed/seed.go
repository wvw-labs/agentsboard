// Package seed füllt eine leere Datenbank mit Demo-Daten.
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
		g = service.MutateGlobal(g, "owners", "add", o, "", false)
	}
	g = service.MutateGlobal(g, "labels", "add", "urgent", "#dc2626", false)
	if err := svc.SetGlobalSettings(ctx, g); err != nil {
		return err
	}

	type task struct {
		desc, owner, label, prio, due, lane string
	}
	mk := func(proj string, ts []task) error {
		if _, err := svc.CreateProject(ctx, proj, proj+" Demo"); err != nil {
			return err
		}
		board, err := svc.GetBoard(ctx, proj)
		if err != nil {
			return err
		}
		labelID := map[string]int64{}
		for _, l := range board.Labels {
			labelID[l.Name] = l.ID
		}
		prioID := map[string]int64{}
		for _, p := range board.Priorities {
			prioID[p.Name] = p.ID
		}
		for _, t := range ts {
			var due *time.Time
			if t.due != "" {
				d, err := time.Parse("2006-01-02", t.due)
				if err != nil {
					return err
				}
				due = &d
			}
			_, err := svc.CreateTask(ctx, proj, t.desc, "", t.owner, labelID[t.label], 0, prioID[t.prio], due, t.lane)
			if err != nil {
				return err
			}
		}
		return nil
	}

	if err := mk("WEBSIT", []task{
		{"Hero-Section mit neuem Design bauen", "alice", "feature", "high", "2026-01-15", "Offen"},
		{"Kontaktformular sendet doppelt", "bob", "bug", "urgent", "2025-12-20", "Offen"},
		{"SEO: Meta-Tags und Sitemap", "carol", "doc", "medium", "", "Offen"},
		{"Nav-Menü responsive umbauen", "alice", "task", "medium", "2026-01-08", "In Bearbeitung"},
		{"Bilder-Kompression für LCP", "dave", "feature", "low", "", "In Bearbeitung"},
		{"Footer mit Newsletter-Formular", "bob", "task", "low", "", "Review"},
		{"Alte Landingpage umziehen", "carol", "task", "medium", "2025-11-01", "Abgeschlossen"},
		{"Font-Loading optimieren", "alice", "task", "low", "", "Abgeschlossen"},
	}); err != nil {
		return err
	}
	if err := mk("MOBILE", []task{
		{"Login mit OAuth", "dave", "feature", "high", "2026-02-01", "Offen"},
		{"Push-Notifications einbauen", "alice", "task", "medium", "", "In Bearbeitung"},
		{"Crash-Reporting", "bob", "bug", "high", "", "Review"},
	}); err != nil {
		return err
	}
	if err := mk("LEGACY", []task{
		{"Datenbank-Schema migrieren", "bob", "task", "", "", "Abgeschlossen"},
		{"Alte URLs weiterleiten", "carol", "task", "", "", "Abgeschlossen"},
	}); err != nil {
		return err
	}
	if err := svc.ArchiveProject(ctx, "LEGACY", true); err != nil {
		return err
	}
	if _, err := svc.ReportTaskDone(ctx, "MOBILE-2", "dave"); err != nil {
		return err
	}
	fmt.Println("seeded demo data")
	return nil
}
