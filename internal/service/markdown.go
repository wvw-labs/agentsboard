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
// Marker: [-] Backlog, [ ] Offen, [+] In Arbeit, [~] Review, [x] Abgeschlossen.

var laneMarkers = []struct {
	lane   string
	marker string
}{
	{BacklogLane, "-"},
	{"Offen", " "},
	{"In Arbeit", "+"},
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

var mdTaskLine = regexp.MustCompile(`^- \[(.)\] (.*)$`)
var mdKey = regexp.MustCompile(`^[A-Z0-9]+-\d+$`)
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
			dueStr, ownerStr := "", t.Owner
			if t.DueDate != nil {
				dueStr = FormatDue(*t.DueDate)
			}
			if ownerStr == "" {
				ownerStr = "-"
			}
			sb.WriteString("- [" + markerForLane(l.Name) + "] " + t.Key + " § " + dueStr + " § @" + ownerStr + " § ")
			labelStr, modStr, prioStr := "", "", ""
			if t.LabelName != "" {
				labelStr = t.LabelName
			}
			if t.ModuleName != "" {
				modStr = t.ModuleName
			}
			if t.PriorityName != "" && t.PriorityName != "none" {
				prioStr = t.PriorityName
			}
			// feste §-Slots: key, due, owner, label, modul, prio, description.
			// ":" lebt nur in der Beschreibung (Titel: Beschreibung).
			fmt.Fprintf(&sb, "%s § %s § %s § %s\n", labelStr, modStr, prioStr, t.Description)
			if t.Result != "" {
				// Mehrzeilige Results: Folgezeilen mit 4 Spaces einrücken,
				// Leerzeilen als "    " schreiben (überleben den Import).
				resultLines := strings.Split(t.Result, "\n")
				fmt.Fprintf(&sb, "  - result: %s\n", resultLines[0])
				for _, cont := range resultLines[1:] {
					if cont == "" {
						sb.WriteString("    \n")
					} else {
						sb.WriteString("    " + cont + "\n")
					}
				}
			}
		}
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

// ParseMarkdownHeader liest aus dem Export-Format den H1-Namen und die
// Beschreibung: alles zwischen H1 und dem ersten H2, mehrzeilig mit \n
// verbunden. Führt eine gemeinsame Quelle für Import und Web-Upload.
func ParseMarkdownHeader(md string) (name, desc string) {
	var descLines []string
	seenH1 := false
	for _, l := range strings.Split(md, "\n") {
		lt := strings.TrimSpace(l)
		if !seenH1 {
			if strings.HasPrefix(lt, "# ") && !strings.HasPrefix(lt, "## ") {
				seenH1 = true
				name = strings.TrimSpace(strings.TrimPrefix(lt, "# "))
			}
			continue
		}
		if strings.HasPrefix(lt, "## ") {
			break
		}
		descLines = append(descLines, lt)
	}
	// Leading/Trailing-Leerzeilen abschneiden
	for len(descLines) > 0 && descLines[0] == "" {
		descLines = descLines[1:]
	}
	for len(descLines) > 0 && descLines[len(descLines)-1] == "" {
		descLines = descLines[:len(descLines)-1]
	}
	return name, strings.Join(descLines, "\n")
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
	// H1 = Projektname, alles bis zum ersten H2 = Beschreibung
	h1Name, h1Desc := ParseMarkdownHeader(md)
	board, err := s.GetBoard(ctx, ref)
	if err != nil {
		// Projekt existiert nicht: aus H1 anlegen
		name := h1Name
		if name == "" {
			name = ref
		}
		p, cerr := s.CreateProject(ctx, name, h1Desc)
		if cerr != nil {
			return res, cerr
		}
		board, err = s.GetBoard(ctx, p.Key)
		if err != nil {
			return res, err
		}
	} else if (h1Name != "" && h1Name != board.Project.Name) || h1Desc != board.Project.Description {
		name := h1Name
		if name == "" {
			name = board.Project.Name
		}
		if _, uerr := s.UpdateProject(ctx, board.Project.Key, name, h1Desc, h1Name != "", true); uerr != nil {
			return res, uerr
		}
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
	rawLines := strings.Split(md, "\n")
	for i := 0; i < len(rawLines); i++ {
		line := strings.TrimRight(rawLines[i], " \t")
		if strings.HasPrefix(line, "## ") {
			lane = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if _, ok := laneIDs[lane]; !ok {
				lane = BacklogLane // unbekannte Lane-Headings landen im Backlog
			}
			lastImported = ""
			continue
		}
		// result-Unterpunkt gehört zum zuletzt importierten Task; Folgezeilen
		// (4 Spaces Einrückung, Leerzeilen als "    ") werden zusammengesetzt.
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- result:") && lastImported != "" {
			result := strings.TrimSpace(strings.TrimPrefix(trimmed, "- result:"))
			var cont []string
			for i+1 < len(rawLines) && strings.HasPrefix(rawLines[i+1], "    ") {
				cont = append(cont, strings.TrimSpace(rawLines[i+1]))
				i++
			}
			if len(cont) > 0 {
				result = strings.TrimSpace(result + "\n" + strings.Join(cont, "\n"))
			}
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
		// Jede Task-Zeile beginnt mit leerem lastImported; es wird nur bei
		// Erfolg auf den neuen Task gesetzt.
		lastImported = ""
		marker, rest := m[1], m[2]
		l, ok := laneForMarker(marker)
		if !ok {
			l = lane // unbekannter Marker: Heading entscheidet
		}
		if lane != "" && lane != l && ok {
			// Heading und Marker disagree: Heading gewinnt für die Lane,
			// Marker bleibt Doku.
			l = lane
		}
		// feste §-Slots: key, due, owner, label, modul, prio, description.
		// Der Doppelpunkt gehört ausschliesslich in die Beschreibung
		// (Titel: Beschreibung) und wird hier nicht als Trenner benutzt.
		chunks := strings.Split(rest, "§")
		get := func(i int) string {
			if i < len(chunks) {
				return strings.TrimSpace(chunks[i])
			}
			return ""
		}
		key := mdKey.FindString(get(0))
		var due *time.Time
		if dm := mdDue.FindStringSubmatch(get(1)); dm != nil {
			if t, err := time.Parse("2006-01-02", dm[1]); err == nil {
				due = &t
			}
		}
		ownerName := ""
		if om := mdOwner.FindStringSubmatch(get(2)); om != nil && om[1] != "-" {
			ownerName = om[1]
		}
		// Meta in zwei Dialekten: separate Slots (label § modul § prio § desc)
		// oder kombinierter Slot (label/modul/prio[: desc]).
		var labelStr, modStr, prioStr, desc string
		if strings.Contains(get(3), "/") {
			parts := strings.SplitN(get(3), "/", 3)
			labelStr = parts[0]
			if len(parts) > 1 {
				modStr = parts[1]
			}
			if len(parts) > 2 {
				if i := strings.Index(parts[2], ":"); i >= 0 {
					prioStr = strings.TrimSpace(parts[2][:i])
					desc = strings.TrimSpace(parts[2][i+1:])
				} else {
					prioStr = parts[2]
				}
			}
			if desc == "" && len(chunks) > 4 {
				desc = strings.TrimSpace(strings.Join(chunks[4:], "§"))
			}
		} else {
			labelStr, modStr, prioStr = get(3), get(4), get(5)
			desc = strings.TrimSpace(strings.Join(chunks[min(6, len(chunks)):], "§"))
		}
		if key == "" {
			// ohne Key ist die ganze Zeile die Beschreibung
			desc = strings.TrimSpace(strings.Join(chunks, "§"))
		}
		if desc == "" && key != "" {
			desc = key
		}
		var labelID, moduleID, prioID *int64
		if id, ok := labelIDs[labelStr]; labelStr != "" && ok {
			labelID = &id
		}
		if id, ok := modIDs[modStr]; modStr != "" && ok {
			moduleID = &id
		}
		if id, ok := prioIDs[prioStr]; prioStr != "" && ok {
			prioID = &id
		}
		if existing, ok := byKey[key]; ok {
			_ = existing
			u := TaskUpdate{Description: &desc, Owner: &ownerName, DueDate: due, Result: nil}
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
			t, err := s.CreateTask(ctx, board.Project.Key, desc, "", ownerName, derefI(labelID), derefI(moduleID), derefI(prioID), due, l)
			if err != nil {
				return res, fmt.Errorf("%s: %w", key, err)
			}
			res.Created++
			lastImported = t.Key
		} else {
			// ohne Key: Task trotzdem anlegen (Robustheit)
			if desc != "" && lane != "" {
				if nt, cerr := s.CreateTask(ctx, board.Project.Key, desc, "", ownerName, derefI(labelID), derefI(moduleID), derefI(prioID), due, lane); cerr == nil {
					res.Created++
					lastImported = nt.Key
				} else {
					res.Skipped = append(res.Skipped, line)
				}
			} else {
				res.Skipped = append(res.Skipped, line)
			}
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

// MarkdownTitle liefert den H1-Titel einer Markdown-Datei (leer wenn keiner).
func MarkdownTitle(md string) string {
	for _, l := range strings.Split(md, "\n") {
		lt := strings.TrimSpace(l)
		if strings.HasPrefix(lt, "# ") && !strings.HasPrefix(lt, "## ") {
			return strings.TrimSpace(strings.TrimPrefix(lt, "# "))
		}
	}
	return ""
}
