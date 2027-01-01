package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"agentsboard/internal/db"
)

// ListProjects returns all projects including dashboard statistics.
// ListProjects liefert Projekte; archivedMode: "" = nur laufende,
// "archived" = nur archivierte, "all" = alle.
func (s *Service) ListProjects(ctx context.Context, sort, archivedMode string) ([]Project, error) {
	where := ""
	switch archivedMode {
	case "":
		where = "WHERE p.archived = 0"
	case "archived":
		where = "WHERE p.archived = 1"
	}
	orderBy := "ORDER BY p.created_at DESC, p.id DESC"
	switch sort {
	case "name":
		orderBy = "ORDER BY p.name COLLATE NOCASE, p.id"
	case "activity":
		orderBy = "ORDER BY p.last_activity DESC, p.created_at DESC, p.id DESC"
	}
	rows, err := s.db.SQLDB().QueryContext(ctx, fmt.Sprintf(`
		SELECT p.id, p.key, p.name, p.description, p.next_task_number, p.created_at,
			p.archived, p.last_activity,
			COUNT(t.id),
			COALESCE(SUM(CASE WHEN l.is_done = 1 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN l.name = 'Backlog' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN l.is_done = 0 AND l.name != 'Backlog' AND t.due_date IS NOT NULL AND t.due_date < ? THEN 1 ELSE 0 END), 0)
		FROM projects p
		LEFT JOIN tasks t ON t.project_id = p.id
		LEFT JOIN lanes l ON l.id = t.lane_id
		%s
		GROUP BY p.id
		%s`, where, orderBy), todayStr())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	now := time.Now()
	for rows.Next() {
		var p Project
		var createdAt, lastActivity string
		var archived int
		var done, backlog int
		if err := rows.Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.NextTaskNumber, &createdAt,
			&archived, &lastActivity,
			&p.TotalTasks, &done, &backlog, &p.OverdueTasks); err != nil {
			return nil, err
		}
		p.Archived = archived != 0
		p.DoneTasks = done
		p.OpenTasks = p.TotalTasks - p.DoneTasks - backlog
		if p.TotalTasks > 0 {
			p.Progress = float64(p.DoneTasks) / float64(p.TotalTasks)
		}
		if p.CreatedAt, err = parseTime(createdAt); err != nil {
			return nil, err
		}
		if lastActivity != "" {
			if p.LastActivity, err = parseTime(lastActivity); err != nil {
				return nil, err
			}
		} else {
			p.LastActivity = p.CreatedAt
		}
		_ = now
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProject returns a single project with statistics.
func (s *Service) GetProject(ctx context.Context, ref string) (*Project, error) {
	var p *Project
	err := s.db.TxRead(ctx, func(tx db.TxIface) error {
		var err error
		p, err = findProject(ctx, tx, ref)
		return err
	})
	if err != nil {
		return nil, err
	}
	projects, err := s.ListProjects(ctx, "created", "all")
	if err != nil {
		return nil, err
	}
	for _, pr := range projects {
		if pr.ID == p.ID {
			return &pr, nil
		}
	}
	return p, nil
}

// RequiredLanes sind die Pflicht-Lanes des Workflow-Modells:
// offen -> in bearbeitung -> review -> abgeschlossen.
var RequiredLanes = []struct {
	name   string
	isDone bool
}{{"Offen", false}, {"In Arbeit", false}, {"Review", false}, {"Abgeschlossen", true}}

// BacklogLane ist die immer erste Lane und fällt aus den Workflow-
// Automatismen raus (zählt weder zu "offen" noch zu "erledigt").
const BacklogLane = "Backlog"

func isRequiredLane(name string) bool {
	for _, l := range RequiredLanes {
		if l.name == name {
			return true
		}
	}
	return false
}

func isBacklogLane(name string) bool { return name == BacklogLane }

// NormalizeLanes stellt pro Projekt sicher, dass die Pflicht-Lanes existieren
// und in der Reihenfolge offen/in-bearbeitung/review/abgeschlossen stehen;
// zusätzliche Lanes folgen danach. Idempotent, beim Serverstart aufgerufen.
func (s *Service) NormalizeLanes(ctx context.Context) error {
	return s.txNotify(ctx, func(tx db.TxIface) error {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM projects ORDER BY id`)
		if err != nil {
			return err
		}
		var projIDs []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			projIDs = append(projIDs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		canonical := append([]struct {
			name   string
			isDone bool
		}{{BacklogLane, false}}, RequiredLanes...)
		names := make([]any, 0, len(canonical))
		for _, c := range canonical {
			names = append(names, c.name)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
		for _, pid := range projIDs {
			// Backlog + 4 Workflow-Lanes sicherstellen
			for i, req := range canonical {
				var n int
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM lanes WHERE project_id = ? AND name = ?`, pid, req.name).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					if _, err := tx.ExecContext(ctx, `INSERT INTO lanes (project_id, name, position, is_done) VALUES (?, ?, ?, ?)`,
						pid, req.name, i, boolInt(req.isDone)); err != nil {
						return err
					}
				}
			}
			// Alles andere weg; Tasks gehen nach Backlog. Tasks NACH PROJEKT
			// filterieren, sonst wandern fremde Tasks in diese Backlog-Lane.
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE tasks SET lane_id = (SELECT id FROM lanes WHERE project_id = ? AND name = ?) WHERE project_id = ? AND lane_id NOT IN (SELECT id FROM lanes WHERE project_id = ? AND name IN (%s))`, placeholders),
				append([]any{pid, BacklogLane, pid, pid}, names...)...); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM lanes WHERE project_id = ? AND name NOT IN (%s)`, placeholders),
				append([]any{pid}, names...)...); err != nil {
				return err
			}
			// Reihenfolge: Backlog zuerst, dann die Workflow-Lanes
			for i, req := range canonical {
				if _, err := tx.ExecContext(ctx, `UPDATE lanes SET position = ? WHERE project_id = ? AND name = ?`, i, pid, req.name); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// defaultSeeding data for new projects.
var (
	defaultLanes = []struct {
		name   string
		isDone bool
	}{{"Offen", false}, {"In Arbeit", false}, {"Review", false}, {"Abgeschlossen", true}}
	defaultLabels = []Label{
		{Name: "task", Color: "#3b82f6"},
		{Name: "bug", Color: "#ef4444"},
		{Name: "feature", Color: "#22c55e"},
		{Name: "doc", Color: "#a855f7"},
	}
	defaultModules    = []string{"frontend", "backend", "database"}
	defaultPriorities = []struct {
		name  string
		color string
	}{
		{"none", "#9ca3af"}, {"low", "#60a5fa"}, {"medium", "#fbbf24"}, {"high", "#f97316"}, {"urgent", "#ef4444"},
	}
)

// CreateProject creates a project with defaults (lanes, labels, modules,
// priorities) in one transaction.
func (s *Service) CreateProject(ctx context.Context, name, description string) (*Project, error) {
	return s.createProject(ctx, name, "", description)
}

// CreateProjectKeyed legt ein Projekt mit festem Key an (für Importe,
// bei denen der Ref-Name der Key werden soll).
func (s *Service) CreateProjectKeyed(ctx context.Context, name, key, description string) (*Project, error) {
	k := strings.TrimSpace(key)
	if !projectKeyPattern.MatchString(k) || strings.Trim(k, "0123456789") == "" {
		// Rein numerische Keys (z.B. "99") sind mit Task-IDs nicht zu
		// unterscheiden (findProject interpretiert Ziffern als ID).
		return nil, vErr("Projekt-Key %q ungültig: 2–6 Zeichen aus A–Z und 0–9, mindestens ein Buchstabe.", key)
	}
	return s.createProject(ctx, name, key, description)
}

// projectKeyPattern: Keys aus Großbuchstaben und Ziffern (deriveKey erzeugt
// auch Keys wie AB2 oder A1), 2–6 Zeichen.
var projectKeyPattern = regexp.MustCompile(`^[A-Z0-9]{2,6}$`)

func (s *Service) createProject(ctx context.Context, name, keyOverride, description string) (*Project, error) {
	var created *Project
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		var err error
		created, err = s.createProjectTx(ctx, tx, name, keyOverride, description)
		return err
	})
	return created, err
}

// createProjectTx legt ein Projekt mit Defaults in einer bereits offenen
// Transaktion an (für atomare Importe).
func (s *Service) createProjectTx(ctx context.Context, tx db.TxIface, name, keyOverride, description string) (*Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrEmptyName
	}
	description = strings.TrimSpace(description)
	key := strings.TrimSpace(keyOverride)
	if key == "" {
		k, err := uniqueKey(ctx, tx, name)
		if err != nil {
			return nil, err
		}
		key = k
	}
	now := fmtTime(time.Now())
	res, err := tx.ExecContext(ctx,
		`INSERT INTO projects (key, name, description, created_at) VALUES (?, ?, ?, ?)`,
		key, name, description, now)
	if err != nil {
		return nil, fmt.Errorf("Projekt anlegen: %w", err)
	}
	id := mustID(res)
	g, err := getGlobalTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	// Lanes sind immer die fixen fünf — auch bei manipulierten Settings.
	projectLanes := canonicalProjectLanes()
	for i, l := range projectLanes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO lanes (project_id, name, position, is_done) VALUES (?, ?, ?, ?)`,
			id, l.Name, i, boolInt(l.IsDone)); err != nil {
			return nil, err
		}
	}
	for _, l := range g.Labels {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO labels (project_id, name, color) VALUES (?, ?, ?)`,
			id, l.Name, l.Color); err != nil {
			return nil, err
		}
	}
	for _, m := range g.Modules {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO modules (project_id, name) VALUES (?, ?)`, id, m); err != nil {
			return nil, err
		}
	}
	for i, pr := range g.Priorities {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO priorities (project_id, name, color, rank) VALUES (?, ?, ?, ?)`,
			id, pr.Name, pr.Color, i); err != nil {
			return nil, err
		}
	}
	for _, o := range g.Owners {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO project_owners (project_id, owner) VALUES (?, ?)`, id, o); err != nil {
			return nil, err
		}
	}
	return loadProject(ctx, tx, id)
}

// validProjectKey: 2–6 Zeichen A–Z/0–9, mindestens ein Buchstabe (reine
// Ziffern wären mit Task-IDs zu verwechseln).
func validProjectKey(k string) bool {
	k = strings.TrimSpace(k)
	return projectKeyPattern.MatchString(k) && strings.Trim(k, "0123456789") != ""
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpdateProject updates name and/or description. Empty strings clear fields
// that allow it (description); name must not be empty.
func (s *Service) UpdateProject(ctx context.Context, ref, name, description string, setName, setDescription bool) (*Project, error) {
	var out *Project
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		p, err := findProject(ctx, tx, ref)
		if err != nil {
			return err
		}
		var uerr error
		out, uerr = s.updateProjectTx(ctx, tx, p.ID, name, description, setName, setDescription)
		return uerr
	})
	return out, err
}

// updateProjectTx ist das Projekt-Update in einer bereits offenen Transaktion.
func (s *Service) updateProjectTx(ctx context.Context, tx db.TxIface, id int64, name, description string, setName, setDescription bool) (*Project, error) {
	if setName {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, ErrEmptyName
		}
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET name = ? WHERE id = ?`, name, id); err != nil {
			return nil, err
		}
	}
	if setDescription {
		description = strings.TrimSpace(description)
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET description = ? WHERE id = ?`, description, id); err != nil {
			return nil, err
		}
	}
	s.touchActivity(ctx, tx, id)
	return loadProject(ctx, tx, id)
}

// DeleteProject removes a project and everything belonging to it (cascade).
func (s *Service) DeleteProject(ctx context.Context, ref string) error {
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		p, err := findProject(ctx, tx, ref)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, p.ID)
		return err
	})
	return err
}

// GetBoard returns the full project state.
func (s *Service) GetBoard(ctx context.Context, ref string) (*Board, error) {
	var b Board
	err := s.db.TxRead(ctx, func(tx db.TxIface) error {
		p, err := findProject(ctx, tx, ref)
		if err != nil {
			return err
		}
		b.Project = *p
		if b.Lanes, err = queryLanes(ctx, tx, p.ID); err != nil {
			return err
		}
		if b.Labels, err = queryLabels(ctx, tx, p.ID); err != nil {
			return err
		}
		if b.Modules, err = queryModules(ctx, tx, p.ID); err != nil {
			return err
		}
		if b.Priorities, err = queryPriorities(ctx, tx, p.ID); err != nil {
			return err
		}
		if b.Tasks, err = queryTasks(ctx, tx, `WHERE t.project_id = ?`, p.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func queryLanes(ctx context.Context, tx db.TxIface, projectID int64) ([]Lane, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, project_id, name, position, is_done FROM lanes WHERE project_id = ? ORDER BY position, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Lane
	for rows.Next() {
		var l Lane
		var isDone int
		if err := rows.Scan(&l.ID, &l.ProjectID, &l.Name, &l.Position, &isDone); err != nil {
			return nil, err
		}
		l.IsDone = isDone != 0
		l.IsFixed = isRequiredLane(l.Name) || isBacklogLane(l.Name)
		out = append(out, l)
	}
	return out, rows.Err()
}

func queryLabels(ctx context.Context, tx db.TxIface, projectID int64) ([]Label, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, project_id, name, color FROM labels WHERE project_id = ? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Label
	for rows.Next() {
		var l Label
		if err := rows.Scan(&l.ID, &l.ProjectID, &l.Name, &l.Color); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func queryModules(ctx context.Context, tx db.TxIface, projectID int64) ([]Module, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, project_id, name FROM modules WHERE project_id = ? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Module
	for rows.Next() {
		var m Module
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Name); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func queryPriorities(ctx context.Context, tx db.TxIface, projectID int64) ([]Priority, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, project_id, name, color, rank FROM priorities WHERE project_id = ? ORDER BY rank, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Priority
	for rows.Next() {
		var p Priority
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.Name, &p.Color, &p.Rank); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func queryTasks(ctx context.Context, tx db.TxIface, where string, args ...any) ([]Task, error) {
	rows, err := tx.QueryContext(ctx, taskSelectSQL+` `+where+` ORDER BY t.lane_id, t.position, t.id`, args...)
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

// GetTask resolves a task by ID or KEY-n.
func (s *Service) GetTask(ctx context.Context, ref string) (*Task, error) {
	var t *Task
	err := s.db.TxRead(ctx, func(tx db.TxIface) error {
		var err error
		t, err = resolveTaskRef(ctx, tx, ref)
		return err
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// laneOfProject verifies the lane exists and belongs to the project.
func laneOfProject(ctx context.Context, tx db.TxIface, laneID, projectID int64) (*Lane, error) {
	var l Lane
	var isDone, pos int
	err := tx.QueryRowContext(ctx, `SELECT id, project_id, name, position, is_done FROM lanes WHERE id = ?`, laneID).
		Scan(&l.ID, &l.ProjectID, &l.Name, &pos, &isDone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Lane %d: %w", laneID, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	l.Position = pos
	l.IsDone = isDone != 0
	if l.ProjectID != projectID {
		return nil, ErrLaneNotInProj
	}
	return &l, nil
}

// checkBelongs verifies a labels/modules/priorities FK belongs to the project.
func checkBelongs(ctx context.Context, tx db.TxIface, table string, id int64, projectID int64) error {
	if id == 0 {
		return nil
	}
	var owner int64
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT project_id FROM %s WHERE id = ?`, table), id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s %d: %w", table, id, ErrNotFound)
	}
	if err != nil {
		return err
	}
	if owner != projectID {
		return ErrForeignEntity
	}
	return nil
}

// renumberLane makes positions 0..n-1 gapless for a lane.
func renumberLane(ctx context.Context, tx db.TxIface, laneID int64) error {
	trows, err := tx.QueryContext(ctx, `SELECT id FROM tasks WHERE lane_id = ? ORDER BY position, id`, laneID)
	if err != nil {
		return err
	}
	defer trows.Close()
	var ids []int64
	for trows.Next() {
		var id int64
		if err := trows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := trows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET position = ? WHERE id = ?`, i, id); err != nil {
			return err
		}
	}
	return nil
}

// insertAt inserts taskID at position pos in laneID and renumbers.
func insertAt(ctx context.Context, tx db.TxIface, laneID, taskID int64, pos int) error {
	if pos < 0 {
		pos = 0
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET position = position + 1, lane_id = ? WHERE lane_id = ? AND position >= ? AND id != ?`,
		laneID, laneID, pos, taskID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET position = ?, lane_id = ? WHERE id = ?`, pos, laneID, taskID); err != nil {
		return err
	}
	return renumberLane(ctx, tx, laneID)
}

// CreateTask creates a task in the given (or first) lane.
func (s *Service) CreateTask(ctx context.Context, projectRef, description, result, owner string, labelID, moduleID, priorityID int64, dueDate *time.Time, laneRef string) (*Task, error) {
	if _, err := validateDescription(description); err != nil {
		return nil, err
	}
	if _, err := validateResult(result); err != nil {
		return nil, err
	}
	if err := ValidateOwner(owner); err != nil {
		return nil, err
	}
	var t *Task
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		var err error
		t, err = s.createTaskTx(ctx, tx, projectRef, description, result, owner, labelID, moduleID, priorityID, dueDate, laneRef)
		return err
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// createTaskTx ist der Task-Insert in einer bereits offenen Transaktion
// (für atomare Importe).
func (s *Service) createTaskTx(ctx context.Context, tx db.TxIface, projectRef, description, result, owner string, labelID, moduleID, priorityID int64, dueDate *time.Time, laneRef string) (*Task, error) {
	desc, err := validateDescription(description)
	if err != nil {
		return nil, err
	}
	result, err = validateResult(result)
	if err != nil {
		return nil, err
	}
	if err := ValidateOwner(owner); err != nil {
		return nil, err
	}
	p, err := findProject(ctx, tx, projectRef)
	if err != nil {
		return nil, err
	}
	lane, err := resolveLaneRef(ctx, tx, p.ID, laneRef)
	if err != nil {
		return nil, err
	}
	if err := checkBelongs(ctx, tx, "labels", labelID, p.ID); err != nil {
		return nil, err
	}
	if err := checkBelongs(ctx, tx, "modules", moduleID, p.ID); err != nil {
		return nil, err
	}
	if err := checkBelongs(ctx, tx, "priorities", priorityID, p.ID); err != nil {
		return nil, err
	}
	var dueStr any
	if dueDate != nil {
		dueStr = FormatDue(*dueDate)
	}
	now := fmtTime(time.Now())
	// Neuer Task hängt ans Ende der Lane (Anlage-Reihenfolge).
	res, err := tx.ExecContext(ctx, `
		INSERT INTO tasks (project_id, number, lane_id, position, description, result, owner, label_id, module_id, priority_id, due_date, created_at, updated_at)
		VALUES (?, ?, ?, (SELECT COALESCE(MAX(position) + 1, 0) FROM tasks WHERE lane_id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.NextTaskNumber, lane.ID, lane.ID, desc, strings.TrimSpace(result), owner, nilIfZero(labelID), nilIfZero(moduleID), nilIfZero(priorityID), dueStr, now, now)
	if err != nil {
		return nil, fmt.Errorf("Task anlegen: %w", err)
	}
	taskID := mustID(res)
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET next_task_number = next_task_number + 1 WHERE id = ?`, p.ID); err != nil {
		return nil, err
	}
	if err := renumberLane(ctx, tx, lane.ID); err != nil {
		return nil, err
	}
	s.touchActivity(ctx, tx, p.ID)
	return resolveTaskRef(ctx, tx, fmt.Sprintf("%d", taskID))
}

func nilIfZero(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// resolveLaneRef picks the lane by ID, name or "first lane" fallback.
func resolveLaneRef(ctx context.Context, tx db.TxIface, projectID int64, ref string) (*Lane, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		var first Lane
		var isDone, pos int
		err := tx.QueryRowContext(ctx, `SELECT id, project_id, name, position, is_done FROM lanes WHERE project_id = ? ORDER BY position, id LIMIT 1`, projectID).
			Scan(&first.ID, &first.ProjectID, &first.Name, &pos, &isDone)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("Projekt hat keine Lane: %w", ErrNotFound)
		}
		if err != nil {
			return nil, err
		}
		first.Position = pos
		first.IsDone = isDone != 0
		return &first, nil
	}
	if id, err := parseInt(ref); err == nil {
		return laneOfProject(ctx, tx, id, projectID)
	}
	var l Lane
	var isDone, pos int
	err := tx.QueryRowContext(ctx, `SELECT id, project_id, name, position, is_done FROM lanes WHERE project_id = ? AND name = ? ORDER BY position LIMIT 1`, projectID, ref).
		Scan(&l.ID, &l.ProjectID, &l.Name, &pos, &isDone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Lane %q: %w", ref, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	l.Position = pos
	l.IsDone = isDone != 0
	return &l, nil
}

// UpdateTask applies partial updates. Nil pointer fields stay unchanged;
// empty strings for owner/label/module/priority clear them, "" for dueDate
// clears the due date.
type TaskUpdate struct {
	Description  *string
	Result       *string
	Owner        *string
	LabelID      *int64 // 0 clears
	ModuleID     *int64 // 0 clears
	PriorityID   *int64 // 0 clears
	DueDate      *time.Time
	ClearDueDate bool
	LaneID       *int64
}

func (s *Service) UpdateTask(ctx context.Context, ref string, u TaskUpdate) (*Task, error) {
	if u.Owner != nil {
		if err := ValidateOwner(*u.Owner); err != nil {
			return nil, err
		}
	}
	var t *Task
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		var err error
		t, err = s.updateTaskTx(ctx, tx, ref, u)
		return err
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// updateTaskTx ist das Task-Update in einer bereits offenen Transaktion
// (für atomare Importe).
func (s *Service) updateTaskTx(ctx context.Context, tx db.TxIface, ref string, u TaskUpdate) (*Task, error) {
	old, err := resolveTaskRef(ctx, tx, ref)
	if err != nil {
		return nil, err
	}
	desc := old.Description
	result := old.Result
	owner := old.Owner
	labelID, moduleID, priorityID := int64(0), int64(0), int64(0)
	if old.LabelID != nil {
		labelID = *old.LabelID
	}
	if old.ModuleID != nil {
		moduleID = *old.ModuleID
	}
	if old.PriorityID != nil {
		priorityID = *old.PriorityID
	}
	var dueDate *time.Time
	if old.DueDate != nil {
		dueDate = old.DueDate
	}
	laneID := old.LaneID

	if u.Description != nil {
		if desc, err = validateDescription(*u.Description); err != nil {
			return nil, err
		}
	}
	if u.Result != nil {
		result, err = validateResult(*u.Result)
		if err != nil {
			return nil, err
		}
	}
	if u.Owner != nil {
		owner = strings.TrimSpace(*u.Owner)
	}
	if u.LabelID != nil {
		labelID = *u.LabelID
	}
	if u.ModuleID != nil {
		moduleID = *u.ModuleID
	}
	if u.PriorityID != nil {
		priorityID = *u.PriorityID
	}
	if u.DueDate != nil {
		d := *u.DueDate
		dueDate = &d
	}
	if u.ClearDueDate {
		dueDate = nil
	}
	laneChanged := u.LaneID != nil && *u.LaneID != old.LaneID
	if u.LaneID != nil {
		laneID = *u.LaneID
	}
	if err := checkBelongs(ctx, tx, "labels", labelID, old.ProjectID); err != nil {
		return nil, err
	}
	if err := checkBelongs(ctx, tx, "modules", moduleID, old.ProjectID); err != nil {
		return nil, err
	}
	if err := checkBelongs(ctx, tx, "priorities", priorityID, old.ProjectID); err != nil {
		return nil, err
	}
	if _, err := laneOfProject(ctx, tx, laneID, old.ProjectID); err != nil {
		return nil, err
	}
	var dueStr any
	if dueDate != nil {
		dueStr = FormatDue(*dueDate)
	}
	s.touchActivity(ctx, tx, old.ProjectID)
	if laneChanged {
		// Beim Lane-Wechsel hängt der Task ans Ende der Ziel-Lane.
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks SET description = ?, result = ?, owner = ?, label_id = ?, module_id = ?, priority_id = ?, due_date = ?, lane_id = ?,
				position = (SELECT COALESCE(MAX(position) + 1, 0) FROM tasks WHERE lane_id = ? AND id != ?), updated_at = ?
			WHERE id = ?`,
			desc, result, owner, nilIfZero(labelID), nilIfZero(moduleID), nilIfZero(priorityID), dueStr, laneID, laneID, old.ID, fmtTime(time.Now()), old.ID); err != nil {
			return nil, err
		}
	} else if _, err := tx.ExecContext(ctx, `
		UPDATE tasks SET description = ?, result = ?, owner = ?, label_id = ?, module_id = ?, priority_id = ?, due_date = ?, lane_id = ?, updated_at = ?
		WHERE id = ?`,
		desc, result, owner, nilIfZero(labelID), nilIfZero(moduleID), nilIfZero(priorityID), dueStr, laneID, fmtTime(time.Now()), old.ID); err != nil {
		return nil, err
	}
	return resolveTaskRef(ctx, tx, fmt.Sprintf("%d", old.ID))
}

// DeleteTask deletes a task and closes the position gap.
func (s *Service) DeleteTask(ctx context.Context, ref string) error {
	return s.txNotify(ctx, func(tx db.TxIface) error {
		t, err := resolveTaskRef(ctx, tx, ref)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, t.ID); err != nil {
			return err
		}
		s.touchActivity(ctx, tx, t.ProjectID)
		return renumberLane(ctx, tx, t.LaneID)
	})
}

// MoveTask moves a task to a lane. If orderedIDs is non-empty it defines the
// full visible order of the target lane after the move (hidden tasks keep
// their relative order in the remaining slots). Otherwise the task is placed
// at position (clamped) in the lane.
func (s *Service) MoveTask(ctx context.Context, ref string, laneRef string, position int, orderedIDs []int64) (*Task, error) {
	var t *Task
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		task, err := resolveTaskRef(ctx, tx, ref)
		if err != nil {
			return err
		}
		lane, err := resolveLaneRef(ctx, tx, task.ProjectID, laneRef)
		if err != nil {
			return err
		}
		if len(orderedIDs) > 0 {
			if err := s.mergeOrder(ctx, tx, lane.ID, task, orderedIDs); err != nil {
				return err
			}
		} else {
			if err := insertAt(ctx, tx, lane.ID, task.ID, position); err != nil {
				return err
			}
		}
		t, err = resolveTaskRef(ctx, tx, fmt.Sprintf("%d", task.ID))
		return err
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// mergeOrder applies a desired visible order to a lane. Hidden tasks (not in
// orderedIDs) keep their relative order and fill the remaining positions in
// the regions where they originally were.
func (s *Service) mergeOrder(ctx context.Context, tx db.TxIface, laneID int64, moved *Task, orderedIDs []int64) error {
	movedTaskID := moved.ID
	// Make sure the moved task is in the target lane before ordering.
	if moved.LaneID != laneID {
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET lane_id = ?, position = 999999 WHERE id = ?`, laneID, movedTaskID); err != nil {
			return err
		}
		s.touchActivity(ctx, tx, moved.ProjectID)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM tasks WHERE lane_id = ? ORDER BY position, id`, laneID)
	if err != nil {
		return err
	}
	var all []int64
	seen := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		all = append(all, id)
		seen[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	visible := make([]int64, 0, len(orderedIDs)+1)
	inVisible := map[int64]bool{}
	for _, id := range orderedIDs {
		if seen[id] && !inVisible[id] {
			visible = append(visible, id)
			inVisible[id] = true
		}
	}
	if seen[movedTaskID] && !inVisible[movedTaskID] {
		// The client omitted the moved task; put it at the end.
		visible = append(visible, movedTaskID)
		inVisible[movedTaskID] = true
	}
	hidden := []int64{}
	for _, id := range all {
		if !inVisible[id] {
			hidden = append(hidden, id)
		}
	}
	// Walk the original order; slots that held a visible task take the next
	// id from the desired visible order, slots that held a hidden task take
	// the next hidden id. This preserves both relative orders.
	// Positions are not unique-constrained, so assign slot positions directly.
	vi, hi := 0, 0
	for pos, id := range all {
		var next int64
		if inVisible[id] {
			next = visible[vi]
			vi++
		} else {
			next = hidden[hi]
			hi++
		}
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET position = ? WHERE id = ?`, pos, next); err != nil {
			return err
		}
	}
	return nil
}

// ArchiveProject archived or unarchives a project.
func (s *Service) ArchiveProject(ctx context.Context, ref string, archived bool) error {
	return s.txNotify(ctx, func(tx db.TxIface) error {
		p, err := findProject(ctx, tx, ref)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE projects SET archived = ?, last_activity = ? WHERE id = ?`,
			boolInt(archived), fmtTime(time.Now()), p.ID)
		return err
	})
}

// touchActivity marks the project's last activity. Der Notifier feuert
// einmal pro Mutation nach dem Commit (txNotify), nicht hier.
func (s *Service) touchActivity(ctx context.Context, tx db.TxIface, projectID int64) {
	_, _ = tx.ExecContext(ctx, `UPDATE projects SET last_activity = ? WHERE id = ?`, fmtTime(time.Now()), projectID)
}

// ProjectOwners returns the owners enabled for a project.
func (s *Service) ProjectOwners(ctx context.Context, projectID int64) ([]string, error) {
	rows, err := s.db.SQLDB().QueryContext(ctx,
		`SELECT owner FROM project_owners WHERE project_id = ? ORDER BY owner`, projectID)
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

// SetProjectOwners replaces the enabled owners of a project.
func (s *Service) SetProjectOwners(ctx context.Context, projectID int64, owners []string) error {
	return s.txNotify(ctx, func(tx db.TxIface) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_owners WHERE project_id = ?`, projectID); err != nil {
			return err
		}
		for _, o := range owners {
			o = strings.TrimSpace(o)
			if o == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO project_owners (project_id, owner) VALUES (?, ?)`, projectID, o); err != nil {
				return err
			}
		}
		s.touchActivity(ctx, tx, projectID)
		return nil
	})
}

// TasksByOwner returns tasks owned by the given owner (optionally limited
// to a project and a lane; lane applies before the limit).
func (s *Service) TasksByOwner(ctx context.Context, owner, projectRef string, limit int, lane string) ([]Task, error) {
	return s.SearchTasks(ctx, TaskFilter{Owner: owner, ProjectRef: projectRef, Limit: limit, Lane: lane})
}

// CountProjects returns the number of projects.
func (s *Service) CountProjects(ctx context.Context) (int, error) {
	var n int
	err := s.db.SQLDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&n)
	return n, err
}

// ReassignOwner überträgt alle Tasks eines Owners auf einen anderen
// (projectRef leer = alle Projekte). Das Ziel muss ein bekannter Owner
// sein; das Update läuft als einzelnes SQL-Statement in einer Transaktion.
func (s *Service) ReassignOwner(ctx context.Context, from, to, projectRef string) error {
	if err := ValidateOwner(to); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx db.TxIface) error {
		// Ziel muss ein bekannter Owner sein (global oder im Projekt).
		known := false
		if g, err := getGlobalTx(ctx, tx); err == nil {
			known = containsStr(g.Owners, to)
		}
		if !known && projectRef != "" {
			p, err := findProject(ctx, tx, projectRef)
			if err != nil {
				return err
			}
			rows, err := tx.QueryContext(ctx, `SELECT owner FROM project_owners WHERE project_id = ?`, p.ID)
			if err != nil {
				return err
			}
			var po []string
			for rows.Next() {
				var o string
				if err := rows.Scan(&o); err != nil {
					rows.Close()
					return err
				}
				po = append(po, o)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			known = containsStr(po, to)
		}
		if !known {
			return vErr("Ziel-Agent %q ist nicht bekannt — bitte erst als Owner anlegen.", to)
		}
		query := `UPDATE tasks SET owner = ?, updated_at = ? WHERE owner = ?`
		args := []any{to, fmtTime(time.Now()), from}
		if projectRef != "" {
			p, err := findProject(ctx, tx, projectRef)
			if err != nil {
				return err
			}
			query += ` AND project_id = ?`
			args = append(args, p.ID)
		}
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return err
		}
		return nil
	})
}
