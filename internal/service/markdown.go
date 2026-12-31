package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Markdown-Export/Import eines ganzen Projekts.
//
// Format:
//
//	# Projektname
//
//	Beschreibung
//
//	## Lane-Name
//
//	- [marker] KEY § due YYYY-MM-DD § @owner § label/module/priority — Beschreibung
//	  - result: Übergabe-Notiz
//
// Marker: [-] Backlog, [ ] Offen, [+] In Bearbeitung, [~] Review, [x] Abgeschlossen.

var laneMarkers = []struct {
	lane   string
	marker string
}{
	{BacklogLane, "-"},
	{"Offen", " "},
	{"In Bearbeitung", "+"},
	{"Review", "~"},
	{"Abgeschlossen", "x"},
}

func markerForLane(lane string) string {
	for _, m := range laneMarkers {
		if m.lane == lane {
			return m.marker
		}
	}
	return " "
}

func laneForMarker(m string) (string, bool) {
	for _, lm := range laneMarkers {
		if lm.marker == m {
			return lm.lane, true
		}
	}
	return "", false
}

var mdTaskLine = regexp.MustCompile(`^- \[([\- ~+x])\] (.*)$`)
var mdKey = regexp.MustCompile(`^[A-Z]+-\d+`)
var mdDue = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2})\b`)
var mdOwner = regexp.MustCompile(`@([a-z0-9_-]+)`)
var mdMetaColon = regexp.MustCompile(`^([a-z0-9_-]+(?:/[a-z0-9_-]+)+):(.*)$`)

// ExportMarkdown liefert das ganze Projekt als Markdown.
func (s *Service) ExportMarkdown(ctx context.Context, ref string) (string, error) {
	b, err := s.GetBoard(ctx, ref)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n", b.Project.Name)
	if b.Project.Description != "" {
		fmt.Fprintf(&sb, "%s\n\n", b.Project.Description)
	}
	tasksByLane := map[string][]Task{}
	for _, t := range b.Tasks {
		tasksByLane[t.LaneName] = append(tasksByLane[t.LaneName], t)
	}
	for _, l := range b.Lanes {
		fmt.Fprintf(&sb, "## %s\n\n", l.Name)
		ts := tasksByLane[l.Name]
		if len(ts) == 0 {
			sb.WriteString("(leer)\n\n")
			continue
		}
		for _, t := range ts {
			sb.WriteString("- [" + markerForLane(l.Name) + "]")
			sb.WriteString(" " + t.Key)
			if t.DueDate != nil {
				fmt.Fprintf(&sb, " § %s", t.DueDate.Format("2006-01-02"))
			}
			if t.Owner != "" {
				fmt.Fprintf(&sb, " § @%s", t.Owner)
			}
			meta := []string{}
			if t.LabelName != "" {
				meta = append(meta, t.LabelName)
			}
			if t.ModuleName != "" {
				meta = append(meta, t.ModuleName)
			}
			if t.PriorityName != "" && t.PriorityName != "none" {
				meta = append(meta, t.PriorityName)
			}
			if len(meta) > 0 {
				fmt.Fprintf(&sb, " § %s", strings.Join(meta, "/"))
			}
			fmt.Fprintf(&sb, ": %s\n", t.Description)
			if t.Result != "" {
				fmt.Fprintf(&sb, "  - result: %s\n", t.Result)
			}
		}
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

type ImportResult struct {
	Created int
	Updated int
	Skipped []string
}

// ImportMarkdown liest das Markdown-Format zurück ins Projekt. Bestehende
// Keys werden aktualisiert, neue Zeilen angelegt; nicht erwähnte Tasks
// bleiben unangetastet. Unbekannte Lane-Headings => Fehler.
func (s *Service) ImportMarkdown(ctx context.Context, ref, md string) (ImportResult, error) {
	var res ImportResult
	board, err := s.GetBoard(ctx, ref)
	if err != nil {
		return res, err
	}
	laneIDs := map[string]int64{}
	for _, l := range board.Lanes {
		laneIDs[l.Name] = l.ID
	}
	labelIDs := map[string]int64{}
	for _, l := range board.Labels {
		labelIDs[l.Name] = l.ID
	}
	modIDs := map[string]int64{}
	for _, m := range board.Modules {
		modIDs[m.Name] = m.ID
	}
	prioIDs := map[string]int64{}
	for _, p := range board.Priorities {
		prioIDs[p.Name] = p.ID
	}
	byKey := map[string]Task{}
	for _, t := range board.Tasks {
		byKey[t.Key] = t
	}

	var lane string
	var lastImported string
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimRight(line, " \t")
		if strings.HasPrefix(line, "## ") {
			lane = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if _, ok := laneIDs[lane]; !ok {
				return res, fmt.Errorf("unbekannte Lane %q", lane)
			}
			lastImported = ""
			continue
		}
		// result-Unterpunkt gehört zum zuletzt importierten Task
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- result:") && lastImported != "" {
			result := strings.TrimSpace(strings.TrimPrefix(trimmed, "- result:"))
			u := TaskUpdate{Result: &result}
			if _, err := s.UpdateTask(ctx, lastImported, u); err != nil {
				return res, err
			}
			continue
		}
		m := mdTaskLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		marker, rest := m[1], m[2]
		l, ok := laneForMarker(marker)
		if !ok {
			return res, fmt.Errorf("unbekannter Marker [%s]", marker)
		}
		if lane != "" && lane != l {
			// Heading und Marker disagree: Heading gewinnt für die Lane,
			// Marker bleibt Doku.
			l = lane
		}
		// §-Feldtrenner normalisieren, damit Meta/Beschreibung sauber parsen
		rest = strings.ReplaceAll(rest, "§", " ")
		key := ""
		if km := mdKey.FindString(rest); km != "" {
			key = km
			rest = strings.TrimSpace(strings.TrimPrefix(rest, km))
		}
		var due *time.Time
		if dm := mdDue.FindStringSubmatch(rest); dm != nil {
			t, err := time.Parse("2006-01-02", dm[1])
			if err == nil {
				due = &t
			}
			rest = strings.Replace(rest, dm[1], "", 1)
		}
		owner := ""
		if om := mdOwner.FindStringSubmatch(rest); om != nil {
			owner = om[1]
			rest = strings.Replace(rest, om[0], "", 1)
		}
		meta := ""
		desc := ""
		if mm := mdMetaColon.FindStringSubmatch(strings.TrimLeft(rest, " ")); mm != nil {
			meta = mm[1]
			desc = strings.TrimSpace(mm[2])
		} else {
			desc = strings.TrimSpace(strings.TrimLeft(rest, "§—: ,-"))
		}
		if desc == "" && key != "" {
			desc = key
		}
		var labelID, moduleID, prioID *int64
		if meta != "" {
			parts := strings.Split(meta, "/")
			if len(parts) >= 1 {
				if id, ok := labelIDs[parts[0]]; ok {
					labelID = &id
				}
			}
			if len(parts) >= 2 {
				if id, ok := modIDs[parts[1]]; ok {
					moduleID = &id
				}
			}
			if len(parts) >= 3 {
				if id, ok := prioIDs[parts[2]]; ok {
					prioID = &id
				}
			}
		}
		if existing, ok := byKey[key]; ok {
			_ = existing
			u := TaskUpdate{Description: &desc, Owner: &owner, DueDate: due, Result: nil}
			if labelID != nil {
				u.LabelID = labelID
			}
			if moduleID != nil {
				u.ModuleID = moduleID
			}
			if prioID != nil {
				u.PriorityID = prioID
			}
			lid := laneIDs[l]
			u.LaneID = &lid
			if _, err := s.UpdateTask(ctx, key, u); err != nil {
				return res, fmt.Errorf("%s: %w", key, err)
			}
			res.Updated++
			lastImported = key
		} else if key != "" {
			t, err := s.CreateTask(ctx, ref, desc, "", owner, derefI(labelID), derefI(moduleID), derefI(prioID), due, l)
			if err != nil {
				return res, fmt.Errorf("%s: %w", key, err)
			}
			res.Created++
			lastImported = t.Key
		} else {
			res.Skipped = append(res.Skipped, line)
		}
	}
	return res, nil
}

func derefI(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

