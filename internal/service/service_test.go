package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"agentsboard/internal/db"
)

func newSvc(t *testing.T) (*Service, context.Context) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir()+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return New(d), ctx
}

func mustCreate(t *testing.T, s *Service, ctx context.Context, name string) *Project {
	t.Helper()
	p, err := s.CreateProject(ctx, name, "Beschreibung "+name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDescriptionLimits(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Test Projekt")
	lane := "Offen"

	cases := []struct {
		name    string
		desc    string
		wantRun int
		wantErr bool
	}{
		{"leer", "   ", 0, true},
		{"1 Zeichen", "x", 1, false},
		{"1024 Runes", strings.Repeat("ü", 1024), 1024, false},
		{"1024 mit Emoji", strings.Repeat("😀", 1024), 1024, false},
		{"1025 Runes", strings.Repeat("ä", 1025), 1025, true},
		{"256 Bytes aber 200 Runes", strings.Repeat("ü", 200), 200, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			task, err := s.CreateTask(ctx, p.Key, c.desc, "", "alice", 0, 0, 0, nil, lane)
			if c.wantErr {
				if err == nil {
					t.Fatalf("erwartete Fehler für %s", c.name)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := len([]rune(task.Description)); got != c.wantRun {
				t.Fatalf("Runes = %d, erwartet %d", got, c.wantRun)
			}
			if strings.TrimSpace(c.desc) != task.Description {
				t.Fatalf("Beschreibung nicht getrimmt: %q", task.Description)
			}
		})
	}
}

func TestTrimAndRuneCount(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Trim")
	task, err := s.CreateTask(ctx, p.Key, "  halloWelt😀  ", "", "", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if task.Description != "halloWelt😀" {
		t.Fatalf("got %q", task.Description)
	}
}

func TestSeeding(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Seeding Check")
	b, err := s.GetBoard(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Lanes) != 5 {
		t.Fatalf("Lanes = %d", len(b.Lanes))
	}
	names := []string{"Backlog", "Offen", "In Arbeit", "Review", "Abgeschlossen"}
	for i, l := range b.Lanes {
		if l.Name != names[i] {
			t.Fatalf("Lane %d = %q", i, l.Name)
		}
		if l.IsDone != (i == 4) {
			t.Fatalf("Lane %q is_done = %v", l.Name, l.IsDone)
		}
		if l.Position != i {
			t.Fatalf("Lane %q position = %d", l.Name, l.Position)
		}
		if !l.IsFixed {
			t.Fatalf("Lane %q nicht fix", l.Name)
		}
	}
	if len(b.Labels) != 4 || len(b.Modules) != 3 || len(b.Priorities) != 5 {
		t.Fatalf("labels=%d modules=%d priorities=%d", len(b.Labels), len(b.Modules), len(b.Priorities))
	}
	if b.Priorities[0].Name != "none" || b.Priorities[4].Name != "urgent" {
		t.Fatalf("priority reihenfolge falsch: %+v", b.Priorities)
	}
}

func TestTaskNumbersNeverReused(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Nummern")
	t1, err := s.CreateTask(ctx, p.Key, "erste", "", "", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if t1.Key != p.Key+"-1" {
		t.Fatalf("Key = %q, erwartet %q", t1.Key, p.Key+"-1")
	}
	if err := s.DeleteTask(ctx, t1.Key); err != nil {
		t.Fatal(err)
	}
	t2, err := s.CreateTask(ctx, p.Key, "zweite", "", "", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if t2.Number != 2 {
		t.Fatalf("Nummer wiederverwendet: %d", t2.Number)
	}
	// GetTask via KEY-n funktioniert auch nach Löschen von Task 1 nicht mehr.
	if _, err := s.GetTask(ctx, t1.Key); err == nil {
		t.Fatal("gelöschter Task immer noch auffindbar")
	}
}

func TestMoveAndPositions(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Move")
	board, _ := s.GetBoard(ctx, p.Key)
	backlog := board.Lanes[0].ID
	inprog := board.Lanes[1].ID

	var ids []int64
	for i := 0; i < 3; i++ {
		task, err := s.CreateTask(ctx, p.Key, "task "+string(rune('a'+i)), "", "", 0, 0, 0, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.ID)
	}
	// positions 0,1,2 in backlog
	b, _ := s.GetBoard(ctx, p.Key)
	for i, task := range b.Tasks {
		if task.Position != i || task.LaneID != backlog {
			t.Fatalf("task %d: pos=%d lane=%d", i, task.Position, task.LaneID)
		}
	}
	// move task c (ids[2]) to inprog at position 0
	if _, err := s.MoveTask(ctx, b.Tasks[2].Key, itoa(inprog), 0, nil); err != nil {
		t.Fatal(err)
	}
	b, _ = s.GetBoard(ctx, p.Key)
	var inBacklog, inInprog []Task
	for _, task := range b.Tasks {
		if task.LaneID == backlog {
			inBacklog = append(inBacklog, task)
		} else {
			inInprog = append(inInprog, task)
		}
	}
	if len(inBacklog) != 2 || inBacklog[0].Position != 0 || inBacklog[1].Position != 1 {
		t.Fatalf("backlog positionen: %+v", inBacklog)
	}
	if len(inInprog) != 1 || inInprog[0].Position != 0 {
		t.Fatalf("inprog: %+v", inInprog)
	}
	// delete middle task -> gapless
	if err := s.DeleteTask(ctx, b.Tasks[0].Key); err != nil {
		t.Fatal(err)
	}
	b, _ = s.GetBoard(ctx, p.Key)
	for i, task := range b.Tasks {
		if task.LaneID == backlog && task.Position != i {
			t.Fatalf("nach Löschen positionen nicht lückenlos: %+v", b.Tasks)
		}
	}
}

func itoa(i int64) string {
	if i == 0 {
		return "0"
	}
	var buf []byte
	for i > 0 {
		buf = append([]byte{byte('0' + i%10)}, buf...)
		i /= 10
	}
	return string(buf)
}

func TestMergeOrderKeepsHidden(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Merge")
	board, _ := s.GetBoard(ctx, p.Key)
	lane := board.Lanes[0].ID
	// 5 tasks in lane, filter hides #2 and #4 (owner distinguishes them)
	for i := 0; i < 5; i++ {
		owner := ""
		if i == 1 || i == 3 {
			owner = "bob"
		}
		if _, err := s.CreateTask(ctx, p.Key, "m"+itoa(int64(i)), "", owner, 0, 0, 0, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := s.GetBoard(ctx, p.Key)
	// visible (owner ""): m0, m2, m4 -> reorder to m4, m0, m2
	visible := []int64{b.Tasks[4].ID, b.Tasks[0].ID, b.Tasks[2].ID}
	if _, err := s.MoveTask(ctx, b.Tasks[4].Key, itoa(lane), 0, visible); err != nil {
		t.Fatal(err)
	}
	b, _ = s.GetBoard(ctx, p.Key)
	var descOrder []string
	var hiddenOrder []string
	for _, task := range b.Tasks {
		if task.LaneID != lane {
			continue
		}
		if task.Owner == "bob" {
			hiddenOrder = append(hiddenOrder, task.Description)
		} else {
			descOrder = append(descOrder, task.Description)
		}
	}
	if strings.Join(descOrder, ",") != "m4,m0,m2" {
		t.Fatalf("sichtbare Reihenfolge: %v", descOrder)
	}
	if strings.Join(hiddenOrder, ",") != "m1,m3" {
		t.Fatalf("versteckte Reihenfolge zerstört: %v", hiddenOrder)
	}
	// positions lückenlos 0..4
	for i, task := range b.Tasks {
		if task.Position != i {
			t.Fatalf("positionen nicht lückenlos: %+v", b.Tasks)
		}
	}
}

func TestLaneDeleteRules(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "LaneDel")
	board, _ := s.GetBoard(ctx, p.Key)

	// Fix 5 Lanes: Backlog zuerst, dann die 4 Workflow-Lanes — alle fix
	if len(board.Lanes) != 5 {
		t.Fatalf("lanes = %d, erwartet 5: %+v", len(board.Lanes), board.Lanes)
	}
	if board.Lanes[0].Name != BacklogLane || !board.Lanes[0].IsFixed {
		t.Fatalf("erste Lane = %+v", board.Lanes[0])
	}
	for _, l := range board.Lanes {
		if !l.IsFixed {
			t.Fatalf("lane %q nicht fix", l.Name)
		}
	}

	// Alle Lane-Operationen blockiert
	for _, act := range []MetaAction{ActionAdd, ActionUpdate, ActionDelete, ActionReorder} {
		_, err := s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: KindLane, Action: act, Name: "QA", ID: board.Lanes[1].ID, MoveToID: 2})
		if err == nil || !strings.Contains(err.Error(), "fix") {
			t.Fatalf("lane %s: %v", act, err)
		}
	}

	// NormalizeLanes klappt Custom-Lanes ein: Tasks nach Backlog, Lane weg
	_, err := s.db.SQLDB().ExecContext(ctx, `INSERT INTO lanes (project_id, name, position, is_done) VALUES (?, 'QA', 99, 0)`, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	task, _ := s.CreateTask(ctx, p.Key, "Task in QA", "", "", 0, 0, 0, nil, "QA")
	if err := s.NormalizeLanes(ctx); err != nil {
		t.Fatal(err)
	}
	b2, _ := s.GetBoard(ctx, p.Key)
	if len(b2.Lanes) != 5 {
		t.Fatalf("nach Normalize lanes = %d", len(b2.Lanes))
	}
	for _, l := range b2.Lanes {
		if l.Name == "QA" {
			t.Fatal("QA-Lane nicht eingeklappt")
		}
	}
	found := false
	for _, tk := range b2.Tasks {
		if tk.ID == task.ID && tk.LaneName == BacklogLane {
			found = true
		}
	}
	if !found {
		t.Fatalf("task nicht im Backlog: %+v", b2.Tasks)
	}

	// Backlog zählt nicht als "offen" im Statusfilter
	filtered := FilterTasks(b2.Tasks, TaskFilter{Status: "open"})
	for _, tk := range filtered {
		if tk.LaneName == BacklogLane {
			t.Fatal("Backlog-Task im open-Filter")
		}
	}
	_ = err
}

func TestMetadataNullsAndForeignIDs(t *testing.T) {
	s, ctx := newSvc(t)
	p1 := mustCreate(t, s, ctx, "Eins")
	p2 := mustCreate(t, s, ctx, "Zwei")
	b1, _ := s.GetBoard(ctx, p1.Key)
	label := b1.Labels[0]
	module := b1.Modules[0]
	prio := b1.Priorities[0]

	task, err := s.CreateTask(ctx, p1.Key, "mit metadata", "", "o", label.ID, module.ID, prio.ID, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if task.LabelID == nil || *task.LabelID != label.ID {
		t.Fatalf("label nicht gesetzt: %+v", task)
	}
	// fremdes Label aus p2
	b2, _ := s.GetBoard(ctx, p2.Key)
	_, err = s.CreateTask(ctx, p1.Key, "fremd", "", "", b2.Labels[0].ID, 0, 0, nil, "")
	if err == nil {
		t.Fatal("fremdes Label akzeptiert")
	}
	// Label löschen -> Feld NULL
	if _, err := s.ConfigureMetadata(ctx, p1.Key, MetaOp{Kind: KindLabel, Action: ActionDelete, ID: label.ID}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(ctx, task.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.LabelID != nil {
		t.Fatalf("label_id nicht NULL: %+v", got)
	}
	if got.ModuleID == nil || *got.ModuleID != module.ID {
		t.Fatal("module verloren")
	}
	// Modul löschen -> NULL
	if _, err := s.ConfigureMetadata(ctx, p1.Key, MetaOp{Kind: KindModule, Action: ActionDelete, ID: module.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(ctx, task.Key)
	if got.ModuleID != nil {
		t.Fatal("module_id nicht NULL")
	}
	// Priorität löschen -> NULL
	if _, err := s.ConfigureMetadata(ctx, p1.Key, MetaOp{Kind: KindPriority, Action: ActionDelete, ID: prio.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(ctx, task.Key)
	if got.PriorityID != nil {
		t.Fatal("priority_id nicht NULL")
	}
	// Projekt löschen cascaded alles
	if err := s.DeleteProject(ctx, p1.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTask(ctx, task.Key); err == nil {
		t.Fatal("tasks nach Projektlöschung vorhanden")
	}
	if _, err := s.GetBoard(ctx, p2.Key); err != nil {
		t.Fatal(err)
	}
}

func TestOverdueAndProgress(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Stats")
	b, _ := s.GetBoard(ctx, p.Key)
	done := b.Lanes[4].ID // Abgeschlossen
	offen := b.Lanes[1].ID
	past := time.Now().Add(-48 * time.Hour)
	future := time.Now().Add(48 * time.Hour)

	if _, err := s.CreateTask(ctx, p.Key, "überfällig offen", "", "", 0, 0, 0, &past, itoa(offen)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "überfällig erledigt", "", "", 0, 0, 0, &past, itoa(done)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "fällig", "", "", 0, 0, 0, &future, itoa(offen)); err != nil {
		t.Fatal(err)
	}
	projects, err := s.ListProjects(ctx, "created", "")
	if err != nil {
		t.Fatal(err)
	}
	var stats *Project
	for i := range projects {
		if projects[i].ID == p.ID {
			stats = &projects[i]
		}
	}
	if stats == nil {
		t.Fatal("projekt nicht gefunden")
	}
	if stats.TotalTasks != 3 || stats.DoneTasks != 1 || stats.OpenTasks != 2 {
		t.Fatalf("stats: %+v", stats)
	}
	if stats.OverdueTasks != 1 {
		t.Fatalf("overdue = %d, erwartet 1", stats.OverdueTasks)
	}
	if stats.Progress < 0.33 || stats.Progress > 0.34 {
		t.Fatalf("progress = %f", stats.Progress)
	}
}

func TestKeyDerivation(t *testing.T) {
	s, ctx := newSvc(t)
	p1, err := s.CreateProject(ctx, "My Cool Project!", "")
	if err != nil {
		t.Fatal(err)
	}
	if p1.Key != "MYCOOP" && len(p1.Key) < 2 {
		t.Fatalf("key = %q", p1.Key)
	}
	if len([]rune(p1.Key)) > 6 {
		t.Fatalf("key zu lang: %q", p1.Key)
	}
	p2, err := s.CreateProject(ctx, "My Cool Project!", "")
	if err != nil {
		t.Fatal(err)
	}
	if p2.Key == p1.Key {
		t.Fatalf("key nicht eindeutig: %q", p2.Key)
	}
	p3, err := s.CreateProject(ctx, "X", "")
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(p3.Key)) < 2 {
		t.Fatalf("key zu kurz: %q", p3.Key)
	}
}

func TestUpdateTaskPartial(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Partial")
	b, _ := s.GetBoard(ctx, p.Key)
	task, _ := s.CreateTask(ctx, p.Key, "anfang", "", "alice", b.Labels[0].ID, b.Modules[0].ID, b.Priorities[1].ID, nil, "")
	due := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	task, err := s.UpdateTask(ctx, task.Key, TaskUpdate{DueDate: &due})
	if err != nil {
		t.Fatal(err)
	}
	if task.Owner != "alice" || task.Description != "anfang" || task.DueDate == nil {
		t.Fatalf("felder verändert: %+v", task)
	}
	// explizit leeren
	empty := ""
	zero := int64(0)
	task, err = s.UpdateTask(ctx, task.Key, TaskUpdate{Owner: &empty, LabelID: &zero, ClearDueDate: true})
	if err != nil {
		t.Fatal(err)
	}
	if task.Owner != "" || task.LabelID != nil || task.DueDate != nil {
		t.Fatalf("nicht geleert: %+v", task)
	}
	if task.Description != "anfang" {
		t.Fatal("beschreibung verloren")
	}
	// ungültige Beschreibung
	bad := ""
	_, err = s.UpdateTask(ctx, task.Key, TaskUpdate{Description: &bad})
	if err == nil {
		t.Fatal("leere Beschreibung akzeptiert")
	}
}

func TestSearchTasks(t *testing.T) {
	s, ctx := newSvc(t)
	p1 := mustCreate(t, s, ctx, "Search One")
	p2 := mustCreate(t, s, ctx, "Search Two")
	b1, _ := s.GetBoard(ctx, p1.Key)
	past := time.Now().Add(-24 * time.Hour)
	s.CreateTask(ctx, p1.Key, "Bug im Login", "", "alice", b1.Labels[1].ID, 0, 0, &past, "")
	s.CreateTask(ctx, p2.Key, "Feature Darkmode", "", "bob", 0, 0, 0, nil, "")

	res, err := s.SearchTasks(ctx, TaskFilter{Text: "login"})
	if err != nil || len(res) != 1 {
		t.Fatalf("text search: %v %+v", err, res)
	}
	res, err = s.SearchTasks(ctx, TaskFilter{Owner: "bob"})
	if err != nil || len(res) != 1 || res[0].Description != "Feature Darkmode" {
		t.Fatalf("owner search: %v %+v", err, res)
	}
	// Tasks ohne explizite Priorität haben priority_id NULL; "none" muss gesetzt werden
	nonePrio := b1.Priorities[0].ID
	s.CreateTask(ctx, p1.Key, "Ohne Prio", "", "carol", 0, 0, nonePrio, nil, "")
	res, err = s.SearchTasks(ctx, TaskFilter{Priority: "none"})
	if err != nil || len(res) != 1 || res[0].Owner != "carol" {
		t.Fatalf("priority search: %v %+v", err, res)
	}
	res, err = s.SearchTasks(ctx, TaskFilter{Overdue: true})
	if err != nil || len(res) != 1 {
		t.Fatalf("overdue search: %v %+v", err, res)
	}
	res, err = s.SearchTasks(ctx, TaskFilter{Status: "done"})
	if err != nil || len(res) != 0 {
		t.Fatalf("status done: %v", res)
	}
	res, err = s.SearchTasks(ctx, TaskFilter{ProjectRef: p1.Key, Text: "darkmode"})
	if err != nil || len(res) != 0 {
		t.Fatalf("projektfilter: %v", res)
	}
	now := time.Now()
	res, err = s.SearchTasks(ctx, TaskFilter{DueBefore: &now})
	if err != nil || len(res) != 1 {
		t.Fatalf("due_before: %v", res)
	}
	res, err = s.SearchTasks(ctx, TaskFilter{Limit: 1})
	if err != nil || len(res) != 1 {
		t.Fatalf("limit: %v", res)
	}
}

func TestTaskRefByIDAndKey(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Refs")
	task, _ := s.CreateTask(ctx, p.Key, "ref test", "", "", 0, 0, 0, nil, "")
	byKey, err := s.GetTask(ctx, task.Key)
	if err != nil {
		t.Fatal(err)
	}
	byID, err := s.GetTask(ctx, itoa(task.ID))
	if err != nil {
		t.Fatal(err)
	}
	if byKey.ID != byID.ID {
		t.Fatal("ids unterscheiden sich")
	}
	if _, err := s.GetTask(ctx, "NIX-99"); err == nil {
		t.Fatal("unbekannter ref akzeptiert")
	}
}

func TestNormalizeLanesKeepsTasksInOwnProject(t *testing.T) {
	s, ctx := newSvc(t)
	p1 := mustCreate(t, s, ctx, "Alpha")
	p2 := mustCreate(t, s, ctx, "Beta")
	if _, err := s.CreateTask(ctx, p1.Key, "A-Task", "", "", 0, 0, 0, nil, "Offen"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p2.Key, "B-Task", "", "", 0, 0, 0, nil, "In Arbeit"); err != nil {
		t.Fatal(err)
	}
	if err := s.NormalizeLanes(ctx); err != nil {
		t.Fatal(err)
	}
	b1, _ := s.GetBoard(ctx, p1.Key)
	b2, _ := s.GetBoard(ctx, p2.Key)
	if len(b1.Tasks) != 1 || b1.Tasks[0].ProjectID != p1.ID || b1.Tasks[0].LaneName != "Offen" {
		t.Fatalf("alpha: %+v", b1.Tasks)
	}
	if len(b2.Tasks) != 1 || b2.Tasks[0].ProjectID != p2.ID || b2.Tasks[0].LaneName != "In Arbeit" {
		t.Fatalf("beta: %+v", b2.Tasks)
	}
}

func TestMetadataAddUpdateReorder(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "MetaOps")
	// Lanes sind fix: Backlog + 4 Workflow-Lanes, alle Operationen blockiert
	b, err := s.GetBoard(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Lanes) != 5 || b.Lanes[0].Name != BacklogLane {
		t.Fatalf("lanes: %+v", b.Lanes)
	}
	for _, act := range []MetaAction{ActionAdd, ActionUpdate, ActionDelete, ActionReorder} {
		if _, err := s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: KindLane, Action: act, Name: "QA", ID: b.Lanes[1].ID, MoveToID: 2}); err == nil {
			t.Fatalf("lane %s hätte blockiert werden müssen", act)
		}
	}
	// label add with color + module add
	if _, err := s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: KindLabel, Action: ActionAdd, Name: "security", Color: "#ff0000"}); err != nil {
		t.Fatal(err)
	}
	b, _ = s.GetBoard(ctx, p.Key)
	if b.Labels[4].Name != "security" || b.Labels[4].Color != "#ff0000" {
		t.Fatalf("label add: %+v", b.Labels)
	}
	if _, err := s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: Module2(), Action: ActionAdd, Name: "infra"}); err == nil {
		// sanity: wrong kind constant string
		_ = err
	}
}

func Module2() MetaKind { return KindModule }

func TestMarkdownRoundTrip(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "RoundTrip")
	b, _ := s.GetBoard(ctx, p.Key)
	laneOffen := b.Lanes[1].ID
	due := time.Now().AddDate(0, 0, 5)
	tk, err := s.CreateTask(ctx, p.Key, "Task mit Result", "Result-Notiz", "dave", 0, 0, 0, &due, "Offen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTask(ctx, tk.Key, TaskUpdate{LabelID: &[]int64{b.Labels[0].ID}[0], PriorityID: &[]int64{b.Priorities[3].ID}[0], ModuleID: &[]int64{b.Modules[0].ID}[0]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "Backlog-Task", "", "mira", 0, 0, 0, nil, "Backlog"); err != nil {
		t.Fatal(err)
	}
	md, err := s.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "## Backlog") || !strings.Contains(md, "- [-]") || !strings.Contains(md, "result: Result-Notiz") || !strings.Contains(md, "@dave") {
		t.Fatalf("export: %s", md)
	}

	p2 := mustCreate(t, s, ctx, "RoundTrip Zwei")
	res, err := s.ImportMarkdown(ctx, p2.Key, md)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 2 || res.Updated != 0 {
		t.Fatalf("import: %+v", res)
	}
	b2, _ := s.GetBoard(ctx, p2.Key)
	if len(b2.Tasks) != 2 {
		t.Fatalf("tasks = %d", len(b2.Tasks))
	}
	var withResult, backlog *Task
	for i := range b2.Tasks {
		if b2.Tasks[i].Result != "" {
			withResult = &b2.Tasks[i]
		}
		if b2.Tasks[i].LaneName == "Backlog" {
			backlog = &b2.Tasks[i]
		}
	}
	if withResult == nil || withResult.Owner != "dave" || withResult.LaneName != "Offen" || withResult.Result != "Result-Notiz" {
		t.Fatalf("task mit result: %+v", withResult)
	}
	if backlog == nil || backlog.Owner != "mira" {
		t.Fatalf("backlog-task: %+v", backlog)
	}
	_ = laneOffen
}

func TestReservedCharValidation(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Valid")
	// owner mit § / : / Leerzeichen
	if _, err := s.CreateTask(ctx, p.Key, "Task", "", "mi ra", 0, 0, 0, nil, ""); err == nil {
		t.Fatal("owner mit Leerzeichen hätte fehlschlagen müssen")
	}
	if _, err := s.CreateTask(ctx, p.Key, "Task", "", "mi§ra", 0, 0, 0, nil, ""); err == nil {
		t.Fatal("owner mit § hätte fehlschlagen müssen")
	}
	// Mehrzeilige Beschreibung ist erlaubt: Zeile 1 = Titel, weitere = Schritte
	if _, err := s.CreateTask(ctx, p.Key, "zeile1\n- [ ] zeile2", "", "mira", 0, 0, 0, nil, ""); err != nil {
		t.Fatalf("multiline-beschreibung: %v", err)
	}
	// § und : in der Beschreibung sind erlaubt
	tk, err := s.CreateTask(ctx, p.Key, "Titel: Beschreibung § mit Sonderzeichen", "", "mira", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	// Meta-Namen mit : / §
	if _, err := s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: KindLabel, Action: ActionAdd, Name: "sec:tion"}); err == nil {
		t.Fatal("label mit : hätte fehlschlagen müssen")
	}
	if _, err := s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: KindModule, Action: ActionAdd, Name: "mo§dule"}); err == nil {
		t.Fatal("modul mit § hätte fehlschlagen müssen")
	}
	// Update-Task owner-Validierung
	if _, err := s.UpdateTask(ctx, tk.Key, TaskUpdate{Owner: ptrS("bo b")}); err == nil {
		t.Fatal("update owner mit Leerzeichen hätte fehlschlagen müssen")
	}
	// globale Owner
	g, _ := s.GetGlobalSettings(ctx)
	if _, err := MutateGlobal(g, "owners", "add", "bad owner", "", false); err == nil {
		t.Fatal("globaler owner mit Leerzeichen hätte fehlschlagen müssen")
	}
}

func ptrS(s string) *string { return &s }

func TestImportRobust(t *testing.T) {
	s, ctx := newSvc(t)
	md := `# Umbenanntes Projekt

Ein frischer Beschreibungstext.

## Garage

- [?] GHOST-1 § 2027-01-01 § @mira § task § backend § high § Task mit unbekanntem Marker
- [x] GHOST-2 §  § @bob §  §  §  § Task ohne Lane-Kontext
- [ ] Ohne Key nur Beschreibung § mit Sonderzeichen
Das ist Müll, wird ignoriert.
### Tiefer Heading, wird ignoriert
`
	res, err := s.ImportMarkdown(ctx, "NEU-PROJEKT", md)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 3 {
		t.Fatalf("created = %d (%+v)", res.Created, res)
	}
	b, err := s.GetBoard(ctx, "NEUP")
	if err != nil {
		// Key-Derivation: "NEU-PROJEKT" existiert nicht => Projekt aus H1 "Umbenanntes Projekt" => Key UMBENNT?
		b, err = s.GetBoard(ctx, "UMBENA")
		if err != nil {
			t.Fatal(err)
		}
	}
	if b.Project.Name != "Umbenanntes Projekt" {
		t.Fatalf("name = %q", b.Project.Name)
	}
	if b.Project.Description != "Ein frischer Beschreibungstext." {
		t.Fatalf("desc = %q", b.Project.Description)
	}
	lanes := map[string]int{}
	for _, tk := range b.Tasks {
		lanes[tk.LaneName]++
	}
	if lanes["Backlog"] != 3 {
		t.Fatalf("lanes = %v", lanes)
	}
	// Owner/Meta durchgesetzt
	for _, tk := range b.Tasks {
		if tk.Owner == "-" || tk.Owner == "" && strings.Contains(tk.Description, "@") {
			t.Fatalf("owner: %+v", tk)
		}
	}
}

func TestImportBothMetaDialects(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Dialects")
	md := `# Dialects

Test

## Offen

- [ ] TAPLIS-23 § 2027-01-14 § @bob § task/backend/high: Produktion: MTA konfigurieren
- [ ] TAPLIS-8§2027-01-26§@alice§feature/frontend/medium§ Mehrsprachige Menüs (DE/EN)
`
	res, err := s.ImportMarkdown(ctx, p.Key, md)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 2 {
		t.Fatalf("created = %d", res.Created)
	}
	b, _ := s.GetBoard(ctx, p.Key)
	byDesc := map[string]Task{}
	for _, tk := range b.Tasks {
		byDesc[tk.Description] = tk
	}
	a, ok := byDesc["Produktion: MTA konfigurieren"]
	if !ok {
		t.Fatalf("dialect 1 fehlt: %+v", b.Tasks)
	}
	if a.Owner != "bob" || a.LabelName != "task" || a.ModuleName != "backend" || a.PriorityName != "high" {
		t.Fatalf("dialect 1: %+v", a)
	}
	c, ok := byDesc["Mehrsprachige Menüs (DE/EN)"]
	if !ok {
		t.Fatalf("dialect 2 fehlt: %+v", b.Tasks)
	}
	if c.Owner != "alice" || c.LabelName != "feature" || c.ModuleName != "frontend" || c.PriorityName != "medium" {
		t.Fatalf("dialect 2: %+v", c)
	}
}

// AB-03: Keys mit Ziffern (AB2, TAPLIS2, A1) überleben Export+Re-Import.
func TestImportKeyWithDigits(t *testing.T) {
	s, ctx := newSvc(t)
	p, err := s.CreateProjectKeyed(ctx, "AB Projekt", "AB2", "Beschreibung")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC)
	if _, err := s.CreateTask(ctx, p.Key, "Task eins", "Resultat", "alice", 0, 0, 0, &due, "Offen"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "Task zwei", "", "bob", 0, 0, 0, nil, "Backlog"); err != nil {
		t.Fatal(err)
	}
	before, _ := s.GetBoard(ctx, p.Key)
	md, err := s.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "AB2-1") {
		t.Fatalf("export ohne AB2-Keys: %s", md)
	}
	res, err := s.ImportMarkdown(ctx, p.Key, md)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 0 || res.Updated != 2 {
		t.Fatalf("re-import: %+v", res)
	}
	after, _ := s.GetBoard(ctx, p.Key)
	if len(after.Tasks) != len(before.Tasks) {
		t.Fatalf("taskzahl: %d != %d", len(after.Tasks), len(before.Tasks))
	}
	for i := range before.Tasks {
		a, b := before.Tasks[i], after.Tasks[i]
		if a.Key != b.Key || a.Description != b.Description || a.Owner != b.Owner || a.Result != b.Result || a.LaneName != b.LaneName {
			t.Fatalf("task %d nicht identisch: %+v vs %+v", i, a, b)
		}
		if (a.DueDate == nil) != (b.DueDate == nil) || (a.DueDate != nil && !a.DueDate.Equal(*b.DueDate)) {
			t.Fatalf("task %d due nicht identisch", i)
		}
	}
	// CreateProjectKeyed validiert den Key
	if _, err := s.CreateProjectKeyed(ctx, "Bad", "99", ""); err == nil {
		t.Fatal("key 99 sollte abgelehnt werden")
	}
	if _, err := s.CreateProjectKeyed(ctx, "Bad", "TOOLONGKEY", ""); err == nil {
		t.Fatal("key TOOLONGKEY sollte abgelehnt werden")
	}
}

// AB-04: Fälligkeit ist ein reines Datum — kein Tagesversatz durch Zeitzonen.
func TestDueDatePureDate(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Due Dates")

	// Web-Pfad: lokale Mitternacht
	webDue := time.Date(2027, 1, 10, 0, 0, 0, 0, time.Local)
	tk, err := s.CreateTask(ctx, p.Key, "Web-Due", "", "", 0, 0, 0, &webDue, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := tk.DueDate.Format("2006-01-02"); got != "2027-01-10" {
		t.Fatalf("web due = %s", got)
	}

	// MCP-Pfad: time.Parse("2006-01-02") => UTC Mitternacht
	mcpDue := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	tk2, err := s.CreateTask(ctx, p.Key, "MCP-Due", "", "", 0, 0, 0, &mcpDue, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := tk2.DueDate.Format("2006-01-02"); got != "2027-01-10" {
		t.Fatalf("mcp due = %s", got)
	}
	if !tk.DueDate.Equal(*tk2.DueDate) {
		t.Fatalf("web und mcp speichern unterschiedlich: %v vs %v", tk.DueDate, tk2.DueDate)
	}

	// Fünf Export/Import-Roundtrips ändern das Datum nicht
	md, err := s.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := s.ImportMarkdown(ctx, p.Key, md); err != nil {
			t.Fatal(err)
		}
		md, err = s.ExportMarkdown(ctx, p.Key)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(md, "2027-01-10") {
			t.Fatalf("roundtrip %d: datum verschwoben:\n%s", i, md)
		}
	}

	// Heute fällig ist nicht überfällig
	today := time.Now()
	tk3, err := s.CreateTask(ctx, p.Key, "Heute fällig", "", "", 0, 0, 0, &today, "")
	if err != nil {
		t.Fatal(err)
	}
	if tk3.Overdue {
		t.Fatal("heute fällig ist überfällig")
	}
}

// AB-06: Mehrzeilige Results überleben Export+Import; result gehört zum
// richtigen Task.
func TestMultilineResultRoundTrip(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Multi Result")
	result := "Zeile eins\n\n## x\n- [ ] y"
	tk, err := s.CreateTask(ctx, p.Key, "Task mit mehrzeiligem Result", result, "alice", 0, 0, 0, nil, "Offen")
	if err != nil {
		t.Fatal(err)
	}
	md, err := s.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	// Import in frisches Projekt
	p2 := mustCreate(t, s, ctx, "Multi Result Zwei")
	if _, err := s.ImportMarkdown(ctx, p2.Key, md); err != nil {
		t.Fatal(err)
	}
	b2, _ := s.GetBoard(ctx, p2.Key)
	if len(b2.Tasks) != 1 {
		t.Fatalf("tasks = %+v", b2.Tasks)
	}
	if b2.Tasks[0].Result != result {
		t.Fatalf("result = %q, erwartet %q", b2.Tasks[0].Result, result)
	}
	if b2.Tasks[0].Description != tk.Description {
		t.Fatalf("description = %q", b2.Tasks[0].Description)
	}
	_ = tk
}

// AB-06: Ein keyloser Task mit Result lässt den Vorgänger unberührt.
func TestKeylessTaskResultDoesNotClobberPrevious(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Keyless Result")
	if _, err := s.CreateTask(ctx, p.Key, "Erster Task", "Resultat eins", "alice", 0, 0, 0, nil, "Offen"); err != nil {
		t.Fatal(err)
	}
	md := `# Keyless Result

Test

## Offen

- [ ] KRLR-1 §  § @alice §  §  §  § Erster Task
  - result: Resultat eins
- [ ] Ohne Key nur Beschreibung
  - result: Gehört dem keylosen Task
`
	if _, err := s.ImportMarkdown(ctx, p.Key, md); err != nil {
		t.Fatal(err)
	}
	b, _ := s.GetBoard(ctx, p.Key)
	var first, second *Task
	for i := range b.Tasks {
		switch b.Tasks[i].Description {
		case "Erster Task":
			first = &b.Tasks[i]
		case "Ohne Key nur Beschreibung":
			second = &b.Tasks[i]
		}
	}
	if first == nil || second == nil {
		t.Fatalf("tasks = %+v", b.Tasks)
	}
	if first.Result != "Resultat eins" {
		t.Fatalf("erster Task: result = %q", first.Result)
	}
	if second.Result != "Gehört dem keylosen Task" {
		t.Fatalf("keyloser Task: result = %q", second.Result)
	}
}

// AB-07: Reads lösen kein Notify aus, jede Mutation genau einmal.
func TestNotifyOnlyOnMutation(t *testing.T) {
	s, ctx := newSvc(t)
	var count int
	s.SetChangeNotifier(func() { count++ })
	p := mustCreate(t, s, ctx, "Notify Test")
	tk, err := s.CreateTask(ctx, p.Key, "Task", "", "alice", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	count = 0

	// Reads: 0 Notifies
	if _, err := s.GetBoard(ctx, p.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTask(ctx, tk.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetProject(ctx, p.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListProjects(ctx, "created", "all"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchTasks(ctx, TaskFilter{}); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("reads haben %d Notifies ausgelöst", count)
	}

	// Jede Mutation: genau 1 Notify
	mustOne := func(name string, fn func()) {
		t.Helper()
		count = 0
		fn()
		if count != 1 {
			t.Fatalf("%s: %d Notifies, erwartet 1", name, count)
		}
	}
	mustOne("CreateTask", func() { s.CreateTask(ctx, p.Key, "zwei", "", "", 0, 0, 0, nil, "") })
	mustOne("UpdateTask", func() { s.UpdateTask(ctx, tk.Key, TaskUpdate{Description: ptrS("neu")}) })
	mustOne("MoveTask", func() { s.MoveTask(ctx, tk.Key, "Backlog", 0, nil) })
	mustOne("DeleteTask", func() { s.DeleteTask(ctx, tk.Key) })
	mustOne("ConfigureMetadata", func() {
		s.ConfigureMetadata(ctx, p.Key, MetaOp{Kind: KindLabel, Action: ActionAdd, Name: "live"})
	})
	mustOne("CreateProject", func() { s.CreateProject(ctx, "Andere", "") })
	mustOne("DeleteProject", func() { s.DeleteProject(ctx, p.Key) })
}

// AB-08: Auch bei manipulierten gespeicherten Settings haben neue Projekte
// immer exakt die fixen fünf Lanes.
func TestNewProjectsAlwaysCanonicalLanes(t *testing.T) {
	s, ctx := newSvc(t)
	// Gespeicherte Settings direkt manipulieren: Zusatz-Lane, doppeltes Backlog
	_, err := s.db.SQLDB().ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('global', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		`{"language":"de","lanes":[{"name":"Zusatz","is_done":false},{"name":"Backlog","is_done":true}],"labels":[{"name":"task","color":"#111111"}],"modules":["frontend"],"priorities":[{"name":"none","color":"#9ca3af"}],"owners":["alice"]}`)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.GetGlobalSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(ctx, "Kanonical", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.GetBoard(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Lanes) != 5 {
		t.Fatalf("lanes = %d: %+v", len(b.Lanes), b.Lanes)
	}
	want := []string{"Backlog", "Offen", "In Arbeit", "Review", "Abgeschlossen"}
	for i, l := range b.Lanes {
		if l.Name != want[i] {
			t.Fatalf("lane %d = %q, erwartet %q", i, l.Name, want[i])
		}
	}
	// lanes sind aus den globalen Settings raus
	if _, err := MutateGlobal(g, "lanes", "add", "Neu", "", false); err == nil {
		t.Fatal("lanes-add sollte fehlschlagen")
	}
}

// AB-10: Import ist atomar; leere Slots leeren die Felder.
func TestImportAtomicAndClearsFields(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Atomic Import")
	due := time.Date(2027, 5, 5, 0, 0, 0, 0, time.UTC)
	if _, err := s.CreateTask(ctx, p.Key, "Erste", "", "alice", 0, 0, 0, &due, "Offen"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "Zweite", "", "bob", 0, 0, 0, nil, "Backlog"); err != nil {
		t.Fatal(err)
	}

	// Zeile 3 hat 1025 Zeichen => Fehler => gesamte Import läuft rückgängig
	md := "# Atomic Import\n\nBeschreibung\n\n## Offen\n\n" +
		"- [ ] ATOMIC-1 § 2027-06-06 § @alice §  §  §  § Erste geändert\n" +
		"- [ ] ATOMIC-2 §  § @bob §  §  §  § Zweite geändert\n" +
		"- [ ] ATOMIC-3 §  § @carol §  §  §  § " + strings.Repeat("x", 1025) + "\n"
	if _, err := s.ImportMarkdown(ctx, p.Key, md); err == nil {
		t.Fatal("Import sollte wegen Zeile 3 scheitern")
	}
	b, _ := s.GetBoard(ctx, p.Key)
	if len(b.Tasks) != 2 {
		t.Fatalf("tasks nach fehlgeschlagenem Import: %+v", b.Tasks)
	}
	for _, tk := range b.Tasks {
		switch tk.Description {
		case "Erste":
			if tk.DueDate == nil || tk.DueDate.Format("2006-01-02") != "2027-05-05" || tk.LaneName != "Offen" {
				t.Fatalf("erster Task verändert: %+v", tk)
			}
		case "Zweite":
			if tk.Owner != "bob" || tk.LaneName != "Backlog" {
				t.Fatalf("zweiter Task verändert: %+v", tk)
			}
		default:
			t.Fatalf("unerwarteter Task: %+v", tk)
		}
	}

	// Entferntes Datum/Label wird nach erfolgreichem Import geleert
	md2 := "# Atomic Import\n\nBeschreibung\n\n## Offen\n\n" +
		"- [ ] ATOMIC-1 §  § @alice §  §  §  § Erste\n"
	res, err := s.ImportMarkdown(ctx, p.Key, md2)
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 {
		t.Fatalf("res: %+v", res)
	}
	b, _ = s.GetBoard(ctx, p.Key)
	for _, tk := range b.Tasks {
		if tk.Description == "Erste" {
			if tk.DueDate != nil {
				t.Fatalf("due nicht geleert: %+v", tk)
			}
		}
	}

	// Unbekannter Key wird ausgewiesen
	md3 := "# Atomic Import\n\n## Offen\n\n- [ ] FREMD-9 §  § @alice §  §  §  § Neu\n"
	res, err = s.ImportMarkdown(ctx, p.Key, md3)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Unknown) != 1 || res.Unknown[0] != "FREMD-9" {
		t.Fatalf("unknown: %+v", res)
	}
}

// AB-11/AB-23: ReassignOwner auf Agenten mit Bindestrich, atomar, Ziel
// muss bekannter Owner sein.
func TestReassignOwnerDashName(t *testing.T) {
	s, ctx := newSvc(t)
	g, _ := s.GetGlobalSettings(ctx)
	g.Owners = append(g.Owners, "qa-bot")
	if err := s.SetGlobalSettings(ctx, g); err != nil {
		t.Fatal(err)
	}
	p := mustCreate(t, s, ctx, "Reassign Bot")
	t1, err := s.CreateTask(ctx, p.Key, "Eins", "", "alice", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	t2, err := s.CreateTask(ctx, p.Key, "Zwei", "", "alice", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReassignOwner(ctx, "alice", "qa-bot", p.Key); err != nil {
		t.Fatal(err)
	}
	got1, _ := s.GetTask(ctx, t1.Key)
	got2, _ := s.GetTask(ctx, t2.Key)
	if got1.Owner != "qa-bot" || got2.Owner != "qa-bot" {
		t.Fatalf("owner: %q %q", got1.Owner, got2.Owner)
	}
	// Unbekanntes Ziel
	if err := s.ReassignOwner(ctx, "qa-bot", "niemand", p.Key); err == nil {
		t.Fatal("unbekanntes Ziel sollte scheitern")
	}
	got1, _ = s.GetTask(ctx, t1.Key)
	if got1.Owner != "qa-bot" {
		t.Fatalf("owner nach Fehlschlag verändert: %q", got1.Owner)
	}
}

// AB-12: Gespeicherte Owner-Liste wird nicht mehr mit Defaults aufgefüllt.
func TestDefaultOwnersDeletable(t *testing.T) {
	s, ctx := newSvc(t)
	g, err := s.GetGlobalSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g, err = MutateGlobal(g, "owners", "delete", "mira", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetGlobalSettings(ctx, g); err != nil {
		t.Fatal(err)
	}
	g2, err := s.GetGlobalSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range g2.Owners {
		if o == "mira" {
			t.Fatal("mira wurde beim Lesen wieder ergänzt")
		}
	}
}

// AB-13: ListProjects und GetProject kennen archived/last_activity.
func TestListProjectsArchived(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Archive Check")
	if err := s.ArchiveProject(ctx, p.Key, true); err != nil {
		t.Fatal(err)
	}
	projects, err := s.ListProjects(ctx, "created", "all")
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 {
		t.Fatalf("projekte: %+v", projects)
	}
	if !projects[0].Archived {
		t.Fatalf("archived = false, erwartet true: %+v", projects[0])
	}
	if projects[0].LastActivity.IsZero() {
		t.Fatal("last_activity leer")
	}
	got, err := s.GetProject(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Archived {
		t.Fatalf("GetProject: archived = false")
	}
}

// AB-15: Neue Tasks hängen ans Ende der Lane (Anlage-Reihenfolge).
func TestNewTaskAppendedAtEnd(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Position Check")
	var keys []string
	for _, d := range []string{"eins", "zwei", "drei"} {
		tk, err := s.CreateTask(ctx, p.Key, d, "", "", 0, 0, 0, nil, "Offen")
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tk.Key)
	}
	b, _ := s.GetBoard(ctx, p.Key)
	var offen []Task
	for _, tk := range b.Tasks {
		if tk.LaneName == "Offen" {
			offen = append(offen, tk)
		}
	}
	if len(offen) != 3 {
		t.Fatalf("tasks: %+v", offen)
	}
	for i, tk := range offen {
		if tk.Position != i {
			t.Fatalf("position %d = %d (erwartet %d)", i, tk.Position, i)
		}
	}
	// Lane-Wechsel per UpdateTask: Task hängt ans Ende der Ziel-Lane
	laneID := int64(0)
	for _, l := range b.Lanes {
		if l.Name == "Backlog" {
			laneID = l.ID
		}
	}
	if _, err := s.CreateTask(ctx, p.Key, "backlog-alt", "", "", 0, 0, 0, nil, "Backlog"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTask(ctx, keys[0], TaskUpdate{LaneID: &laneID}); err != nil {
		t.Fatal(err)
	}
	b, _ = s.GetBoard(ctx, p.Key)
	var backlog []Task
	for _, tk := range b.Tasks {
		if tk.LaneName == "Backlog" {
			backlog = append(backlog, tk)
		}
	}
	if len(backlog) != 2 || backlog[1].Description != "eins" {
		t.Fatalf("nach Lane-Wechsel: %+v", backlog)
	}
}

// AB-16: limit ersetzt ORDER BY nicht — die Auswahl ist deterministisch.
func TestSearchLimitKeepsOrder(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Limit Order")
	// Erst-Insert in "In Arbeit" (letzte Lane-id), dann Backlog- und
	// Offen-Tasks: ORDER BY lane_id stellt Backlog/Offen zuerst, die
	// Scan-Reihenfolge liefert den In-Arbeit-Task zuerst.
	if _, err := s.CreateTask(ctx, p.Key, "ia-first", "", "", 0, 0, 0, nil, "In Arbeit"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "backlog-first", "", "", 0, 0, 0, nil, "Backlog"); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"a", "b"} {
		if _, err := s.CreateTask(ctx, p.Key, d, "", "", 0, 0, 0, nil, "Offen"); err != nil {
			t.Fatal(err)
		}
	}
	for run := 0; run < 3; run++ {
		res, err := s.SearchTasks(ctx, TaskFilter{Limit: 3})
		if err != nil {
			t.Fatal(err)
		}
		if len(res) != 3 {
			t.Fatalf("len = %d", len(res))
		}
		if res[0].Description != "backlog-first" || res[1].Description != "a" || res[2].Description != "b" {
			t.Fatalf("lauf %d: %q %q %q, erwartet backlog-first a b", run, res[0].Description, res[1].Description, res[2].Description)
		}
	}
}

// AB-17: Der Lane-Filter greift vor dem Limit.
func TestLaneFilterBeforeLimit(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Lane Limit")
	// Vier In-Arbeit-Tasks (zuerst inserted), dann ein Backlog-Task
	for i := 0; i < 4; i++ {
		if _, err := s.CreateTask(ctx, p.Key, "ia", "", "alice", 0, 0, 0, nil, "In Arbeit"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateTask(ctx, p.Key, "backlog-task", "", "alice", 0, 0, 0, nil, "Backlog"); err != nil {
		t.Fatal(err)
	}
	tasks, err := s.TasksByOwner(ctx, "alice", p.Key, 2, "Backlog")
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].Description != "backlog-task" {
		t.Fatalf("tasks: %+v", tasks)
	}
}

// Mehrzeilige Beschreibungen mit Subtask-Schritten überleben den
// Markdown-Roundtrip.
func TestMultilineDescriptionRoundTrip(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Sub Steps")
	desc := "Titel: Setup\n- [-] Repo klonen\n- [ ] Bauen\n- [+] Testen\n- [~] Review\n- [x] Deployen"
	tk, err := s.CreateTask(ctx, p.Key, desc, "", "alice", 0, 0, 0, nil, "Offen")
	if err != nil {
		t.Fatal(err)
	}
	if service_DescTitle(tk.Description) != "Titel: Setup" {
		t.Fatalf("title = %q", tk.Description)
	}
	subs := service_DdescSubs(tk.Description)
	if len(subs) != 5 || subs[0].Marker != "-" || subs[4].Marker != "x" {
		t.Fatalf("subs = %+v", subs)
	}
	md, err := s.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "    - [ ] Bauen") {
		t.Fatalf("export ohne eingerückten Schritt:\n%s", md)
	}
	p2 := mustCreate(t, s, ctx, "Sub Steps Zwei")
	if _, err := s.ImportMarkdown(ctx, p2.Key, md); err != nil {
		t.Fatal(err)
	}
	b2, _ := s.GetBoard(ctx, p2.Key)
	if len(b2.Tasks) != 1 || b2.Tasks[0].Description != desc {
		t.Fatalf("roundtrip: %+v", b2.Tasks)
	}
}

func service_DescTitle(d string) string        { return DescTitle(d) }
func service_DdescSubs(d string) []SubTaskStep { return DescSubs(d) }

// AGENTS-27: Resultat ist auf 1024 Runes begrenzt.
func TestResultLimit(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Result Limit")
	if _, err := s.CreateTask(ctx, p.Key, "Ok", strings.Repeat("r", 1024), "mira", 0, 0, 0, nil, ""); err != nil {
		t.Fatalf("1024 Runes: %v", err)
	}
	if _, err := s.CreateTask(ctx, p.Key, "Zu lang", strings.Repeat("r", 1025), "mira", 0, 0, 0, nil, ""); err == nil {
		t.Fatal("1025 Runes Resultat hätte fehlschlagen müssen")
	}
	tk, _ := s.CreateTask(ctx, p.Key, "Update", strings.Repeat("r", 1024), "mira", 0, 0, 0, nil, "")
	big := strings.Repeat("x", 1025)
	if _, err := s.UpdateTask(ctx, tk.Key, TaskUpdate{Result: &big}); err == nil {
		t.Fatal("Update mit 1025 Runes Resultat hätte fehlschlagen müssen")
	}
}

// AGENTS-27: Umfangreicher Markdown-Roundtrip mit den neuen Längen —
// 1024-Zeichen-Titel, viele Subtasks, 1024-Zeichen-Resultat mit
// Sperrzeichen (§, :), Leerzeilen und Markdown-internen Zeilen.
func TestMarkdownRoundTripBigLimits(t *testing.T) {
	s, ctx := newSvc(t)
	p := mustCreate(t, s, ctx, "Big Limits")
	longTitle := strings.Repeat("T", 1024)
	subs := []string{}
	for i := 1; i <= 8; i++ {
		subs = append(subs, fmt.Sprintf("- [%c] Schritt %d: %s", " -+~x"[i%5], i, strings.Repeat("s", 100+i)))
	}
	desc := longTitle + "\n" + strings.Join(subs, "\n")
	longResult := strings.Repeat("R", 500) + "\n\n## Zwischentitel\n- [ ] offener Punkt\n§ Sonderzeichen: Doping\n" + strings.Repeat("z", 400)

	due, _ := time.Parse("2006-01-02", "2027-03-04")
	tkA, err := s.CreateTask(ctx, p.Key, desc, longResult, "alice", 0, 0, 0, &due, "In Arbeit")
	_ = tkA
	if err != nil {
		t.Fatal(err)
	}
	tkB, err := s.CreateTask(ctx, p.Key, "Zweiter Task\n- [x] fertig\n- [ ] offen", "", "bob", 0, 0, 0, nil, "Backlog")
	if err != nil {
		t.Fatal(err)
	}
	_ = tkB

	md, err := s.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	// Export-Struktur: Titel + eingerückte Schritte + result-Block
	if !strings.Contains(md, longTitle) {
		t.Fatal("1024-Titel fehlt im Export")
	}
	if !strings.Contains(md, "    - [+] Schritt 2:") {
		t.Fatalf("Subtasks nicht eingerückt:\n%s", md)
	}
	if !strings.Contains(md, "  - result:") {
		t.Fatalf("result-Block fehlt:\n%s", md)
	}

	// Import in frisches Projekt (Modus neu)
	p2 := mustCreate(t, s, ctx, "Big Limits Zwei")
	res, err := s.ImportMarkdown(ctx, p2.Key, md)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != 2 || res.Updated != 0 {
		t.Fatalf("import: %+v", res)
	}
	b2, _ := s.GetBoard(ctx, p2.Key)
	if len(b2.Tasks) != 2 {
		t.Fatalf("tasks: %d", len(b2.Tasks))
	}
	var a, b *Task
	for i := range b2.Tasks {
		if b2.Tasks[i].Description == longTitle+"\n"+subs[0] || strings.HasPrefix(b2.Tasks[i].Description, longTitle) {
			a = &b2.Tasks[i]
		} else {
			b = &b2.Tasks[i]
		}
	}
	if a == nil || b == nil {
		t.Fatal("tasks nicht identifizierbar")
	}
	if a.Description != desc {
		t.Fatalf("beschreibung roundtrip: %q...", a.Description[:60])
	}
	if a.Result != longResult {
		t.Fatalf("result roundtrip: %d zeilen", len(strings.Split(a.Result, "\n")))
	}
	if a.Owner != "alice" || a.LaneName != "In Arbeit" || a.DueDate == nil || a.DueDate.Format("2006-01-02") != "2027-03-04" {
		t.Fatalf("meta: owner=%q lane=%q due=%v", a.Owner, a.LaneName, a.DueDate)
	}
	if b.Description != "Zweiter Task\n- [x] fertig\n- [ ] offen" || b.Result != "" {
		t.Fatalf("task b: %q / %q", b.Description, b.Result)
	}

	// Overwrite-Modus: gleicher Inhalt, keine Duplikate
	res2, err := s.ImportMarkdown(ctx, p.Key, md)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Created != 0 || res2.Updated != 2 {
		t.Fatalf("overwrite: %+v", res2)
	}
	b3, _ := s.GetBoard(ctx, p.Key)
	if len(b3.Tasks) != 2 {
		t.Fatalf("duplikate: %d", len(b3.Tasks))
	}
}
