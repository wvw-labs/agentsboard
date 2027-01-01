// Package mcp registers all Kanban tools on an MCP server (stdio and
// streamable HTTP) and delegates everything to the service layer.
package mcp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"agentsboard/internal/service"
)

// NewServer builds the MCP server. Ein einziger Parameter: boundAgent
// (Query ?agent=<name>). presence => Agent-Toolset (Queue, Tasks
// anlegen/ändern/bewegen, Board lesen) + Session-Bindung; leer => volles
// Orchestrator-Toolset.
func NewServer(svc *service.Service, boundAgent string) *sdk.Server {
	orch := boundAgent == ""
	instructions := "Kanban board: projects, lanes, tasks and metadata. Tasks are addressable by ID or KEY-n. Error messages are in German and explain how to fix the input."
	if boundAgent != "" {
		instructions += " Session is bound to agent '" + boundAgent + "': you act as " + boundAgent +
			"; the agent parameter is implicit everywhere, and writes apply only to tasks owned by " + boundAgent + "."
	}
	s := sdk.NewServer(&sdk.Implementation{
		Name:    "agentsboard",
		Version: "1.0.0",
	}, &sdk.ServerOptions{
		Instructions: instructions,
	})

	reg := &registry{svc: svc, bound: boundAgent}
	sdk.AddTool(s, &sdk.Tool{Name: "list_projects", Description: "Lists all projects with statistics (task counts, progress, overdue). Returns the project keys that all other tools expect in their project parameter."}, reg.listProjects)
	if orch {
		sdk.AddTool(s, &sdk.Tool{Name: "create_project", Description: "Creates a project. Fixed lanes Backlog/Offen/In Arbeit/Review/Abgeschlossen and defaults (labels task/bug/feature/doc, modules frontend/backend/database, priorities none..urgent) are created automatically. The project key is derived from the name."}, reg.createProject)
		sdk.AddTool(s, &sdk.Tool{Name: "update_project", Description: "Updates a project name and/or description. Only specified fields change. Project by ID or key (see list_projects)."}, reg.updateProject)
		sdk.AddTool(s, &sdk.Tool{Name: "delete_project", Description: "Deletes a project including all its lanes, labels, modules, priorities and tasks."}, reg.deleteProject)
	}
	sdk.AddTool(s, &sdk.Tool{Name: "get_project_board", Description: "Returns the full project board state: lanes, labels, modules, priorities and all tasks."}, reg.getBoard)
	sdk.AddTool(s, &sdk.Tool{Name: "export_project_markdown", Description: "Exports the whole project as Markdown: H1 = project name, description below, one H2 section per lane, tasks as '- [marker] KEY · due · @owner · label/module/priority — description' with a '- result:' sub-bullet. Markers: [-] Backlog, [ ] Offen, [+] In Arbeit, [~] Review, [x] Abgeschlossen."}, reg.exportMarkdown)
	if orch {
		sdk.AddTool(s, &sdk.Tool{Name: "import_project_markdown", Description: "Imports Markdown (export format) back into the project: existing keys are updated (lane/due/owner/meta/result), new lines are created, unmentioned tasks stay untouched. Lane headings must exist."}, reg.importMarkdown)
	}
	if orch {
		sdk.AddTool(s, &sdk.Tool{Name: "configure_project_metadata", Description: "Manages labels, modules and priorities (lanes are fixed: Backlog + Offen/In Arbeit/Review/Abgeschlossen, not changeable). action: add (name; optional color), update (id, name, optional color), delete (id), reorder (id, 0-based position; priorities only). Deleting a label/module/priority sets the field of affected tasks to NULL."}, reg.configureMetadata)
	}
	sdk.AddTool(s, &sdk.Tool{Name: "create_task", Description: "Creates a task. description: 1–255 characters. lane: lane name or ID (empty = first lane). label/module/priority: name within the project (empty = not set). due_date: YYYY-MM-DD or RFC3339. The task gets the identifier KEY-n."}, reg.createTask)
	sdk.AddTool(s, &sdk.Tool{Name: "get_task", Description: "Reads one task by ID or KEY-n (e.g. \"KAN-3\")."}, reg.getTask)
	sdk.AddTool(s, &sdk.Tool{Name: "update_task", Description: "Updates a task (ID or KEY-n). Omitted fields stay unchanged. An empty string explicitly clears owner/label/module/priority; clear_due_date=true removes the due date."}, reg.updateTask)
	sdk.AddTool(s, &sdk.Tool{Name: "move_task", Description: "Moves a task to another lane (lane: name or ID) and optionally to a position (0-based; the task slides in there)."}, reg.moveTask)
	if orch {
		sdk.AddTool(s, &sdk.Tool{Name: "delete_task", Description: "Deletes a task (ID or KEY-n). Task numbers are not reused."}, reg.deleteTask)
		sdk.AddTool(s, &sdk.Tool{Name: "archive_project", Description: "Archives or restores a project (superadmin)."}, reg.archiveProject)
	}
	agentNote := "agent is required."
	setAgentDesc := "Sets which owner (agent) the MCP client acts as. Over stdio this applies to the connection, over HTTP process-wide; alternatively agent can be passed with each tool call."
	getTasksDesc := "Returns the tasks of an owner (agent). agent optional (defaults to the currently set agent), project optional (key), limit optional."
	if boundAgent != "" {
		agentNote = "agent is implicit (session bound to '" + boundAgent + "')."
		setAgentDesc = "Session is bound to '" + boundAgent + "'; set_agent only accepts '" + boundAgent + "'."
		getTasksDesc = "Returns the tasks of the bound agent '" + boundAgent + "'. project optional (key), limit optional."
	}
	sdk.AddTool(s, &sdk.Tool{Name: "agent_get_tasks", Description: "AGENT: Lists the tasks of an owner. " + agentNote + " project/lane/limit optional."}, reg.agentGetTasks)
	sdk.AddTool(s, &sdk.Tool{Name: "agent_get_task", Description: "AGENT: Returns one task (by ID or KEY-n). " + agentNote}, reg.agentGetTask)
	sdk.AddTool(s, &sdk.Tool{Name: "set_agent", Description: setAgentDesc}, reg.setAgent)
	sdk.AddTool(s, &sdk.Tool{Name: "get_tasks", Description: getTasksDesc}, reg.getTasks)
	if orch {
		sdk.AddTool(s, &sdk.Tool{Name: "get_global_settings", Description: "Returns the global settings: owner list and defaults (labels/modules/priorities) for new projects. Lanes are fixed and not configurable."}, reg.getGlobalSettings)
		sdk.AddTool(s, &sdk.Tool{Name: "update_global_settings", Description: "Changes the global settings. section: owners|labels|modules|priorities|language; action: add|delete; fields: name, color (labels/priorities); language: name=de|en. Returns the updated settings."}, reg.updateGlobalSettings)
	}
	sdk.AddTool(s, &sdk.Tool{Name: "search_tasks", Description: "Searches tasks across all projects (or one via project) by owner, priority (name), status (open, done or lane name), due_before/due_after (YYYY-MM-DD or RFC3339), overdue (bool), text (substring in description) and limit."}, reg.searchTasks)
	return s
}

type registry struct {
	svc      *service.Service
	agent    sync.Mutex
	curAgent string
	bound    string // Session-Bindung via ?agent=<name> (leer = keine)
}

// resolveAgent erzwingt die Session-Bindung: wenn der Client mit ?agent=gebunden
// ist, müssen alle Agent-Aufrufe denselben Namen tragen (oder keinen, dann gilt
// der Bindung). So arbeitet jeder Agent wirklich nur seine eigenen Sachen.
// guardBoundWrite erzwingt die Session-Bindung beim Schreiben: Nur Tasks
// des gebundenen Agenten dürfen geändert/verschoben werden.
func (r *registry) guardBoundWrite(t *service.Task) error {
	if r.bound == "" {
		return nil
	}
	if t.Owner != r.bound {
		return fmt.Errorf("session gebunden an %q, Task %s gehört an %q", r.bound, t.Key, t.Owner)
	}
	return nil
}

func (r *registry) resolveAgent(called string) (string, error) {
	if r.bound == "" {
		return called, nil
	}
	if called != "" && called != r.bound {
		return "", fmt.Errorf("session gebunden an %q, Aufruf sagt %q", r.bound, called)
	}
	return r.bound, nil
}

// --- projects ---

type listProjectsIn struct{}

func (r *registry) listProjects(ctx context.Context, _ *sdk.CallToolRequest, _ listProjectsIn) (*sdk.CallToolResult, any, error) {
	projects, err := r.svc.ListProjects(ctx, "created", "all")
	if err != nil {
		return nil, nil, err
	}
	return nil, projects, nil
}

type createProjectIn struct {
	Name        string `json:"name" jsonschema:"project name"`
	Description string `json:"description,omitempty" jsonschema:"optional description"`
}

func (r *registry) createProject(ctx context.Context, _ *sdk.CallToolRequest, in createProjectIn) (*sdk.CallToolResult, any, error) {
	p, err := r.svc.CreateProject(ctx, in.Name, in.Description)
	if err != nil {
		return nil, nil, fmt.Errorf("Projekt \"%s\" anlegen: %w", in.Name, err)
	}
	return nil, p, nil
}

type updateProjectIn struct {
	Project     string  `json:"project" jsonschema:"project key (see list_projects, e.g. LLAMAT) or numeric ID — name does not work"`
	Name        *string `json:"name,omitempty" jsonschema:"new name (omitted = unchanged)"`
	Description *string `json:"description,omitempty" jsonschema:"new description (omitted = unchanged)"`
}

func (r *registry) updateProject(ctx context.Context, _ *sdk.CallToolRequest, in updateProjectIn) (*sdk.CallToolResult, any, error) {
	p, err := r.svc.UpdateProject(ctx, in.Project, derefStr(in.Name), derefStr(in.Description), in.Name != nil, in.Description != nil)
	if err != nil {
		return nil, nil, fmt.Errorf("Projekt %s aktualisieren: %w", in.Project, err)
	}
	return nil, p, nil
}

type projectRefIn struct {
	Project string `json:"project" jsonschema:"project key (see list_projects, e.g. LLAMAT) or numeric ID — name does not work"`
}

func (r *registry) deleteProject(ctx context.Context, _ *sdk.CallToolRequest, in projectRefIn) (*sdk.CallToolResult, any, error) {
	if err := r.svc.DeleteProject(ctx, in.Project); err != nil {
		return nil, nil, fmt.Errorf("Projekt %s löschen: %w", in.Project, err)
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Projekt " + in.Project + " gelöscht."}}}, nil, nil
}

type importMarkdownIn struct {
	Project  string `json:"project" jsonschema:"project key (see list_projects, e.g. LLAMAT) or numeric ID — name does not work"`
	Markdown string `json:"markdown" jsonschema:"Markdown in export format"`
}

func (r *registry) exportMarkdown(ctx context.Context, _ *sdk.CallToolRequest, in projectRefIn) (*sdk.CallToolResult, any, error) {
	md, err := r.svc.ExportMarkdown(ctx, in.Project)
	if err != nil {
		return nil, nil, err
	}
	return nil, md, nil
}

func (r *registry) importMarkdown(ctx context.Context, _ *sdk.CallToolRequest, in importMarkdownIn) (*sdk.CallToolResult, any, error) {
	// ImportMarkdown legt fehlende Projekte selbst an (nur bei ErrNotFound,
	// Key-Validierung inklusive) und läuft atomar.
	res, err := r.svc.ImportMarkdown(ctx, in.Project, in.Markdown)
	if err != nil {
		return nil, nil, err
	}
	return nil, res, nil
}

func (r *registry) getBoard(ctx context.Context, _ *sdk.CallToolRequest, in projectRefIn) (*sdk.CallToolResult, any, error) {
	b, err := r.svc.GetBoard(ctx, in.Project)
	if err != nil {
		return nil, nil, fmt.Errorf("Board %s laden: %w", in.Project, err)
	}
	return nil, b, nil
}

// --- metadata ---

type configureMetadataIn struct {
	Project  string `json:"project" jsonschema:"project key (see list_projects, e.g. LLAMAT) or numeric ID — name does not work"`
	Kind     string `json:"kind" jsonschema:"lane|label|module|priority"`
	Action   string `json:"action" jsonschema:"add|update|delete|reorder"`
	ID       int64  `json:"id,omitempty" jsonschema:"entity ID (for update/delete/reorder)"`
	Name     string `json:"name,omitempty" jsonschema:"name (for add/update)"`
	Color    string `json:"color,omitempty" jsonschema:"color as #rrggbb (label/priority)"`
	IsDone   *bool  `json:"is_done,omitempty" jsonschema:"nur Lane: als erledigte Lane markieren"`
	Position int    `json:"position,omitempty" jsonschema:"lane delete: target lane ID; reorder: 0-based target position"`
}

func (r *registry) configureMetadata(ctx context.Context, _ *sdk.CallToolRequest, in configureMetadataIn) (*sdk.CallToolResult, any, error) {
	kind, err := parseKind(in.Kind)
	if err != nil {
		return nil, nil, err
	}
	action, err := parseAction(in.Action)
	if err != nil {
		return nil, nil, err
	}
	board, err := r.svc.ConfigureMetadata(ctx, in.Project, service.MetaOp{
		Kind: kind, Action: action, ID: in.ID, Name: in.Name, Color: in.Color,
		IsDone: in.IsDone, MoveToID: in.Position,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("Metadaten (%s/%s): %w", in.Kind, in.Action, err)
	}
	return nil, board, nil
}

func parseKind(s string) (service.MetaKind, error) {
	switch service.MetaKind(strings.ToLower(strings.TrimSpace(s))) {
	case service.KindLane:
		return service.KindLane, nil
	case service.KindLabel:
		return service.KindLabel, nil
	case service.KindModule:
		return service.KindModule, nil
	case service.KindPriority:
		return service.KindPriority, nil
	}
	return "", fmt.Errorf("unknown type %q: use lane, label, module or priority", s)
}

func parseAction(s string) (service.MetaAction, error) {
	switch service.MetaAction(strings.ToLower(strings.TrimSpace(s))) {
	case service.ActionAdd:
		return service.ActionAdd, nil
	case service.ActionUpdate:
		return service.ActionUpdate, nil
	case service.ActionDelete:
		return service.ActionDelete, nil
	case service.ActionReorder:
		return service.ActionReorder, nil
	}
	return "", fmt.Errorf("unknown action %q: use add, update, delete or reorder", s)
}

// --- tasks ---

type createTaskIn struct {
	Project     string `json:"project" jsonschema:"project key (see list_projects, e.g. LLAMAT) or numeric ID — name does not work"`
	Description string `json:"description" jsonschema:"task description, 1–255 characters"`
	Result      string `json:"result,omitempty" jsonschema:"result/outcome as free text"`
	Lane        string `json:"lane,omitempty" jsonschema:"lane name or ID (empty = first lane)"`
	Owner       string `json:"owner,omitempty" jsonschema:"owner (agent name)"`
	Label       string `json:"label,omitempty" jsonschema:"label name within the project (empty = no label)"`
	Module      string `json:"module,omitempty" jsonschema:"module name within the project (empty = no module)"`
	Priority    string `json:"priority,omitempty" jsonschema:"priority name within the project (empty = none)"`
	DueDate     string `json:"due_date,omitempty" jsonschema:"due date as YYYY-MM-DD or RFC3339"`
}

func (r *registry) createTask(ctx context.Context, _ *sdk.CallToolRequest, in createTaskIn) (*sdk.CallToolResult, any, error) {
	p, err := r.svc.GetProject(ctx, in.Project)
	if err != nil {
		return nil, nil, fmt.Errorf("Projekt %s: %w", in.Project, err)
	}
	labelID, err := resolveByName(ctx, r.svc, p.ID, "labels", in.Label)
	if err != nil {
		return nil, nil, err
	}
	moduleID, err := resolveByName(ctx, r.svc, p.ID, "modules", in.Module)
	if err != nil {
		return nil, nil, err
	}
	priorityID, err := resolveByName(ctx, r.svc, p.ID, "priorities", in.Priority)
	if err != nil {
		return nil, nil, err
	}
	var due *time.Time
	if due, err = parseDue(in.DueDate); err != nil {
		return nil, nil, err
	}
	owner := in.Owner
	if r.bound != "" {
		// Gebundene Session: Owner ist immer der gebundene Agent.
		if owner != "" && owner != r.bound {
			return nil, nil, fmt.Errorf("session gebunden an %q, Owner %q ist nicht erlaubt", r.bound, owner)
		}
		owner = r.bound
	} else if owner == "" {
		r.agent.Lock()
		owner = r.curAgent
		r.agent.Unlock()
	}
	// Nur im Projekt konfigurierte Agenten sind als Owner erlaubt.
	if owner != "" {
		po, poerr := r.svc.ProjectOwners(ctx, p.ID)
		if poerr != nil {
			return nil, nil, poerr
		}
		known := false
		for _, o := range po {
			if o == owner {
				known = true
				break
			}
		}
		if !known {
			return nil, nil, fmt.Errorf("Agent %q ist für Projekt %s nicht konfiguriert", owner, p.Key)
		}
	}
	task, err := r.svc.CreateTask(ctx, p.Key, in.Description, in.Result, owner, labelID, moduleID, priorityID, due, in.Lane)
	if err != nil {
		return nil, nil, fmt.Errorf("Task anlegen: %w", err)
	}
	return nil, task, nil
}

type taskRefIn struct {
	Task string `json:"task" jsonschema:"task ID or KEY-n"`
}

func (r *registry) getTask(ctx context.Context, _ *sdk.CallToolRequest, in taskRefIn) (*sdk.CallToolResult, any, error) {
	t, err := r.svc.GetTask(ctx, in.Task)
	if err != nil {
		return nil, nil, fmt.Errorf("Task %s: %w", in.Task, err)
	}
	return nil, t, nil
}

type updateTaskIn struct {
	Task         string  `json:"task" jsonschema:"task ID or KEY-n"`
	Description  *string `json:"description,omitempty" jsonschema:"new description (1–255 characters)"`
	Result       *string `json:"result,omitempty" jsonschema:"new result; empty string clears"`
	Owner        *string `json:"owner,omitempty" jsonschema:"new owner; empty string clears"`
	Label        *string `json:"label,omitempty" jsonschema:"label name; empty string clears"`
	Module       *string `json:"module,omitempty" jsonschema:"module name; empty string clears"`
	Priority     *string `json:"priority,omitempty" jsonschema:"priority name; empty string clears"`
	DueDate      *string `json:"due_date,omitempty" jsonschema:"YYYY-MM-DD or RFC3339"`
	ClearDueDate bool    `json:"clear_due_date,omitempty" jsonschema:"remove the due date"`
	Lane         string  `json:"lane,omitempty" jsonschema:"lane name or ID (empty = unchanged)"`
}

func (r *registry) updateTask(ctx context.Context, _ *sdk.CallToolRequest, in updateTaskIn) (*sdk.CallToolResult, any, error) {
	old, err := r.svc.GetTask(ctx, in.Task)
	if err != nil {
		return nil, nil, fmt.Errorf("Task %s: %w", in.Task, err)
	}
	if err := r.guardBoundWrite(old); err != nil {
		return nil, nil, err
	}
	if r.bound != "" && in.Owner != nil && *in.Owner != r.bound && *in.Owner != "" {
		return nil, nil, fmt.Errorf("session gebunden an %q, Owner kann nicht auf %q gesetzt werden", r.bound, *in.Owner)
	}
	u := service.TaskUpdate{}
	if in.Description != nil {
		u.Description = in.Description
	}
	if in.Result != nil {
		u.Result = in.Result
	}
	if in.Owner != nil {
		u.Owner = in.Owner
	}
	if in.Label != nil {
		id, err := resolveByName(ctx, r.svc, old.ProjectID, "labels", *in.Label)
		if err != nil {
			return nil, nil, err
		}
		u.LabelID = &id
	}
	if in.Module != nil {
		id, err := resolveByName(ctx, r.svc, old.ProjectID, "modules", *in.Module)
		if err != nil {
			return nil, nil, err
		}
		u.ModuleID = &id
	}
	if in.Priority != nil {
		id, err := resolveByName(ctx, r.svc, old.ProjectID, "priorities", *in.Priority)
		if err != nil {
			return nil, nil, err
		}
		u.PriorityID = &id
	}
	if in.DueDate != nil {
		var due *time.Time
		if due, err = parseDue(*in.DueDate); err != nil {
			return nil, nil, err
		}
		if due != nil {
			u.DueDate = due
		} else {
			u.ClearDueDate = true
		}
	}
	u.ClearDueDate = u.ClearDueDate || in.ClearDueDate
	if strings.TrimSpace(in.Lane) != "" {
		laneID, err := resolveLaneID(ctx, r.svc, old.ProjectID, in.Lane)
		if err != nil {
			return nil, nil, err
		}
		u.LaneID = &laneID
	}
	t, err := r.svc.UpdateTask(ctx, in.Task, u)
	if err != nil {
		return nil, nil, fmt.Errorf("Task %s aktualisieren: %w", in.Task, err)
	}
	return nil, t, nil
}

type moveTaskIn struct {
	Task     string `json:"task" jsonschema:"task ID or KEY-n"`
	Lane     string `json:"lane,omitempty" jsonschema:"target lane (name or ID; empty = unchanged)"`
	Position *int   `json:"position,omitempty" jsonschema:"target position, 0-based (omitted = end)"`
}

func (r *registry) moveTask(ctx context.Context, _ *sdk.CallToolRequest, in moveTaskIn) (*sdk.CallToolResult, any, error) {
	t, err := r.svc.GetTask(ctx, in.Task)
	if err != nil {
		return nil, nil, fmt.Errorf("Task %s: %w", in.Task, err)
	}
	if err := r.guardBoundWrite(t); err != nil {
		return nil, nil, err
	}
	laneRef := in.Lane
	if strings.TrimSpace(laneRef) == "" {
		laneRef = fmt.Sprintf("%d", t.LaneID)
	}
	pos := 1000000 // ans Ende, wenn keine Position angegeben
	if in.Position != nil {
		pos = *in.Position
	}
	moved, err := r.svc.MoveTask(ctx, in.Task, laneRef, pos, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("Task verschieben: %w", err)
	}
	return nil, moved, nil
}

func (r *registry) deleteTask(ctx context.Context, _ *sdk.CallToolRequest, in taskRefIn) (*sdk.CallToolResult, any, error) {
	if t, err := r.svc.GetTask(ctx, in.Task); err == nil {
		if err := r.guardBoundWrite(t); err != nil {
			return nil, nil, err
		}
	}
	if err := r.svc.DeleteTask(ctx, in.Task); err != nil {
		return nil, nil, fmt.Errorf("Task %s löschen: %w", in.Task, err)
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Task " + in.Task + " gelöscht."}}}, nil, nil
}

type searchTasksIn struct {
	Project   string `json:"project,omitempty" jsonschema:"optional: project key (see list_projects) or numeric ID — name does not work"`
	Owner     string `json:"owner,omitempty" jsonschema:"owner name, exact"`
	Priority  string `json:"priority,omitempty" jsonschema:"priority name, exact"`
	Status    string `json:"status,omitempty" jsonschema:"open, done or lane name"`
	DueBefore string `json:"due_before,omitempty" jsonschema:"YYYY-MM-DD or RFC3339"`
	DueAfter  string `json:"due_after,omitempty" jsonschema:"YYYY-MM-DD or RFC3339"`
	Overdue   bool   `json:"overdue,omitempty" jsonschema:"only overdue tasks"`
	Text      string `json:"text,omitempty" jsonschema:"substring search in description"`
	Limit     int    `json:"limit,omitempty" jsonschema:"max. number of results (0 = all)"`
}

func (r *registry) searchTasks(ctx context.Context, _ *sdk.CallToolRequest, in searchTasksIn) (*sdk.CallToolResult, any, error) {
	f := service.TaskFilter{
		ProjectRef: in.Project, Owner: in.Owner, Priority: in.Priority,
		Status: in.Status, Overdue: in.Overdue, Text: in.Text, Limit: in.Limit,
	}
	var err error
	if f.DueBefore, err = parseDue(in.DueBefore); err != nil {
		return nil, nil, fmt.Errorf("due_before: %w", err)
	}
	if f.DueAfter, err = parseDue(in.DueAfter); err != nil {
		return nil, nil, fmt.Errorf("due_after: %w", err)
	}
	tasks, err := r.svc.SearchTasks(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	return nil, tasks, nil
}

// --- helpers ---

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// resolveByName resolves an entity name within a project to its ID.
// Empty name returns 0 (not set).
func resolveByName(ctx context.Context, svc *service.Service, projectID int64, table, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, nil
	}
	board, err := svc.GetBoard(ctx, fmt.Sprintf("%d", projectID))
	if err != nil {
		return 0, err
	}
	switch table {
	case "labels":
		for _, l := range board.Labels {
			if strings.EqualFold(l.Name, name) {
				return l.ID, nil
			}
		}
	case "modules":
		for _, m := range board.Modules {
			if strings.EqualFold(m.Name, name) {
				return m.ID, nil
			}
		}
	case "priorities":
		for _, p := range board.Priorities {
			if strings.EqualFold(p.Name, name) {
				return p.ID, nil
			}
		}
	}
	return 0, fmt.Errorf("%s %q nicht gefunden im Projekt %s", table, name, board.Project.Key)
}

func resolveLaneID(ctx context.Context, svc *service.Service, projectID int64, ref string) (int64, error) {
	board, err := svc.GetBoard(ctx, fmt.Sprintf("%d", projectID))
	if err != nil {
		return 0, err
	}
	ref = strings.TrimSpace(ref)
	for _, l := range board.Lanes {
		if fmt.Sprintf("%d", l.ID) == ref || strings.EqualFold(l.Name, ref) {
			return l.ID, nil
		}
	}
	return 0, fmt.Errorf("Lane %q nicht im Projekt %s", ref, board.Project.Key)
}

// parseDue accepts "" (nil), YYYY-MM-DD (server local time) or RFC3339.
func parseDue(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return &t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t, nil
	}
	return nil, fmt.Errorf("Datum %q nicht verstanden: YYYY-MM-DD oder RFC3339 erwartet", s)
}

type globalSettingsIn struct{}

func (r *registry) getGlobalSettings(ctx context.Context, _ *sdk.CallToolRequest, _ globalSettingsIn) (*sdk.CallToolResult, any, error) {
	g, err := r.svc.GetGlobalSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	return nil, g, nil
}

type updateGlobalIn struct {
	Section string `json:"section" jsonschema:"owners|lanes|labels|modules|priorities|language"`
	Action  string `json:"action" jsonschema:"add|delete"`
	Name    string `json:"name,omitempty" jsonschema:"name of the entry"`
	Color   string `json:"color,omitempty" jsonschema:"color for labels/priorities"`
	IsDone  *bool  `json:"is_done,omitempty" jsonschema:"lanes only"`
}

func (r *registry) updateGlobalSettings(ctx context.Context, _ *sdk.CallToolRequest, in updateGlobalIn) (*sdk.CallToolResult, any, error) {
	g, err := r.svc.GetGlobalSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	isDone := in.IsDone != nil && *in.IsDone
	g, err = service.MutateGlobal(g, in.Section, in.Action, in.Name, in.Color, isDone)
	if err != nil {
		return nil, nil, err
	}
	if err := r.svc.SetGlobalSettings(ctx, g); err != nil {
		return nil, nil, err
	}
	return nil, g, nil
}

type setAgentIn struct {
	Agent string `json:"agent" jsonschema:"owner name the client acts as"`
}

func (r *registry) setAgent(_ context.Context, _ *sdk.CallToolRequest, in setAgentIn) (*sdk.CallToolResult, any, error) {
	if err := service.ValidateOwner(in.Agent); err != nil {
		return nil, nil, err
	}
	if r.bound != "" && in.Agent != r.bound {
		return nil, nil, fmt.Errorf("session gebunden an %q, set_agent sagt %q", r.bound, in.Agent)
	}
	r.agent.Lock()
	r.curAgent = in.Agent
	r.agent.Unlock()
	return nil, map[string]any{"agent": in.Agent}, nil
}

type getTasksIn struct {
	Agent   string `json:"agent,omitempty" jsonschema:"owner name; empty = currently set agent"`
	Project string `json:"project,omitempty" jsonschema:"project key (see list_projects), empty = all projects"`
	Limit   int    `json:"limit,omitempty" jsonschema:"max. number of tasks"`
}

func (r *registry) getTasks(ctx context.Context, _ *sdk.CallToolRequest, in getTasksIn) (*sdk.CallToolResult, any, error) {
	agent, err := r.resolveAgent(in.Agent)
	if err != nil {
		return nil, nil, err
	}
	if agent == "" {
		r.agent.Lock()
		agent = r.curAgent
		r.agent.Unlock()
	}
	if agent == "" {
		return nil, nil, fmt.Errorf("kein agent angegeben: set_agent aufrufen oder agent-Parameter mitgeben")
	}
	tasks, err := r.svc.TasksByOwner(ctx, agent, in.Project, in.Limit, "")
	if err != nil {
		return nil, nil, err
	}
	return nil, tasks, nil
}

type agentGetTasksIn struct {
	Agent   string `json:"agent" jsonschema:"owner name, required"`
	Project string `json:"project,omitempty" jsonschema:"project key (see list_projects)"`
	Lane    string `json:"lane,omitempty" jsonschema:"lane name"`
	Limit   int    `json:"limit,omitempty"`
}

func (r *registry) agentGetTasks(ctx context.Context, _ *sdk.CallToolRequest, in agentGetTasksIn) (*sdk.CallToolResult, any, error) {
	agent, err := r.resolveAgent(in.Agent)
	if err != nil {
		return nil, nil, err
	}
	if agent == "" {
		return nil, nil, fmt.Errorf("agent ist Pflicht")
	}
	// Lane filtert schon in SQL — vor dem Limit.
	tasks, err := r.svc.TasksByOwner(ctx, agent, in.Project, in.Limit, in.Lane)
	if err != nil {
		return nil, nil, err
	}
	return nil, tasks, nil
}

type agentGetTaskIn struct {
	Agent string `json:"agent" jsonschema:"owner name, required"`
	Task  string `json:"task" jsonschema:"task ID or KEY-n"`
}

func (r *registry) agentGetTask(ctx context.Context, _ *sdk.CallToolRequest, in agentGetTaskIn) (*sdk.CallToolResult, any, error) {
	agent, err := r.resolveAgent(in.Agent)
	if err != nil {
		return nil, nil, err
	}
	if agent == "" {
		return nil, nil, fmt.Errorf("agent ist Pflicht")
	}
	t, err := r.svc.GetTask(ctx, in.Task)
	if err != nil {
		return nil, nil, err
	}
	if r.bound != "" && t.Owner != agent {
		return nil, nil, fmt.Errorf("Task %s gehört an %q, nicht an %q", t.Key, t.Owner, agent)
	}
	return nil, t, nil
}

type archiveProjectIn struct {
	Project  string `json:"project" jsonschema:"project key (see list_projects, e.g. LLAMAT) or numeric ID — name does not work"`
	Archived *bool  `json:"archived,omitempty" jsonschema:"true = archive, false = restore; default true"`
}

func (r *registry) archiveProject(ctx context.Context, _ *sdk.CallToolRequest, in archiveProjectIn) (*sdk.CallToolResult, any, error) {
	arch := true
	if in.Archived != nil {
		arch = *in.Archived
	}
	if err := r.svc.ArchiveProject(ctx, in.Project, arch); err != nil {
		return nil, nil, err
	}
	return nil, map[string]any{"project": in.Project, "archived": arch}, nil
}
