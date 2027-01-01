package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"agentsboard/internal/db"
	appmcp "agentsboard/internal/mcp"
	"agentsboard/internal/service"
)

func newTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir()+"/web.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	svc := service.New(d)
	log := slog.New(slog.NewTextHandler(discard{}, nil))
	mcpH := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server {
		return appmcp.NewServer(svc, "")
	}, nil)
	wsrv := New(svc, log, mcpH)
	svc.SetChangeNotifier(wsrv.Notify)
	ts := httptest.NewServer(wsrv.Handler())
	t.Cleanup(ts.Close)
	return ts, svc
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func do(t *testing.T, ts *httptest.Server, method, path string, body url.Values, headers map[string]string) *http.Response {
	t.Helper()
	var req *http.Request
	if body != nil {
		req, _ = http.NewRequest(method, ts.URL+path, strings.NewReader(body.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req, _ = http.NewRequest(method, ts.URL+path, nil)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func createProject(t *testing.T, ts *httptest.Server, name string) int64 {
	t.Helper()
	res := do(t, ts, "POST", "/projects", url.Values{"name": {name}}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("create project: %d", res.StatusCode)
	}
	return lastProjectID(t, ts)
}

func lastProjectID(t *testing.T, ts *httptest.Server) int64 {
	t.Helper()
	res := do(t, ts, "GET", "/", nil, nil)
	defer res.Body.Close()
	return 0
}

func TestDashboardAndProjectFlow(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()

	res := do(t, ts, "GET", "/", nil, nil)
	body := mustBody(t, res)
	if res.StatusCode != 200 || !strings.Contains(body, "Projekte") || !strings.Contains(body, "no-projects") {
		t.Fatalf("dashboard: %d", res.StatusCode)
	}

	// Projekt anlegen
	res = do(t, ts, "POST", "/projects", url.Values{"name": {"Web Test"}, "description": {"desc"}}, nil)
	if res.StatusCode != 200 || res.Header.Get("Hx-Refresh") != "true" {
		t.Fatalf("create project: %d refresh=%q", res.StatusCode, res.Header.Get("Hx-Refresh"))
	}
	projects, _ := svc.ListProjects(ctx, "created", "")
	if len(projects) != 1 || projects[0].Key != "WEBTES" {
		t.Fatalf("projects: %+v", projects)
	}
	pid := projects[0].ID
	_ = pid

	// Dashboard zeigt Karte
	res = do(t, ts, "GET", "/", nil, nil)
	body = mustBody(t, res)
	if !strings.Contains(body, "Web Test") || !strings.Contains(body, "project-card") {
		t.Fatal("projekt nicht auf dashboard")
	}

	// Board
	res = do(t, ts, "GET", "/projects/1", nil, nil)
	body = mustBody(t, res)
	if res.StatusCode != 200 || !strings.Contains(body, "Offen") || !strings.Contains(body, "In Arbeit") || !strings.Contains(body, "Review") {
		t.Fatalf("board: %d", res.StatusCode)
	}

	// 404 für fremdes Projekt
	res = do(t, ts, "GET", "/projects/99", nil, nil)
	if res.StatusCode != 404 {
		t.Fatalf("fremdes projekt: %d", res.StatusCode)
	}

	// Task anlegen
	res = do(t, ts, "POST", "/projects/1/tasks", url.Values{
		"lane_id": {"1"}, "description": {"Erster Task"}, "owner": {"alice"},
	}, nil)
	if res.StatusCode != 200 || res.Header.Get("Hx-Refresh") != "true" {
		t.Fatalf("create task: %d", res.StatusCode)
	}
	res = do(t, ts, "GET", "/projects/1", nil, nil)
	if !strings.Contains(mustBody(t, res), "Erster Task") {
		t.Fatal("task nicht im board")
	}

	// Task mit 1025 Zeichen -> Fehler im Modal, Eingaben erhalten (Limit 1024)
	res = do(t, ts, "POST", "/projects/1/tasks", url.Values{
		"lane_id": {"1"}, "description": {strings.Repeat("x", 1025)},
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("1025 zeichen: %d", res.StatusCode)
	}
	body = mustBody(t, res)
	if !strings.Contains(body, "task-form-error") || !strings.Contains(body, strings.Repeat("x", 1025)) {
		t.Fatal("fehler nicht im modal / eingaben nicht erhalten")
	}

	// Task bearbeiten
	tasks, _ := svc.SearchTasks(ctx, service.TaskFilter{ProjectRef: "WEBTES"})
	tid := tasks[0].ID
	res = do(t, ts, "POST", "/projects/1/tasks/"+itoa(tid), url.Values{
		"lane_id": {"1"}, "description": {"Updater Task"}, "owner": {"bob"},
	}, nil)
	if res.StatusCode != 200 || res.Header.Get("Hx-Refresh") != "true" {
		t.Fatalf("update task: %d", res.StatusCode)
	}
	got, _ := svc.GetTask(ctx, itoa(tid))
	if got.Description != "Updater Task" || got.Owner != "bob" {
		t.Fatalf("task nicht aktualisiert: %+v", got)
	}

	// Task löschen
	res = do(t, ts, "POST", "/projects/1/tasks/"+itoa(tid)+"/delete", nil, nil)
	if res.StatusCode != 200 || res.Header.Get("Hx-Refresh") != "true" {
		t.Fatalf("delete task: %d", res.StatusCode)
	}
	if _, err := svc.GetTask(ctx, itoa(tid)); err == nil {
		t.Fatal("task immer noch da")
	}
}

func TestMoveEndpoint(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()
	p, _ := svc.CreateProject(ctx, "Move Web", "")
	board, _ := svc.GetBoard(ctx, p.Key)
	t1, _ := svc.CreateTask(ctx, p.Key, "eins", "", "", 0, 0, 0, nil, "")
	t2, _ := svc.CreateTask(ctx, p.Key, "zwei", "", "", 0, 0, 0, nil, "")

	body := `{"task_id":` + itoa(t2.ID) + `,"lane_id":` + itoa(board.Lanes[1].ID) + `,"ids":[` + itoa(t2.ID) + `]}`
	res := doJSON(t, ts, "POST", "/projects/1/tasks/"+itoa(t2.ID)+"/move", body)
	if res.StatusCode != 200 {
		t.Fatalf("move: %d %s", res.StatusCode, mustBody(t, res))
	}
	got, _ := svc.GetTask(ctx, t2.Key)
	if got.LaneID != board.Lanes[1].ID || got.Position != 0 {
		t.Fatalf("nicht verschoben: %+v", got)
	}
	_ = t1
}

func doJSON(t *testing.T, ts *httptest.Server, method, path, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSettings(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()
	svc.CreateProject(ctx, "Settings Web", "")

	res := do(t, ts, "GET", "/projects/1/settings", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(mustBody(t, res), "settings-project") {
		t.Fatalf("settings: %d", res.StatusCode)
	}
	// Fix 5 Lanes: Backlog zuerst, alle fix
	b, _ := svc.GetBoard(ctx, "SETTIN")
	if len(b.Lanes) != 5 || b.Lanes[0].Name != "Backlog" {
		t.Fatalf("lanes: %+v", b.Lanes)
	}
	for _, l := range b.Lanes {
		if !l.IsFixed {
			t.Fatalf("lane %q nicht fix", l.Name)
		}
	}
	// Lane-Operationen sind blockiert (422)
	res = do(t, ts, "POST", "/projects/1/settings", url.Values{
		"section": {"lane"}, "kind": {"lane"}, "action": {"add"}, "name": {"QA"},
	}, nil)
	if res.StatusCode != 422 {
		t.Fatalf("lane add sollte 422 sein: %d", res.StatusCode)
	}
	// Label umbenennen
	res = do(t, ts, "POST", "/projects/1/settings", url.Values{
		"section": {"label"}, "kind": {"label"}, "action": {"update"},
		"id": {itoa(b.Labels[0].ID)}, "name": {"task2"}, "color": {"#123456"},
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("label update: %d", res.StatusCode)
	}
	b, _ = svc.GetBoard(ctx, "SETTIN")
	if b.Labels[0].Name != "task2" || b.Labels[0].Color != "#123456" {
		t.Fatalf("label: %+v", b.Labels[0])
	}
	// Task im Backlog, Lane-Löschung blockiert
	task, _ := svc.CreateTask(ctx, "SETTIN", "Backlog-Task", "", "", 0, 0, 0, nil, "Backlog")
	_ = task
	res = do(t, ts, "POST", "/projects/1/settings", url.Values{
		"section": {"lane"}, "kind": {"lane"}, "action": {"delete"},
		"id": {itoa(b.Lanes[1].ID)}, "name": {b.Lanes[1].Name}, "position": {itoa(b.Lanes[0].ID)},
	}, nil)
	if res.StatusCode != 422 {
		t.Fatalf("lane delete sollte 422 sein: %d", res.StatusCode)
	}
	b, _ = svc.GetBoard(ctx, "SETTIN")
	if len(b.Lanes) != 5 || len(b.Tasks) != 1 || b.Tasks[0].LaneName != "Backlog" {
		t.Fatalf("nach lane delete: lanes=%d tasks=%+v", len(b.Lanes), b.Tasks)
	}
}

func TestCrossOriginRejected(t *testing.T) {
	ts, _ := newTestServer(t)
	// Browser-Cross-Origin: Sec-Fetch-Site cross-site
	res := do(t, ts, "POST", "/projects", url.Values{"name": {"Bösartig"}}, map[string]string{
		"Sec-Fetch-Site": "cross-site",
	})
	if res.StatusCode != 403 {
		t.Fatalf("cross-site POST: %d", res.StatusCode)
	}
	// Origin-Header Mismatch
	res = do(t, ts, "POST", "/projects", url.Values{"name": {"Bösartig2"}}, map[string]string{
		"Origin": "http://evil.example",
	})
	if res.StatusCode != 403 {
		t.Fatalf("evil origin POST: %d", res.StatusCode)
	}
	// Same-Origin durchgelassen
	res = do(t, ts, "POST", "/projects", url.Values{"name": {"Braver"}}, map[string]string{
		"Sec-Fetch-Site": "same-origin",
	})
	if res.StatusCode != 200 {
		t.Fatalf("same-origin POST: %d", res.StatusCode)
	}
	// GET immer erlaubt
	res = do(t, ts, "GET", "/", nil, map[string]string{"Sec-Fetch-Site": "cross-site"})
	if res.StatusCode != 200 {
		t.Fatalf("cross-site GET: %d", res.StatusCode)
	}
}

func TestMCPHTTP(t *testing.T) {
	ts, _ := newTestServer(t)
	client := sdk.NewClient(&sdk.Implementation{Name: "http-test"}, nil)
	cs, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint:             ts.URL + "/mcp",
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{
		Name:      "create_project",
		Arguments: map[string]any{"name": "HTTP MCP"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("create via http mcp: %+v", res)
	}
}

func TestStaticAndPanic(t *testing.T) {
	ts, _ := newTestServer(t)
	res := do(t, ts, "GET", "/static/style.css", nil, nil)
	if res.StatusCode != 200 || !strings.Contains(mustBody(t, res), "--bg") {
		t.Fatalf("static: %d", res.StatusCode)
	}
	res = do(t, ts, "GET", "/static/app.js", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("static js: %d", res.StatusCode)
	}
}

func mustBody(t *testing.T, res *http.Response) string {
	t.Helper()
	defer res.Body.Close()
	buf := new(strings.Builder)
	b := make([]byte, 4096)
	for {
		n, err := res.Body.Read(b)
		buf.Write(b[:n])
		if err != nil {
			break
		}
	}
	return buf.String()
}

func itoa(i int64) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var out []byte
	for i > 0 {
		out = append([]byte{byte('0' + i%10)}, out...)
		i /= 10
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func TestSSELiveUpdate(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()
	if _, err := svc.CreateProject(ctx, "SSE Test", ""); err != nil {
		t.Fatal(err)
	}

	res := do(t, ts, "GET", "/events", nil, nil)
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	br := bufio.NewReader(res.Body)
	if line, err := br.ReadString('\n'); err != nil || !strings.Contains(line, ": connected") {
		t.Fatalf("connect-Event: %q %v", line, err)
	}
	// Mutation (simuliert Agent via Service) → SSE-Event muss kommen
	if _, err := svc.CreateTask(ctx, "SSETES", "Live-Task", "", "", 0, 0, 0, nil, ""); err != nil {
		t.Fatal(err)
	}
	found := false
	for i := 0; i < 4; i++ {
		line, err := br.ReadString('\n')
		if err != nil {
			break
		}
		if strings.Contains(line, "data: refresh") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("kein refresh-Event nach Mutation erhalten")
	}
}

// AB-05: Task mit Owner ausserhalb der Projekt-Owner-Liste: Modal zeigt
// ihn, Speichern lässt ihn erhalten.
func TestTaskOwnerOutsideProjectOwnersSurvives(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()
	p, err := svc.CreateProject(ctx, "Owner Keep", "")
	if err != nil {
		t.Fatal(err)
	}
	tk, err := svc.CreateTask(ctx, p.Key, "Fremder Owner", "", "zed", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	owners, _ := svc.ProjectOwners(ctx, 1)
	for _, o := range owners {
		if o == "zed" {
			t.Fatal("zed ist kein Projekt-Owner, Test unhaltbar")
		}
	}
	// Modal öffnen: Owner muss als Option dabei sein und ausgewählt sein
	res := do(t, ts, "GET", "/projects/1/tasks/"+itoa(tk.ID)+"/edit", nil, nil)
	body := mustBody(t, res)
	if !strings.Contains(body, `<option value="zed" selected>zed</option>`) {
		t.Fatalf("zed nicht als selektierte Option im Modal: %s", body)
	}
	// Unverändert speichern
	res = do(t, ts, "POST", "/projects/1/tasks/"+itoa(tk.ID), url.Values{
		"description": {"Fremder Owner"}, "result": {""}, "owner": {"zed"},
		"label_id": {"0"}, "module_id": {"0"}, "priority_id": {"0"},
		"lane_id": {"1"},
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("update: %d", res.StatusCode)
	}
	got, _ := svc.GetTask(ctx, tk.Key)
	if got.Owner != "zed" {
		t.Fatalf("owner verloren: %+v", got)
	}
}

// AB-09: Import-Beschreibung: leer bleibt leer, mehrzeilig überlebt,
// in beiden Modi identisch.
func TestImportDescriptionRoundTrip(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()

	mdMulti := "# Import Desc\n\nZeile eins\nZeile zwei\n\n## Backlog\n\n- [-] IMPR-1 §  § @alice §  §  §  § Erster Task\n"
	mdEmpty := "# Leer Desc\n\n## Backlog\n\n- [-] LEERD-1 §  § @bob §  §  §  § Zweiter Task\n"

	importFile := func(fileContent, overwrite string) *http.Response {
		t.Helper()
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		fw, _ := w.CreateFormFile("markdown_file", "import.md")
		fw.Write([]byte(fileContent))
		w.WriteField("overwrite", overwrite)
		w.Close()
		req, _ := http.NewRequest("POST", ts.URL+"/projects", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// Modus "neu", mehrzeilig
	res := importFile(mdMulti, "0")
	if res.StatusCode != 200 && res.StatusCode != 303 {
		t.Fatalf("import neu: %d %s", res.StatusCode, mustBody(t, res))
	}
	res.Body.Close()
	projects, _ := svc.ListProjects(ctx, "created", "")
	if len(projects) != 1 {
		t.Fatalf("projekte: %+v", projects)
	}
	p := projects[0]
	if p.Name != "Import Desc" {
		t.Fatalf("name = %q", p.Name)
	}
	if p.Description != "Zeile eins\nZeile zwei" {
		t.Fatalf("beschreibung = %q", p.Description)
	}

	// Modus "überschreiben": Export zurück importieren => Beschreibung bleibt
	md, err := svc.ExportMarkdown(ctx, p.Key)
	if err != nil {
		t.Fatal(err)
	}
	res = importFile(md, "1")
	res.Body.Close()
	p2, _ := svc.GetProject(ctx, p.Key)
	if p2.Description != "Zeile eins\nZeile zwei" {
		t.Fatalf("beschreibung nach overwrite = %q", p2.Description)
	}

	// Leere Beschreibung: bleibt leer (nicht "(leer)")
	res = importFile(mdEmpty, "0")
	res.Body.Close()
	projects, _ = svc.ListProjects(ctx, "created", "")
	var leeres *service.Project
	for i := range projects {
		if projects[i].Name == "Leer Desc" {
			leeres = &projects[i]
		}
	}
	if leeres == nil {
		t.Fatalf("projekt fehlt: %+v", projects)
	}
	if leeres.Description != "" {
		t.Fatalf("beschreibung = %q, erwartet leer", leeres.Description)
	}
	// Roundtrip leer: Export enthält keine Beschreibung, Re-Import bleibt leer
	mdEmptyExport, _ := svc.ExportMarkdown(ctx, leeres.Key)
	res = importFile(mdEmptyExport, "1")
	res.Body.Close()
	p3, _ := svc.GetProject(ctx, leeres.Key)
	if p3.Description != "" {
		t.Fatalf("beschreibung nach overwrite = %q", p3.Description)
	}
}

// AB-22: Fremder Host-Header (DNS-Rebinding) => 403.
func TestHostHeaderAllowlist(t *testing.T) {
	ts, _ := newTestServer(t)
	getWithHost := func(host string) int {
		t.Helper()
		req, _ := http.NewRequest("GET", ts.URL+"/", nil)
		req.Host = host // der Transport bevorzugt req.Host vor dem Header
		res, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	if code := getWithHost("evil.example.com"); code != 403 {
		t.Fatalf("fremder Host: %d", code)
	}
	if code := getWithHost("localhost:8123"); code != 200 {
		t.Fatalf("localhost: %d", code)
	}
	if code := getWithHost("127.0.0.1:8123"); code != 200 {
		t.Fatalf("127.0.0.1: %d", code)
	}
	// MCP vom Container aus: host.docker.internal
	if code := getWithHost("host.docker.internal:8888"); code != 200 {
		t.Fatalf("host.docker.internal: %d", code)
	}
	// LAN-IP als Host-Header (Container hinter Port-Mapping)
	if code := getWithHost("192.168.178.50:8080"); code != 200 {
		t.Fatalf("LAN-IP: %d", code)
	}
	if code := getWithHost("[fe80::1]:8080"); code != 200 {
		t.Fatalf("IPv6-Literal: %d", code)
	}
}

// AGENTS-23: board-state liefert den Board-Stand als JSON für
// gezielte Karten-Updates und respektiert Filter.
func TestBoardStateEndpoint(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()
	p, _ := svc.CreateProject(ctx, "State Test", "")
	svc.CreateTask(ctx, p.Key, "Erste", "Resultat", "alice", 0, 0, 0, nil, "Offen")
	svc.CreateTask(ctx, p.Key, "Zweite", "", "bob", 0, 0, 0, nil, "Backlog")

	res := do(t, ts, "GET", "/projects/1/board-state", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("board-state: %d", res.StatusCode)
	}
	var payload struct {
		Project int64 `json:"project"`
		Tasks   []struct {
			Key     string `json:"key"`
			LaneID  int64  `json:"lane_id"`
			Owner   string `json:"owner"`
			Result  string `json:"result"`
			Overdue bool   `json:"overdue"`
		} `json:"tasks"`
		LaneCounts map[string]int `json:"lane_counts"`
	}
	if err := json.Unmarshal([]byte(mustBody(t, res)), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Project != 1 || len(payload.Tasks) != 2 {
		t.Fatalf("payload: %+v", payload)
	}
	if len(payload.LaneCounts) != 2 {
		t.Fatalf("lane_counts: %+v", payload.LaneCounts)
	}

	// Filter werden angewandt
	res = do(t, ts, "GET", "/projects/1/board-state?owner=alice", nil, nil)
	var filtered struct {
		Tasks []struct{ Owner string } `json:"tasks"`
	}
	json.Unmarshal([]byte(mustBody(t, res)), &filtered)
	if len(filtered.Tasks) != 1 || filtered.Tasks[0].Owner != "alice" {
		t.Fatalf("gefiltert: %+v", filtered.Tasks)
	}
}

// Mehrzeilige Beschreibung mit Subtask-Schritten: Board rendert die
// Checkbox-Zeilen, das Update erhält sie.
func TestSubtaskStepsRenderAndPersist(t *testing.T) {
	ts, svc := newTestServer(t)
	ctx := context.Background()
	p, _ := svc.CreateProject(ctx, "Sub Steps Web", "")
	desc := "Setup\n- [-] Repo klonen\n- [ ] Bauen\n- [x] Deployen"
	tk, err := svc.CreateTask(ctx, p.Key, desc, "", "alice", 0, 0, 0, nil, "Offen")
	if err != nil {
		t.Fatal(err)
	}
	res := do(t, ts, "GET", "/projects/1", nil, nil)
	body := mustBody(t, res)
	if !strings.Contains(body, "card-subs") || !strings.Contains(body, "Repo klonen") || !strings.Contains(body, "cycleSubtask(") {
		t.Fatalf("board rendert keine subtasks: %s", body)
	}
	// Update mit geänderter Beschreibung (Schritt-Status gewechselt)
	newDesc := "Setup\n- [ ] Repo klonen\n- [ ] Bauen\n- [x] Deployen"
	res = do(t, ts, "POST", "/projects/1/tasks/"+itoa(tk.ID), url.Values{
		"description": {newDesc}, "result": {""}, "owner": {"alice"},
		"label_id": {"0"}, "module_id": {"0"}, "priority_id": {"0"},
		"lane_id": {"2"},
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("update: %d %s", res.StatusCode, mustBody(t, res))
	}
	got, _ := svc.GetTask(ctx, tk.Key)
	if got.Description != newDesc {
		t.Fatalf("beschreibung: %q", got.Description)
	}
}
