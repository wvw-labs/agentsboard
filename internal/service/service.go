// Package service contains the business logic of the Kanban app: entities,
// validation, default seeding and all operations used by both the web layer
// and the MCP server. No SQL lives outside this package.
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

// Errors returned by the service layer. Callers map them to UI or MCP errors.
var (
	ErrNotFound       = errors.New("nicht gefunden")
	ErrInvalid        = errors.New("ungültige Eingabe")
	ErrLastLane       = errors.New("die letzte Lane kann nicht gelöscht werden")
	ErrLaneHasTasks   = errors.New("Lane enthält Tasks; bitte Ziel-lane angeben")
	ErrLaneNotInProj  = errors.New("Lane gehört nicht zu diesem Projekt")
	ErrForeignEntity  = errors.New("Entity gehört nicht zu diesem Projekt")
	ErrKeyTaken       = errors.New("Projekt-Key bereits vergeben")
	ErrEmptyName      = errors.New("Name darf nicht leer sein")
	ErrTooManyResults = errors.New("zu viele Treffer")
)

// Validation Error carries a German user-facing message.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// Err returns the wrapped sentinel for errors.Is checks.
func (e *ValidationError) Unwrap() error { return ErrInvalid }

func vErr(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}

// Entities

type Project struct {
	ID             int64     `json:"id"`
	Key            string    `json:"key"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	NextTaskNumber int64     `json:"next_task_number"`
	CreatedAt      time.Time `json:"created_at"`
	TotalTasks     int       `json:"total_tasks"`
	OpenTasks      int       `json:"open_tasks"`
	DoneTasks      int       `json:"done_tasks"`
	OverdueTasks   int       `json:"overdue_tasks"`
	Progress       float64   `json:"progress"` // 0..1
	Archived       bool      `json:"archived"`
	LastActivity   time.Time `json:"last_activity"`
}

type Lane struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	IsDone    bool   `json:"is_done"`
	IsFixed   bool   `json:"is_fixed"` // Pflicht-Lane (offen/in-bearbeitung/review/abgeschlossen)
}

type Label struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
}

type Module struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
}

type Priority struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Rank      int    `json:"rank"`
}

type Task struct {
	ID            int64      `json:"id"`
	ProjectID     int64      `json:"project_id"`
	Number        int64      `json:"number"`
	Key           string     `json:"key"` // KEY-n
	LaneID        int64      `json:"lane_id"`
	LaneName      string     `json:"lane_name"`
	LaneIsDone    bool       `json:"lane_is_done"`
	Position      int        `json:"position"`
	Description   string     `json:"description"`
	Result        string     `json:"result"`
	Owner         string     `json:"owner"`
	LabelID       *int64     `json:"label_id"`
	LabelName     string     `json:"label_name"`
	LabelColor    string     `json:"label_color"`
	ModuleID      *int64     `json:"module_id"`
	ModuleName    string     `json:"module_name"`
	PriorityID    *int64     `json:"priority_id"`
	PriorityName  string     `json:"priority_name"`
	PriorityColor string     `json:"priority_color"`
	DueDate       *time.Time `json:"due_date"`
	Overdue       bool       `json:"overdue"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Board is the full state of one project.
type Board struct {
	Project    Project    `json:"project"`
	Lanes      []Lane     `json:"lanes"`
	Labels     []Label    `json:"labels"`
	Modules    []Module   `json:"modules"`
	Priorities []Priority `json:"priorities"`
	Tasks      []Task     `json:"tasks"`
}

// Service is the business logic facade.
type Service struct {
	db       *db.DB
	onChange func() // wird nach jeder Mutation ausgelöst (Live-Updates)
}

// New creates a Service.
func New(d *db.DB) *Service { return &Service{db: d} }

// SetChangeNotifier registers a callback fired after every mutation
// (tasks, lanes, labels, modules, priorities, projects, settings).
func (s *Service) SetChangeNotifier(fn func()) { s.onChange = fn }

func (s *Service) notify() {
	if s.onChange != nil {
		s.onChange()
	}
}

// txNotify runs fn in a transaction and fires the change notifier on
// success — single point for live updates after any mutation.
func (s *Service) txNotify(ctx context.Context, fn func(db.TxIface) error) error {
	if err := s.db.Tx(ctx, fn); err != nil {
		return err
	}
	s.notify()
	return nil
}

const timeFmt = time.RFC3339Nano

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(timeFmt, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func fmtTime(t time.Time) string { return t.UTC().Format(timeFmt) }

func nullableTime(s sql.NullString) (*time.Time, error) {
	if !s.Valid || s.String == "" {
		return nil, nil
	}
	// Fälligkeiten sind reine Datumswerte (YYYY-MM-DD); RFC3339 bleibt
	// als Altformat lesbar.
	if t, err := time.Parse("2006-01-02", s.String); err == nil {
		return &t, nil
	}
	t, err := parseTime(s.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// FormatDue gibt eine Fälligkeit als reines Datum (YYYY-MM-DD) aus — ohne
// Zeitzonenversatz, egal in welcher Location das time.Time steckt.
func FormatDue(t time.Time) string { return t.Format("2006-01-02") }

// todayStr ist das heutige lokale Datum als YYYY-MM-DD.
func todayStr() string { return time.Now().Format("2006-01-02") }

// validateOwner: Owner-Namen sind frei, aber markdown-kompatibel:
// nur a-z, 0-9, _ und -. Kein §, : , @, Leerzeichen — sonst kippt das
// §-Slot-Format beim Export.
func ValidateOwner(name string) error {
	if name == "" {
		return nil
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !ok {
			return vErr("Owner %q enthält ein verbotenes Zeichen — erlaubt sind a-z, 0-9, _ und - (kein §, :, @, Leerzeichen).", name)
		}
	}
	return nil
}

// validateMetaName: Label-/Modul-/Prioritäts-Namen dürfen die Markdown-
// Slots nicht kippen: kein §, :, @, eckige Klammern, kein Zeilenumbruch.
func validateMetaName(name string) error {
	if name == "" {
		return nil
	}
	if strings.ContainsAny(name, "§:@[]\n") {
		return vErr("Name %q enthält ein verbotenes Zeichen — erlaubt ist alles außer §, :, @, [ ] und Newline.", name)
	}
	return nil
}

// validateDescription trims and enforces the 1–1024 rune rule for the title
// (first line). Additional lines are subtask steps ('- [marker] text'),
// each ≤1024 runes; total ≤10000 runes.
// § und : sind erlaubt (Beschreibung ist der letzte Slot und darf beides
// enthalten).
func validateDescription(desc string) (string, error) {
	desc = strings.TrimSpace(desc)
	lines := strings.Split(desc, "\n")
	title := strings.TrimSpace(lines[0])
	n := len([]rune(title))
	if n < 1 {
		return "", vErr("Beschreibung ist Pflicht (1–1024 Zeichen).")
	}
	if n > 1024 {
		return "", vErr("Beschreibung (Titelzeile) hat %d Zeichen, maximal sind 1024 erlaubt.", n)
	}
	out := []string{title}
	total := n
	for _, l := range lines[1:] {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		ln := len([]rune(l))
		if ln > 1024 {
			return "", vErr("Schritt %q hat %d Zeichen, maximal sind 1024 erlaubt.", l, ln)
		}
		total += ln + 1
		if total > 10000 {
			return "", vErr("Beschreibung ist zu groß (max. 10000 Zeichen).")
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), nil
}

// validateResult trimmed and enforces the ≤1024 rune rule.
func validateResult(result string) (string, error) {
	result = strings.TrimSpace(result)
	if n := len([]rune(result)); n > 1024 {
		return "", vErr("Resultat hat %d Zeichen, maximal sind 1024 erlaubt.", n)
	}
	return result, nil
}

// SubTaskStep ist ein abgehakter/ offener Schritt in einer mehrzeiligen
// Beschreibung: '- [marker] text'.
type SubTaskStep struct {
	Marker string // [-] [ ] [+] [~] [x]
	Text   string
}

// DescTitle liefert die erste Zeile einer (möglicherweise mehrzeiligen)
// Beschreibung.
func DescTitle(desc string) string {
	if i := strings.Index(desc, "\n"); i >= 0 {
		return desc[:i]
	}
	return desc
}

// DescSubs extrahiert die Subtask-Zeilen ('- [marker] text') aus einer
// Beschreibung; andere Zeilen werden ignoriert.
func DescSubs(desc string) []SubTaskStep {
	var out []SubTaskStep
	for _, l := range strings.Split(desc, "\n")[1:] {
		l = strings.TrimSpace(l)
		if m := mdSubLine.FindStringSubmatch(l); m != nil {
			out = append(out, SubTaskStep{Marker: m[1], Text: m[2]})
		}
	}
	return out
}

var mdSubLine = regexp.MustCompile(`^- \[(.)\] (.*)$`)

// deriveKey builds a 2–6 char uppercase alphanumeric key from a project name.
// DeriveKey exportiert die Key-Ableitung für Übersteuerungs-Logik.
func DeriveKey(name string) string { return deriveKey(name) }

func deriveKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if r := []rune(s); len(r) > 6 {
		s = string(r[:6])
	}
	for len([]rune(s)) < 2 {
		s += "1"
	}
	return s
}

// uniqueKey resolves collisions by appending a counter, keeping length ≤ 6.
func uniqueKey(ctx context.Context, tx db.TxIface, name string) (string, error) {
	base := deriveKey(name)
	for i := 0; i < 1000; i++ {
		key := base
		if i > 0 {
			suffix := fmt.Sprintf("%d", i+1)
			rs := []rune(base)
			if len(rs)+len(suffix) > 6 {
				key = string(rs[:6-len(suffix)]) + suffix
			} else {
				key = base + suffix
			}
		}
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE key = ?`, key).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists == 0 {
			return key, nil
		}
	}
	return "", ErrKeyTaken
}

// scanProject scans a projects row plus optional stats columns.
func scanProject(row dbQuery) (*Project, error) {
	var p Project
	var createdAt, lastActivity string
	var archived int
	err := row.Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.NextTaskNumber, &createdAt, &archived, &lastActivity)
	if err != nil {
		return nil, err
	}
	p.Archived = archived != 0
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
	return &p, nil
}

type dbQuery interface {
	Scan(dest ...any) error
}

func loadProject(ctx context.Context, tx db.TxIface, id int64) (*Project, error) {
	row := tx.QueryRowContext(ctx, `SELECT id, key, name, description, next_task_number, created_at, archived, last_activity FROM projects WHERE id = ?`, id)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Projekt %d: %w", id, ErrNotFound)
	}
	return p, err
}

// findProject resolves a project by numeric ID or by key (case-insensitive).
func findProject(ctx context.Context, tx db.TxIface, ref string) (*Project, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, vErr("Projekt fehlt.")
	}
	var row *sql.Row
	if id, err := parseInt(ref); err == nil {
		row = tx.QueryRowContext(ctx, `SELECT id, key, name, description, next_task_number, created_at, archived, last_activity FROM projects WHERE id = ?`, id)
	} else {
		row = tx.QueryRowContext(ctx, `SELECT id, key, name, description, next_task_number, created_at, archived, last_activity FROM projects WHERE UPPER(key) = UPPER(?)`, ref)
	}
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Projekt %q: %w", ref, ErrNotFound)
	}
	return p, err
}

func parseInt(s string) (int64, error) {
	var n int64
	_, err := fmt.Sscanf(s, "%d", &n)
	if err != nil || fmt.Sprintf("%d", n) != strings.TrimSpace(s) {
		return 0, fmt.Errorf("keine Zahl: %q", s)
	}
	return n, nil
}

// resolveTaskRef resolves a task reference: numeric ID or "KEY-n".
func resolveTaskRef(ctx context.Context, tx db.TxIface, ref string) (*Task, error) {
	ref = strings.TrimSpace(ref)
	var row *sql.Row
	if n, err := parseInt(ref); err == nil {
		row = tx.QueryRowContext(ctx, taskSelectSQL+` WHERE t.id = ?`, n)
	} else {
		i := strings.LastIndex(ref, "-")
		if i <= 0 || i == len(ref)-1 {
			return nil, vErr("Task-Referenz %q ist weder eine ID noch KEY-n.", ref)
		}
		key, numStr := ref[:i], ref[i+1:]
		num, err := parseInt(numStr)
		if err != nil {
			return nil, vErr("Task-Referenz %q ist weder eine ID noch KEY-n.", ref)
		}
		row = tx.QueryRowContext(ctx, taskSelectSQL+` WHERE UPPER(p.key) = UPPER(?) AND t.number = ?`, key, num)
	}
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("Task %q: %w", ref, ErrNotFound)
	}
	return t, err
}

const taskSelectSQL = `SELECT t.id, t.project_id, t.number, t.lane_id, l.name, l.is_done, t.position,
	t.description, t.owner, t.label_id, COALESCE(lb.name,''), COALESCE(lb.color,''),
	t.module_id, COALESCE(m.name,''), t.priority_id, COALESCE(pr.name,''), COALESCE(pr.color,''),
	t.due_date, t.created_at, t.updated_at, (p.key || '-' || t.number) AS key, t.result
	FROM tasks t
	JOIN projects p ON p.id = t.project_id
	JOIN lanes l ON l.id = t.lane_id
	LEFT JOIN labels lb ON lb.id = t.label_id
	LEFT JOIN modules m ON m.id = t.module_id
	LEFT JOIN priorities pr ON pr.id = t.priority_id`

func scanTask(row dbQuery) (*Task, error) {
	var t Task
	var labelID, moduleID, priorityID sql.NullInt64
	var due, created, updated sql.NullString
	var isDone int
	err := row.Scan(&t.ID, &t.ProjectID, &t.Number, &t.LaneID, &t.LaneName, &isDone, &t.Position,
		&t.Description, &t.Owner, &labelID, &t.LabelName, &t.LabelColor,
		&moduleID, &t.ModuleName, &priorityID, &t.PriorityName, &t.PriorityColor,
		&due, &created, &updated, &t.Key, &t.Result)
	if err != nil {
		return nil, err
	}
	t.LaneIsDone = isDone != 0
	if labelID.Valid {
		t.LabelID = &labelID.Int64
	}
	if moduleID.Valid {
		t.ModuleID = &moduleID.Int64
	}
	if priorityID.Valid {
		t.PriorityID = &priorityID.Int64
	}
	if t.DueDate, err = nullableTime(due); err != nil {
		return nil, err
	}
	if t.CreatedAt, err = parseTime(created.String); err != nil {
		return nil, err
	}
	if t.UpdatedAt, err = parseTime(updated.String); err != nil {
		return nil, err
	}
	// Überfällig erst wenn das Datum vor heute liegt (heute fällig ist ok).
	t.Overdue = !t.LaneIsDone && t.DueDate != nil && FormatDue(*t.DueDate) < todayStr()
	return &t, nil
}

func mustID(res sql.Result) int64 {
	id, _ := res.LastInsertId()
	return id
}
