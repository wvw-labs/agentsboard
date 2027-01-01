package mcp

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"agentsboard/internal/db"
	"agentsboard/internal/service"
)

func newTestServer(t *testing.T) (*sdk.Client, *service.Service) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir()+"/mcp.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	svc := service.New(d)
	server := NewServer(svc, "")
	client := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil)
	ct, st := sdk.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return client, svc
}

func call(t *testing.T, cs *sdk.ClientSession, tool string, args map[string]any) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res
}

func callOK(t *testing.T, cs *sdk.ClientSession, tool string, args map[string]any) map[string]any {
	t.Helper()
	res := call(t, cs, tool, args)
	if res.IsError {
		t.Fatalf("%s: tool error: %s", tool, textOf(res))
	}
	m, ok := res.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("%s: kein Objekt in StructuredContent: %#v", tool, res.StructuredContent)
	}
	return m
}

func textOf(res *sdk.CallToolResult) string {
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return -1
}

func TestToolsEndToEnd(t *testing.T) {
	client, _ := newTestServer(t)
	ctx := context.Background()
	ct, st := sdk.NewInMemoryTransports()
	srv := NewServer(mustSvc(t), "")
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}

	// list_projects (leer)
	res := call(t, cs, "list_projects", map[string]any{})
	if res.IsError {
		t.Fatalf("list_projects: %s", textOf(res))
	}

	// create_project
	p := callOK(t, cs, "create_project", map[string]any{"name": "MCP Board", "description": "via MCP"})
	if p["key"] != "MCPBOA" && num(p["id"]) == -1 {
		t.Fatalf("project: %+v", p)
	}
	_ = num(p["id"])
	key := p["key"].(string)

	// list_projects (1)
	res = call(t, cs, "list_projects", map[string]any{})
	list, ok := res.StructuredContent.([]any)
	if !ok || len(list) != 1 {
		t.Fatalf("list_projects: %+v", res.StructuredContent)
	}

	// update_project
	up := callOK(t, cs, "update_project", map[string]any{"project": key, "description": "neu"})
	if up["description"] != "neu" {
		t.Fatalf("update_project: %+v", up)
	}

	// get_project_board
	board := callOK(t, cs, "get_project_board", map[string]any{"project": key})
	lanes, _ := board["lanes"].([]any)
	if len(lanes) != 5 {
		t.Fatalf("board lanes: %d", len(lanes))
	}
	labels := board["labels"].([]any)
	_ = labels[0]
	prios := board["priorities"].([]any)
	_ = prios[4]

	// configure_project_metadata: Lanes sind fix — add ist blockiert
	bad := call(t, cs, "configure_project_metadata", map[string]any{"project": key, "kind": "lane", "action": "add", "name": "QA"})
	if !bad.IsError || !strings.Contains(textOf(bad), "fix") {
		t.Fatalf("lane add: %s", textOf(bad))
	}
	// label add
	callOK(t, cs, "configure_project_metadata", map[string]any{"project": key, "kind": "label", "action": "add", "name": "security", "color": "#ff0000"})
	// module update
	mods := board["modules"].([]any)
	callOK(t, cs, "configure_project_metadata", map[string]any{"project": key, "kind": "module", "action": "update", "id": num(mods[0].(map[string]any)["id"]), "name": "frontend2"})
	// priority reorder
	callOK(t, cs, "configure_project_metadata", map[string]any{"project": key, "kind": "priority", "action": "reorder", "id": num(prios[4].(map[string]any)["id"]), "position": 0})

	// create_task
	task := callOK(t, cs, "create_task", map[string]any{
		"project": key, "description": "Login reparieren", "label": "bug", "priority": "urgent", "due_date": "2030-01-15",
	})
	if !strings.HasPrefix(task["key"].(string), key+"-") {
		t.Fatalf("task key: %v", task["key"])
	}
	taskKey := task["key"].(string)
	taskID := int64(num(task["id"]))

	// get_task per KEY und ID
	got := callOK(t, cs, "get_task", map[string]any{"task": taskKey})
	if num(got["id"]) != float64(taskID) {
		t.Fatalf("get_task: %+v", got)
	}
	got = callOK(t, cs, "get_task", map[string]any{"task": fmtID(taskID)})
	if got["key"] != taskKey {
		t.Fatalf("get_task by id: %+v", got)
	}

	// update_task: owner setzen, Beschreibung ändern
	upd := callOK(t, cs, "update_task", map[string]any{"task": taskKey, "owner": "alice", "description": "Login fixen"})
	if upd["owner"] != "alice" || upd["description"] != "Login fixen" {
		t.Fatalf("update_task: %+v", upd)
	}
	// label leeren
	upd = callOK(t, cs, "update_task", map[string]any{"task": taskKey, "label": ""})
	if upd["label_id"] != nil {
		t.Fatalf("label nicht geleert: %+v", upd)
	}
	// due_date leeren
	upd = callOK(t, cs, "update_task", map[string]any{"task": taskKey, "due_date": "", "clear_due_date": true})
	if upd["due_date"] != nil {
		t.Fatalf("due_date nicht geleert: %+v", upd)
	}

	// move_task in Lane "Review"
	mov := callOK(t, cs, "move_task", map[string]any{"task": taskKey, "lane": "Review", "position": 0})
	if mov["lane_name"] != "Review" || num(mov["position"]) != 0 {
		t.Fatalf("move_task: %+v", mov)
	}

	// search_tasks
	sres := call(t, cs, "search_tasks", map[string]any{"owner": "alice", "overdue": false})
	found, _ := sres.StructuredContent.([]any)
	if len(found) != 1 {
		t.Fatalf("search_tasks: %+v", sres.StructuredContent)
	}
	sres = call(t, cs, "search_tasks", map[string]any{"text": "Login", "status": "Review"})
	if len(sres.StructuredContent.([]any)) != 1 {
		t.Fatalf("search text+status")
	}

	// delete_task: Nummer nicht wiederverwendet
	res = call(t, cs, "delete_task", map[string]any{"task": taskKey})
	if res.IsError {
		t.Fatalf("delete_task: %s", textOf(res))
	}
	t2 := callOK(t, cs, "create_task", map[string]any{"project": key, "description": "zweiter"})
	if num(t2["number"]) != 2 {
		t.Fatalf("nummer wiederverwendet: %v", t2["number"])
	}

	// globale Einstellungen
	gs := callOK(t, cs, "get_global_settings", map[string]any{})
	if _, ok := gs["owners"]; !ok {
		t.Fatalf("get_global_settings: %+v", gs)
	}
	gs = callOK(t, cs, "update_global_settings", map[string]any{"section": "owners", "action": "add", "name": "mcp-owner"})
	owners := gs["owners"].([]any)
	ownerFound := false
	for _, o := range owners {
		if o == "mcp-owner" {
			ownerFound = true
		}
	}
	if !ownerFound {
		t.Fatalf("owner nicht hinzugefügt: %v", owners)
	}
	// lanes sind fix: die Sektion gibt es nicht mehr
	res = call(t, cs, "update_global_settings", map[string]any{"section": "lanes", "action": "add", "name": "MCP-Lane"})
	if !res.IsError || !strings.Contains(textOf(res), "fix") {
		t.Fatalf("lane add global sollte scheitern: %s", textOf(res))
	}

	// Agent-Rolle: set_agent + get_tasks
	callOK(t, cs, "set_agent", map[string]any{"agent": "alice"})
	callOK(t, cs, "create_task", map[string]any{"project": key, "description": "Agent-Task", "owner": "alice"})
	gres := call(t, cs, "get_tasks", map[string]any{"project": key})
	if gres.IsError {
		t.Fatalf("get_tasks: %s", textOf(gres))
	}
	tasks, _ := gres.StructuredContent.([]any)
	if len(tasks) == 0 {
		t.Fatalf("get_tasks für alice: %+v", gres.StructuredContent)
	}
	for _, tk := range tasks {
		m := tk.(map[string]any)
		if m["owner"] != "alice" {
			t.Fatalf("falscher owner in get_tasks: %v", m["owner"])
		}
	}

	// delete_project
	res = call(t, cs, "delete_project", map[string]any{"project": key})
	if res.IsError {
		t.Fatalf("delete_project: %s", textOf(res))
	}
	res = call(t, cs, "list_projects", map[string]any{})
	if res.IsError {
		t.Fatalf("list_projects nach delete: %s", textOf(res))
	}
}

func fmtID(id int64) string {
	b := make([]byte, 0, 20)
	for id > 0 {
		b = append([]byte{byte('0' + id%10)}, b...)
		id /= 10
	}
	return string(b)
}

func mustSvc(t *testing.T) *service.Service {
	t.Helper()
	d, err := db.Open(context.Background(), t.TempDir()+"/e2e.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return service.New(d)
}

func TestToolErrorsAreHelpful(t *testing.T) {
	client, _ := newTestServer(t)
	ctx := context.Background()
	ct, st := sdk.NewInMemoryTransports()
	srv := NewServer(mustSvc(t), "")
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := callOK(t, cs, "create_project", map[string]any{"name": "Errs"})

	// 1025 Zeichen
	long := strings.Repeat("x", 1025)
	res := call(t, cs, "create_task", map[string]any{"project": p["key"], "description": long})
	if !res.IsError {
		t.Fatal("1025 Zeichen akzeptiert")
	}
	if !strings.Contains(textOf(res), "1024") {
		t.Fatalf("unverständliche Fehlermeldung: %s", textOf(res))
	}
	// fremdes Label
	res = call(t, cs, "create_task", map[string]any{"project": p["key"], "description": "ok", "label": "gibtsnicht"})
	if !res.IsError || !strings.Contains(textOf(res), "gibtsnicht") {
		t.Fatalf("fremdes label: %s", textOf(res))
	}
	// unbekannter Task
	res = call(t, cs, "get_task", map[string]any{"task": "NIX-99"})
	if !res.IsError {
		t.Fatal("unbekannter task")
	}
	// ungültiges Datum
	res = call(t, cs, "create_task", map[string]any{"project": p["key"], "description": "ok", "due_date": "vorige woche"})
	if !res.IsError {
		t.Fatal(" ungültiges datum akzeptiert")
	}
	// Pflicht-Lanes (Offen/In Arbeit/Review/Abgeschlossen) sind nicht löschbar
	board := callOK(t, cs, "get_project_board", map[string]any{"project": p["key"]})
	lanes := board["lanes"].([]any)
	if len(lanes) != 5 {
		t.Fatalf("lanes = %d", len(lanes))
	}
	res = call(t, cs, "configure_project_metadata", map[string]any{"project": p["key"], "kind": "lane", "action": "delete", "id": num(lanes[0].(map[string]any)["id"])})
	if !res.IsError || !strings.Contains(textOf(res), "fix") {
		t.Fatalf("lane delete: %s", textOf(res))
	}
}

func TestStdioSubprocess(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not found")
	}
	dbPath := t.TempDir() + "/stdio.db"
	cmd := exec.Command("go", "run", "./cmd/server", "--mcp", "--db", dbPath)
	cmd.Dir = repoRoot(t)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()
	client := sdk.NewClient(&sdk.Implementation{Name: "stdio-test"}, nil)
	cs, err := client.Connect(context.Background(), &sdk.IOTransport{Reader: stdout, Writer: stdin}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "create_project", Arguments: map[string]any{"name": "Stdio Proj"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("stdio create_project: %s", textOf(res))
	}
	m := res.StructuredContent.(map[string]any)
	if m["key"] == nil || m["key"] == "" {
		t.Fatalf("kein key: %+v", m)
	}
	// stdout darf nur Protokoll enthalten: IOTransport hätte sonst Parsefehler geworfen.
	_ = time.Now()
}

func repoRoot(t *testing.T) string {
	t.Helper()
	// Tests laufen im package-Verzeichnis; zwei Ebenen hoch.
	return "../.."
}

func TestAgentSessionBinding(t *testing.T) {
	svc := mustSvc(t)
	ctx := context.Background()
	p, _ := svc.CreateProject(ctx, "Bind", "x")
	svc.CreateTask(ctx, p.Key, "Mira-Auftrag", "", "mira", 0, 0, 0, nil, "")
	svc.CreateTask(ctx, p.Key, "Bob-Auftrag", "", "bob", 0, 0, 0, nil, "")

	server := NewServer(svc, "mira")
	client := sdk.NewClient(&sdk.Implementation{Name: "bind"}, nil)
	ct, st := sdk.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	// ohne agent-Parameter: bindung gilt
	res := call(t, cs, "get_tasks", map[string]any{})
	tasks, _ := res.StructuredContent.([]any)
	if len(tasks) != 1 || tasks[0].(map[string]any)["owner"] != "mira" {
		t.Fatalf("bindung: %+v", tasks)
	}
	// falscher Name: Fehler
	if res := call(t, cs, "get_tasks", map[string]any{"agent": "bob"}); !res.IsError {
		t.Fatal("falscher agent hätte fehlschlagen müssen")
	}
	// richtiger Name: ok
	call(t, cs, "get_tasks", map[string]any{"agent": "mira"})
	// set_agent mit fremdem Namen: Fehler
	if res := call(t, cs, "set_agent", map[string]any{"agent": "bob"}); !res.IsError {
		t.Fatal("set_agent fremd hätte fehlschlagen müssen")
	}
}

// AB-01: Session ?agent=mira darf nur eigene Tasks schreiben.
func TestAgentBindingEnforced(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir()+"/bind.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	svc := service.New(d)
	p, err := svc.CreateProject(ctx, "Bind Test", "")
	if err != nil {
		t.Fatal(err)
	}
	bobTask, err := svc.CreateTask(ctx, p.Key, "Bobs Task", "", "bob", 0, 0, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}

	server := NewServer(svc, "mira")
	client := sdk.NewClient(&sdk.Implementation{Name: "bind-test"}, nil)
	ct, st := sdk.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })

	mustFail := func(tool string, args map[string]any) {
		t.Helper()
		res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			return // Tool-Aufruf-Fehler zählt auch als Scheitern
		}
		if !res.IsError {
			t.Fatalf("%s sollte für mira auf Bobs Task scheitern, ergab: %+v", tool, res.StructuredContent)
		}
	}

	// Schreiben auf fremden Task
	mustFail("update_task", map[string]any{"task": bobTask.Key, "description": "geklaut"})
	mustFail("move_task", map[string]any{"task": bobTask.Key, "lane": "Backlog"})
	mustFail("delete_task", map[string]any{"task": bobTask.Key})
	mustFail("agent_get_task", map[string]any{"agent": "mira", "task": bobTask.Key})

	// create_task ohne Owner => owner=mira
	created := callOK(t, cs, "create_task", map[string]any{"project": p.Key, "description": "Miras Task"})
	if created["owner"] != "mira" {
		t.Fatalf("create_task ohne Owner: owner = %v", created["owner"])
	}
	// create_task mit fremdem Owner => Fehler
	mustFail("create_task", map[string]any{"project": p.Key, "description": "fremd", "owner": "bob"})

	// import_project_markdown ist im Agent-Toolset nicht registriert
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "import_project_markdown" {
			t.Fatal("import_project_markdown im Agent-Toolset registriert")
		}
	}
}

// AB-05: create_task mit Projekt-fremdem Agent scheitert.
func TestCreateTaskForeignAgentRejected(t *testing.T) {
	client, svc := newTestServer(t)
	ctx := context.Background()
	p, err := svc.CreateProject(ctx, "Foreign Agent", "")
	if err != nil {
		t.Fatal(err)
	}
	ct, st := sdk.NewInMemoryTransports()
	srv := NewServer(svc, "")
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "create_task", Arguments: map[string]any{
		"project": p.Key, "description": "fremd", "owner": "stranger",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(textOf(res), "stranger") {
		t.Fatalf("fremder Agent nicht abgelehnt: %+v %s", res, textOf(res))
	}
	// Ein Projekt-Owner funktioniert
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "create_task", Arguments: map[string]any{
		"project": p.Key, "description": "eigen", "owner": "alice",
	}})
	if err != nil || res.IsError {
		t.Fatalf("eigener Owner abgelehnt: %v %s", err, textOf(res))
	}
}

// AB-21: Die Tool-Listen stimmen mit der Doku überein.
func TestToolLists(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir()+"/tools.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	svc := service.New(d)

	orchSrv := NewServer(svc, "")
	orchClient := sdk.NewClient(&sdk.Implementation{Name: "orch"}, nil)
	ct, st := sdk.NewInMemoryTransports()
	go func() { _ = orchSrv.Run(ctx, st) }()
	orchCS, err := orchClient.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { orchCS.Close() })
	orchTools, err := orchCS.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	orchNames := map[string]bool{}
	for _, tool := range orchTools.Tools {
		orchNames[tool.Name] = true
	}
	wantOrch := []string{"list_projects", "create_project", "update_project", "delete_project",
		"get_project_board", "export_project_markdown", "import_project_markdown",
		"configure_project_metadata", "create_task", "get_task", "update_task", "move_task",
		"delete_task", "archive_project", "agent_get_tasks", "agent_get_task", "set_agent",
		"get_tasks", "get_global_settings", "update_global_settings", "search_tasks"}
	if len(wantOrch) != len(orchTools.Tools) {
		t.Fatalf("orchestrator: %d Tools, erwartet %d", len(orchTools.Tools), len(wantOrch))
	}
	for _, name := range wantOrch {
		if !orchNames[name] {
			t.Fatalf("orchestrator tool %q fehlt", name)
		}
	}

	agentSrv := NewServer(svc, "mira")
	agentClient := sdk.NewClient(&sdk.Implementation{Name: "agent"}, nil)
	ct2, st2 := sdk.NewInMemoryTransports()
	go func() { _ = agentSrv.Run(ctx, st2) }()
	agentCS, err := agentClient.Connect(ctx, ct2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { agentCS.Close() })
	agentTools, err := agentCS.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(agentTools.Tools) != 12 {
		t.Fatalf("agent: %d Tools, erwartet 12", len(agentTools.Tools))
	}
	for _, tool := range agentTools.Tools {
		switch tool.Name {
		case "create_project", "update_project", "delete_project", "import_project_markdown",
			"configure_project_metadata", "get_global_settings", "update_global_settings",
			"delete_task", "archive_project":
			t.Fatalf("agent toolset enthält Orchestrator-Tool %q", tool.Name)
		}
	}
}

// Die Agent-Toolset-Descriptions verweisen bei gebundener Session auf die
// Bindung statt auf "agent is required".
func TestBoundAgentDescriptions(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, t.TempDir()+"/desc.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	svc := service.New(d)

	srv := NewServer(svc, "mira")
	client := sdk.NewClient(&sdk.Implementation{Name: "desc-test"}, nil)
	ct, st := sdk.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]string{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool.Description
	}
	if !strings.Contains(byName["agent_get_task"], "mira") || !strings.Contains(byName["agent_get_task"], "implicit") {
		t.Fatalf("agent_get_task: %q", byName["agent_get_task"])
	}
	if !strings.Contains(byName["set_agent"], "mira") {
		t.Fatalf("set_agent: %q", byName["set_agent"])
	}
	if !strings.Contains(byName["get_tasks"], "mira") {
		t.Fatalf("get_tasks: %q", byName["get_tasks"])
	}
}
