package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"agentsboard/internal/db"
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
			// Mehrzeilige Beschreibung (Subtask-Schritte): Folgezeilen mit
			// 4 Spaces einrücken — wie beim result.
			descLines := strings.Split(t.Description, "\n")
			fmt.Fprintf(&sb, "%s § %s § %s § %s\n", labelStr, modStr, prioStr, descLines[0])
			for _, cont := range descLines[1:] {
				if cont == "" {
					sb.WriteString("    \n")
				} else {
					sb.WriteString("    " + cont + "\n")
				}
			}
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
	// Unknown listet Keys aus dem Markdown, die im Projekt noch nicht
	// existierten und mit eigener Kennung neu angelegt wurden.
	Unknown []string
}

// ImportMarkdown liest das Markdown-Format zurück ins Projekt. Bestehende
// Keys werden aktualisiert, neue Zeilen angelegt; nicht erwähnte Tasks
// bleiben unangetastet. Unbekannte Lane-Headings => Fehler.
func (s *Service) ImportMarkdown(ctx context.Context, ref, md string) (ImportResult, error) {
	var res ImportResult
	// H1 = Projektname, alles bis zum ersten H2 = Beschreibung
	h1Name, h1Desc := ParseMarkdownHeader(md)
	// Der ganze Import läuft in EINER Transaktion: ein Fehler in einer
	// Zeile lässt die DB unverändert (alles oder nichts).
	err := s.db.Tx(ctx, func(tx db.TxIface) error {
		p, perr := findProject(ctx, tx, ref)
		if perr != nil {
			if !errors.Is(perr, ErrNotFound) {
				return perr
			}
			// Projekt existiert nicht: aus H1 anlegen. ref wird Key,
			// wenn er als Key taugt; sonst ableiten.
			name := h1Name
			if name == "" {
				name = ref
			}
			key := strings.TrimSpace(ref)
			if !validProjectKey(key) {
				k, kerr := uniqueKey(ctx, tx, name)
				if kerr != nil {
					return kerr
				}
				key = k
			}
			p, perr = s.createProjectTx(ctx, tx, name, key, h1Desc)
			if perr != nil {
				return perr
			}
		} else if (h1Name != "" && h1Name != p.Name) || h1Desc != p.Description {
			name := h1Name
			if name == "" {
				name = p.Name
			}
			if _, uerr := s.updateProjectTx(ctx, tx, p.ID, name, h1Desc, h1Name != "", true); uerr != nil {
				return uerr
			}
		}
		board, berr := s.boardTx(ctx, tx, p.ID)
		if berr != nil {
			return berr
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
		for _, pr := range board.Priorities {
			prioIDs[pr.Name] = pr.ID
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
				if _, err := s.updateTaskTx(ctx, tx, lastImported, u); err != nil {
					return err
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
				if t, terr := time.Parse("2006-01-02", dm[1]); terr == nil {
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
					if j := strings.Index(parts[2], ":"); j >= 0 {
						prioStr = strings.TrimSpace(parts[2][:j])
						desc = strings.TrimSpace(parts[2][j+1:])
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
			// Mehrzeilige Beschreibung: eingerückte Folgezeilen (4 Spaces)
			// gehören zum Description-Slot und werden zusammengesetzt.
			for i+1 < len(rawLines) && strings.HasPrefix(rawLines[i+1], "    ") {
				i++
				cont := strings.TrimSpace(rawLines[i])
				if cont == "" {
					if desc != "" {
						desc += "\n"
					}
					continue
				}
				desc = strings.TrimSpace(desc + "\n" + cont)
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
			if _, exists := byKey[key]; exists && key != "" {
				u := TaskUpdate{Description: &desc, Owner: &ownerName}
				// Leere Slots leeren das Feld explizit — sonst blieben
				// alte Werte nach dem Import stehen.
				zero := int64(0)
				lid := zero
				if labelID != nil {
					lid = *labelID
				}
				u.LabelID = &lid
				mid := zero
				if moduleID != nil {
					mid = *moduleID
				}
				u.ModuleID = &mid
				pid := zero
				if prioID != nil {
					pid = *prioID
				}
				u.PriorityID = &pid
				if due != nil {
					u.DueDate = due
				} else {
					u.ClearDueDate = true
				}
				laneID := laneIDs[l]
				u.LaneID = &laneID
				if _, err := s.updateTaskTx(ctx, tx, key, u); err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
				res.Updated++
				lastImported = key
			} else if key != "" {
				// Unbekannter Key: Task wird mit eigener Kennung angelegt.
				res.Unknown = append(res.Unknown, key)
				t, cerr := s.createTaskTx(ctx, tx, board.Project.Key, desc, "", ownerName, derefI(labelID), derefI(moduleID), derefI(prioID), due, l)
				if cerr != nil {
					return fmt.Errorf("%s: %w", key, cerr)
				}
				res.Created++
				lastImported = t.Key
			} else {
				// ohne Key: Task trotzdem anlegen (Robustheit)
				if desc != "" && lane != "" {
					if nt, cerr := s.createTaskTx(ctx, tx, board.Project.Key, desc, "", ownerName, derefI(labelID), derefI(moduleID), derefI(prioID), due, lane); cerr == nil {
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
		return nil
	})
	if err == nil {
		s.notify()
	}
	return res, err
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
