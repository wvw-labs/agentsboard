package service

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// TaskFilter narrows a task list (used by the board and search).
type TaskFilter struct {
	ProjectRef string // empty = all projects
	Owner      string
	Lane       string // lane name
	Label      string // label name
	Module     string // module name
	Priority   string // priority name
	Status     string // "open", "done" or a lane name
	DueBefore  *time.Time
	DueAfter   *time.Time
	Overdue    bool
	DueRange   string // today, tomorrow, dayafter, week, month, overdue
	Text       string
	Limit      int // 0 = no limit
}

// SearchTasks searches tasks across (or within) projects.
func (s *Service) SearchTasks(ctx context.Context, f TaskFilter) ([]Task, error) {
	var conds []string
	var args []any
	if f.ProjectRef != "" {
		conds = append(conds, "(UPPER(p.key) = UPPER(?) OR t.project_id = ?)")
		args = append(args, f.ProjectRef, f.ProjectRef)
	}
	if f.Owner != "" {
		if f.Owner == "none" {
			// Sentinel "none": nur Tasks ohne Agent/Owner
			conds = append(conds, "t.owner = ''")
		} else {
			conds = append(conds, "t.owner = ?")
			args = append(args, f.Owner)
		}
	}
	if f.Lane != "" {
		conds = append(conds, "l.name = ?")
		args = append(args, f.Lane)
	}
	if f.Label != "" {
		conds = append(conds, "lb.name = ?")
		args = append(args, f.Label)
	}
	if f.Module != "" {
		conds = append(conds, "m.name = ?")
		args = append(args, f.Module)
	}
	if f.Priority != "" {
		conds = append(conds, "pr.name = ?")
		args = append(args, f.Priority)
	}
	if f.Status != "" {
		switch strings.ToLower(f.Status) {
		case "open":
			conds = append(conds, "l.is_done = 0")
		case "done":
			conds = append(conds, "l.is_done = 1")
		default:
			conds = append(conds, "l.name = ?")
			args = append(args, f.Status)
		}
	}
	if f.DueBefore != nil {
		conds = append(conds, "t.due_date IS NOT NULL AND t.due_date < ?")
		args = append(args, FormatDue(*f.DueBefore))
	}
	if f.DueAfter != nil {
		conds = append(conds, "t.due_date IS NOT NULL AND t.due_date > ?")
		args = append(args, FormatDue(*f.DueAfter))
	}
	if f.Overdue {
		conds = append(conds, "l.is_done = 0 AND t.due_date IS NOT NULL AND t.due_date < ?")
		args = append(args, todayStr())
	}
	if f.DueRange != "" {
		now := time.Now()
		var from, to time.Time
		switch f.DueRange {
		case "today":
			from, to = startOfDay(now), startOfDay(now).AddDate(0, 0, 1)
		case "tomorrow":
			from, to = startOfDay(now).AddDate(0, 0, 1), startOfDay(now).AddDate(0, 0, 2)
		case "dayafter":
			from, to = startOfDay(now).AddDate(0, 0, 2), startOfDay(now).AddDate(0, 0, 3)
		case "week":
			wd := int((now.Weekday() + 6) % 7) // Montag = 0
			from = startOfDay(now).AddDate(0, 0, -wd)
			to = from.AddDate(0, 0, 7)
		case "month":
			from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
			to = from.AddDate(0, 1, 0)
		case "overdue":
			conds = append(conds, "l.is_done = 0 AND t.due_date IS NOT NULL AND t.due_date < ?")
			args = append(args, todayStr())
		}
		if f.DueRange != "overdue" {
			conds = append(conds, "t.due_date IS NOT NULL AND t.due_date >= ? AND t.due_date < ?")
			args = append(args, FormatDue(from), FormatDue(to))
		}
	}
	if f.Text != "" {
		conds = append(conds, "t.description LIKE ? COLLATE NOCASE")
		args = append(args, "%"+f.Text+"%")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	order := "ORDER BY t.lane_id, t.position, t.id"
	if f.Limit > 0 {
		// LIMIT hängt an die Sortierung, ersetzt sie nicht.
		order = fmt.Sprintf("%s LIMIT %d", order, f.Limit)
	}
	return s.queryTasksRaw(ctx, taskSelectSQL+" "+where+" "+order, args...)
}

func (s *Service) queryTasksRaw(ctx context.Context, query string, args ...any) ([]Task, error) {
	rows, err := s.db.SQLDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// FilterTasks applies a TaskFilter to an in-memory task slice (board view).
func FilterTasks(tasks []Task, f TaskFilter) []Task {
	var out []Task
	for _, t := range tasks {
		if f.Owner != "" {
			// Sentinel "none": nur Tasks ohne Agent/Owner
			if f.Owner == "none" {
				if t.Owner != "" {
					continue
				}
			} else if t.Owner != f.Owner {
				continue
			}
		}
		if f.Label != "" && t.LabelName != f.Label {
			continue
		}
		if f.Module != "" && t.ModuleName != f.Module {
			continue
		}
		if f.Priority != "" && t.PriorityName != f.Priority {
			continue
		}
		if f.DueRange != "" && !dueInRange(t, f.DueRange) {
			continue
		}
		if f.Status != "" {
			switch strings.ToLower(f.Status) {
			case "open":
				// Backlog zählt nicht als "offen" — es fällt aus den Automatismen
				if t.LaneIsDone || isBacklogLane(t.LaneName) {
					continue
				}
			case "done":
				if !t.LaneIsDone {
					continue
				}
			default:
				if t.LaneName != f.Status {
					continue
				}
			}
		}
		if f.DueBefore != nil && (t.DueDate == nil || !t.DueDate.Before(*f.DueBefore)) {
			continue
		}
		if f.DueAfter != nil && (t.DueDate == nil || !t.DueDate.After(*f.DueAfter)) {
			continue
		}
		if f.Overdue && !t.Overdue {
			continue
		}
		if f.Text != "" && !strings.Contains(strings.ToLower(t.Description), strings.ToLower(f.Text)) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// TaskOwners returns the distinct non-empty owners of a project's tasks.
func (s *Service) TaskOwners(ctx context.Context, projectID int64) ([]string, error) {
	rows, err := s.db.SQLDB().QueryContext(ctx, `SELECT DISTINCT owner FROM tasks WHERE project_id = ? AND owner != '' ORDER BY owner`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// dueInRange prübt die Fälligkeits-Kategorien für den Board-Filter.
func dueInRange(t Task, rng string) bool {
	if t.DueDate == nil {
		return rng == "overdue" && false
	}
	now := time.Now()
	d := *t.DueDate
	switch rng {
	case "today":
		return sameDay(d, now)
	case "tomorrow":
		return sameDay(d, now.AddDate(0, 0, 1))
	case "dayafter":
		return sameDay(d, now.AddDate(0, 0, 2))
	case "week":
		wd := int((now.Weekday() + 6) % 7)
		ws := startOfDay(now).AddDate(0, 0, -wd)
		return !d.Before(ws) && d.Before(ws.AddDate(0, 0, 7))
	case "month":
		ms := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		return !d.Before(ms) && d.Before(ms.AddDate(0, 1, 0))
	case "overdue":
		return !t.LaneIsDone && FormatDue(d) < todayStr()
	}
	return true
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
