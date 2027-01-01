package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"agentsboard/internal/i18n"
	"agentsboard/internal/service"
	rootweb "agentsboard/web"
)

// Server bundles the HTTP handlers.
type Server struct {
	svc  *service.Service
	mux  *http.ServeMux
	cop  http.CrossOriginProtection
	log  *slog.Logger
	mcpH http.Handler

	mu      sync.Mutex
	clients map[chan struct{}]struct{} // SSE-Verbindungen für Live-Updates

	allowedHosts []string // Host-Allowlist gegen DNS-Rebinding (leer = Defaults)
}

// defaultAllowedHosts sind die ohne Konfiguration erlaubten Host-Header.
// host.docker.internal: MCP-Zugriff vom Container auf den Host (Docker Desktop).
var defaultAllowedHosts = []string{"localhost", "127.0.0.1", "[::1]", "::1", "host.docker.internal"}

// SetAllowedHosts ergänzt die Host-Allowlist (für --allowed-hosts).
func (s *Server) SetAllowedHosts(hosts []string) {
	s.allowedHosts = append(append([]string{}, defaultAllowedHosts...), hosts...)
}

// hostCheck lehnt Request-Hosts ab, die nicht in der Allowlist stehen
// (DNS-Rebinding: attacker.com löst auf 127.0.0.1 auf, Host-Header bleibt).
func (s *Server) hostCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		allowed := s.allowedHosts
		if len(allowed) == 0 {
			allowed = defaultAllowedHosts
		}
		for _, a := range allowed {
			if strings.EqualFold(a, host) {
				next.ServeHTTP(w, r)
				return
			}
		}
		// IP-Literale immer erlauben (LAN-Zugriff, Docker-Port-Mapping):
		// DNS-Rebinding braucht einen Domain-Host-Header, keine IP.
		if net.ParseIP(host) != nil {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "Host nicht erlaubt", http.StatusForbidden)
	})
}

// New builds the web server. mcpHandler serves /mcp (may be nil).
func New(svc *service.Service, log *slog.Logger, mcpHandler http.Handler) *Server {
	s := &Server{svc: svc, log: log, mcpH: mcpHandler}
	mux := http.NewServeMux()
	s.mux = mux

	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(rootweb.Static)))
	mux.HandleFunc("GET /{$}", s.dashboard)
	mux.HandleFunc("POST /projects", s.createProject)
	mux.HandleFunc("POST /projects/{id}/delete", s.deleteProject)
	mux.HandleFunc("POST /projects/{id}/archive", s.archiveProject)
	mux.HandleFunc("GET /projects/{id}", s.board)
	mux.HandleFunc("GET /projects/{id}/board-state", s.boardState)
	mux.HandleFunc("POST /projects/{id}/tasks", s.createTask)
	mux.HandleFunc("GET /projects/{id}/tasks/new", s.newTask)
	mux.HandleFunc("GET /projects/{id}/export", s.exportProject)
	mux.HandleFunc("GET /projects/{id}/tasks/{task}/edit", s.editTask)
	mux.HandleFunc("POST /projects/{id}/tasks/{task}", s.updateTask)
	mux.HandleFunc("POST /projects/{id}/tasks/{task}/delete", s.deleteTask)
	mux.HandleFunc("POST /projects/{id}/tasks/{task}/move", s.moveTask)
	mux.HandleFunc("GET /projects/{id}/settings", s.settings)
	mux.HandleFunc("POST /projects/{id}/settings", s.updateSettings)
	mux.HandleFunc("GET /settings", s.globalSettings)
	mux.HandleFunc("POST /settings", s.updateGlobalSettings)
	mux.HandleFunc("GET /events", s.events)
	s.clients = map[chan struct{}]struct{}{}
	if mcpHandler != nil {
		mux.Handle("/mcp", s.originCheck(mcpHandler))
	}
	return s
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.cop.Handler(s.hostCheck(accessLog(s.log, recoverer(s.log, s.bodyLimit(s.mux)))))
}

func accessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Info("req", "method", r.Method, "path", r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

func recoverer(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				log.Error("panic", "err", err, "path", r.URL.Path, "stack", string(debug.Stack()))
				http.Error(w, "Interner Serverfehler", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

const maxBody = 1 << 20 // 1 MiB

func (s *Server) bodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxBody {
			http.Error(w, "Zu großer Request", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// originCheck rejects cross-origin requests to /mcp.
func (s *Server) originCheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host == "" || u.Host != r.Host {
				http.Error(w, "Cross-Origin nicht erlaubt", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// --- template rendering ---

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	dataMap, ok := data.(map[string]any)
	if !ok {
		s.log.Error("render: data muss map[string]any sein", "tpl", name)
		return
	}
	if g, err := s.svc.GetGlobalSettings(r.Context()); err == nil {
		dataMap["Lang"] = i18n.Normalize(g.Language)
	} else {
		dataMap["Lang"] = "de"
	}
	var buf bytes.Buffer
	if err := rootweb.Tmpl.ExecuteTemplate(&buf, name, dataMap); err != nil {
		s.log.Error("render", "tpl", name, "err", err)
		return
	}
	dataMap["Body"] = template.HTML(buf.String())
	if err := rootweb.Tmpl.ExecuteTemplate(w, "layout", dataMap); err != nil {
		s.log.Error("render layout", "tpl", name, "err", err)
	}
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, to string) {
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// refresh signals htmx to reload the page after a successful mutation.
func refresh(w http.ResponseWriter) {
	w.Header().Set("Hx-Refresh", "true")
	w.WriteHeader(http.StatusOK)
}

// --- filters ---

type boardFilters struct {
	Owner    string
	Label    string
	Module   string
	Priority string
	Status   string
	Text     string
}

func filtersFromQuery(q url.Values) service.TaskFilter {
	f := service.TaskFilter{
		Owner:    strings.TrimSpace(q.Get("owner")),
		Label:    strings.TrimSpace(q.Get("label")),
		Module:   strings.TrimSpace(q.Get("module")),
		Priority: strings.TrimSpace(q.Get("priority")),
		Status:   strings.TrimSpace(q.Get("status")),
		Text:     strings.TrimSpace(q.Get("text")),
	}
	if d := strings.TrimSpace(q.Get("due_before")); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			f.DueBefore = &t
		}
	}
	if d := strings.TrimSpace(q.Get("due_after")); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			f.DueAfter = &t
		}
	}
	if q.Get("overdue") == "1" {
		f.Overdue = true
	}
	f.DueRange = q.Get("due")
	return f
}

func queryFromFilters(f service.TaskFilter) string {
	v := url.Values{}
	set := func(k, val string) {
		if val != "" {
			v.Set(k, val)
		}
	}
	set("owner", f.Owner)
	set("label", f.Label)
	set("module", f.Module)
	set("priority", f.Priority)
	set("status", f.Status)
	set("text", f.Text)
	if f.Overdue {
		v.Set("overdue", "1")
	}
	set("due", f.DueRange)
	if f.DueBefore != nil {
		set("due_before", service.FormatDue(*f.DueBefore))
	}
	if f.DueAfter != nil {
		set("due_after", service.FormatDue(*f.DueAfter))
	}
	return v.Encode()
}

func anyFilter(f service.TaskFilter) bool {
	return f.Owner != "" || f.Label != "" || f.Module != "" || f.Priority != "" || f.Status != "" || f.Text != "" || f.Overdue || f.DueRange != "" || f.DueBefore != nil || f.DueAfter != nil
}

// --- dashboard ---

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	sort := r.URL.Query().Get("sort")
	if sort == "" {
		sort = "created"
	}
	archivedMode := r.URL.Query().Get("archived")
	if archivedMode != "archived" && archivedMode != "all" {
		archivedMode = ""
	}
	projects, err := s.svc.ListProjects(r.Context(), sort, archivedMode)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, r, "dashboard.html", map[string]any{
		"Title":        "Dashboard",
		"Projects":     projects,
		"Sort":         sort,
		"ArchivedMode": archivedMode,
		"ContentTpl":   "content-dash",
	})
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("name")
	desc := r.FormValue("description")
	// optional: Markdown-Datei importiert Projekt + Tasks
	if f, _, err := r.FormFile("markdown_file"); err == nil {
		defer f.Close()
		buf, rerr := io.ReadAll(f)
		if rerr != nil {
			http.Error(w, rerr.Error(), http.StatusBadRequest)
			return
		}
		md := string(buf)
		// Gemeinsamer Parser: H1 + Beschreibung (alles bis zum ersten H2)
		h1Name, h1Desc := service.ParseMarkdownHeader(md)
		if desc == "" {
			desc = h1Desc
		}
		overwrite := r.FormValue("overwrite") == "1"
		if overwrite {
			// Übersteuerung gewählt: Formular ignorieren, Datei entscheidet
			name, desc = h1Name, h1Desc
		} else if name == "" {
			name = h1Name
		}
		if name == "" {
			name = "Import"
		}
		// overwrite=1: bestehendes Projekt (gleicher Key aus H1/Name)
		// nimmt den Import an; sonst wird bei Kollision umbenannt (neuer Key).
		var p *service.Project
		if overwrite {
			// bestehendes Projekt über abgeleiteten Key ODER gleichen Namen finden
			all, aerr := s.svc.ListProjects(r.Context(), "created", "all")
			if aerr == nil {
				want := service.DeriveKey(name)
				for i := range all {
					if all[i].Key == want || strings.EqualFold(all[i].Name, name) {
						p = &all[i]
						break
					}
				}
			}
			if p == nil {
				if b, berr := s.svc.GetBoard(r.Context(), name); berr == nil {
					p = &b.Project
				}
			}
		}
		if p == nil {
			np, cerr := s.svc.CreateProject(r.Context(), name, desc)
			if cerr != nil {
				http.Error(w, cerr.Error(), statusFor(cerr))
				return
			}
			p = np
		}
		if _, ierr := s.svc.ImportMarkdown(r.Context(), p.Key, md); ierr != nil {
			http.Error(w, ierr.Error(), statusFor(ierr))
			return
		}
		// Ohne Übersteuerung: Formular-Werte übersteuern H1/Beschreibung
		if !overwrite && (name != "" || desc != "") {
			if _, uerr := s.svc.UpdateProject(r.Context(), p.Key, name, desc, name != "", desc != ""); uerr != nil {
				http.Error(w, uerr.Error(), statusFor(uerr))
				return
			}
		}
		to := "/projects/" + strconv.FormatInt(p.ID, 10)
		if r.Header.Get("HX-Request") != "" {
			// htmx folgt 303 intern und bleibt auf der Seite: HX-Redirect
			// sagt ihm, doch zum neuen Board zu navigieren.
			w.Header().Set("HX-Redirect", to)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	if name == "" {
		projects, perr := s.svc.ListProjects(r.Context(), "created", "")
		if perr != nil {
			http.Error(w, perr.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Hx-Refresh", "true")
		s.renderFormError(w, r, "dashboard.html", fmt.Errorf("%s", i18n.T(s.lang(r), "dialog.needNameOrFile")), map[string]any{
			"Title":     "Dashboard",
			"Projects":  projects,
			"Sort":      "created",
			"FormError": i18n.T(s.lang(r), "dialog.needNameOrFile"),
			"FormName":  name,
			"FormDesc":  desc,
		})
		return
	}
	if _, err := s.svc.CreateProject(r.Context(), name, desc); err != nil {
		s.renderFormError(w, r, "dashboard.html", err, map[string]any{
			"Title":     "Dashboard",
			"FormError": err.Error(),
			"FormName":  name,
			"FormDesc":  desc,
		})
		return
	}
	refresh(w)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteProject(r.Context(), r.PathValue("id")); err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	// Nach dem Löschen zurück zum Dashboard
	w.Header().Set("Hx-Location", "/")
	w.WriteHeader(http.StatusOK)
}

func statusFor(err error) int {
	if errors.Is(err, service.ErrNotFound) {
		return http.StatusNotFound
	}
	var ve *service.ValidationError
	if errors.As(err, &ve) {
		return http.StatusUnprocessableEntity
	}
	return http.StatusBadRequest
}

// renderFormError renders a template with HTTP status and an error banner.
func (s *Server) renderFormError(w http.ResponseWriter, r *http.Request, tpl string, err error, data map[string]any) {
	w.WriteHeader(statusFor(err))
	s.render(w, r, tpl, data)
}

// --- board ---

func (s *Server) board(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	f := filtersFromQuery(r.URL.Query())
	b, err := s.svc.GetBoard(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	owners, err := s.svc.GlobalOwnerUnion(r.Context(), b.Project.ID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	tasks := service.FilterTasks(b.Tasks, f)
	laneCounts := map[int64]int{}
	for _, t := range tasks {
		laneCounts[t.LaneID]++
	}
	data := map[string]any{
		"LaneCounts": laneCounts,
		"Title":      b.Project.Name,
		"Board":      b,
		"Tasks":      tasks,
		"Filters":    f,
		"FilterQ":    queryFromFilters(f),
		"HasFilter":  anyFilter(f),
		"Owners":     owners,
		"EditTask":   (*service.Task)(nil),
	}
	s.render(w, r, "board.html", data)
}

// boardState liefert den Board-Inhalt als JSON für gezielte Karten-Updates
// (Live-Updates ohne Vollreload). Respektiert dieselben Filter wie das Board.
func (s *Server) boardState(w http.ResponseWriter, r *http.Request) {
	f := filtersFromQuery(r.URL.Query())
	b, err := s.svc.GetBoard(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	tasks := service.FilterTasks(b.Tasks, f)
	laneCounts := map[int64]int{}
	for _, t := range tasks {
		laneCounts[t.LaneID]++
	}
	type card struct {
		ID            int64  `json:"id"`
		Key           string `json:"key"`
		LaneID        int64  `json:"lane_id"`
		Position      int    `json:"position"`
		Description   string `json:"description"`
		Result        string `json:"result"`
		Owner         string `json:"owner"`
		LabelID       *int64 `json:"label_id"`
		LabelName     string `json:"label_name"`
		LabelColor    string `json:"label_color"`
		ModuleID      *int64 `json:"module_id"`
		ModuleName    string `json:"module_name"`
		PriorityID    *int64 `json:"priority_id"`
		PriorityName  string `json:"priority_name"`
		PriorityColor string `json:"priority_color"`
		Due           string `json:"due"`
		Overdue       bool   `json:"overdue"`
	}
	out := make([]card, 0, len(tasks))
	for _, t := range tasks {
		c := card{
			ID: t.ID, Key: t.Key, LaneID: t.LaneID, Position: t.Position,
			Description: t.Description, Result: t.Result, Owner: t.Owner,
			LabelID: t.LabelID, LabelName: t.LabelName, LabelColor: t.LabelColor,
			ModuleID: t.ModuleID, ModuleName: t.ModuleName,
			PriorityID: t.PriorityID, PriorityName: t.PriorityName, PriorityColor: t.PriorityColor,
			Overdue: t.Overdue,
		}
		if t.DueDate != nil {
			c.Due = service.FormatDue(*t.DueDate)
		}
		out = append(out, c)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"project":     b.Project.ID,
		"tasks":       out,
		"lane_counts": laneCounts,
	})
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	form := r.FormValue
	var due *time.Time
	if d := strings.TrimSpace(form("due_date")); d != "" {
		t, err := time.ParseInLocation("2006-01-02", d, time.Local)
		if err != nil {
			t = time.Now()
		} else {
			due = &t
		}
	}
	labelID := parseInt64(form("label_id"))
	moduleID := parseInt64(form("module_id"))
	priorityID := parseInt64(form("priority_id"))
	laneID := parseInt64(form("lane_id"))
	task, err := s.svc.CreateTask(r.Context(), pid, form("description"), form("result"), form("owner"), labelID, moduleID, priorityID, due, fmt.Sprintf("%d", laneID))
	if err != nil {
		b, berr := s.svc.GetBoard(r.Context(), pid)
		if berr != nil || b == nil {
			http.Error(w, "Projekt nicht gefunden: "+err.Error(), http.StatusNotFound)
			return
		}
		s.renderModal(w, r, b, taskFormData{
			ProjectID: b.Project.ID, LaneID: laneID, TaskID: 0,
			Description: form("description"), Result: form("result"), Owner: form("owner"),
			LabelID: labelID, ModuleID: moduleID, PriorityID: priorityID, DueDate: form("due_date"),
		}, err)
		return
	}
	_ = task
	refresh(w)
}

type taskFormData struct {
	ProjectID   int64
	LaneID      int64
	TaskID      int64
	Description string
	Result      string
	Owner       string
	LabelID     int64
	ModuleID    int64
	PriorityID  int64
	DueDate     string
}

func (s *Server) newTask(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	b, err := s.svc.GetBoard(r.Context(), pid)
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	laneID := parseInt64(r.URL.Query().Get("lane"))
	if laneID == 0 && len(b.Lanes) > 0 {
		laneID = b.Lanes[0].ID
	}
	s.renderModal(w, r, b, taskFormData{ProjectID: b.Project.ID, LaneID: laneID}, nil)
}

func (s *Server) editTask(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	b, err := s.svc.GetBoard(r.Context(), pid)
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	t, err := s.svc.GetTask(r.Context(), r.PathValue("task"))
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	fd := taskFormData{
		ProjectID: b.Project.ID, LaneID: t.LaneID, TaskID: t.ID,
		Description: t.Description, Result: t.Result, Owner: t.Owner,
		DueDate: dateStr(t.DueDate),
	}
	if t.LabelID != nil {
		fd.LabelID = *t.LabelID
	}
	if t.ModuleID != nil {
		fd.ModuleID = *t.ModuleID
	}
	if t.PriorityID != nil {
		fd.PriorityID = *t.PriorityID
	}
	s.renderModal(w, r, b, fd, nil)
}

func dateStr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return service.FormatDue(*t)
}

func (s *Server) updateTask(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	ref := r.PathValue("task")
	form := r.FormValue
	u := service.TaskUpdate{}
	if d := strings.TrimSpace(form("description")); true {
		u.Description = &d
	}
	if res := strings.TrimSpace(form("result")); true {
		u.Result = &res
	}
	owner := strings.TrimSpace(form("owner"))
	u.Owner = &owner
	u.LabelID = ptr(parseInt64(form("label_id")))
	u.ModuleID = ptr(parseInt64(form("module_id")))
	u.PriorityID = ptr(parseInt64(form("priority_id")))
	if d := strings.TrimSpace(form("due_date")); d != "" {
		if t, err := time.ParseInLocation("2006-01-02", d, time.Local); err == nil {
			u.DueDate = &t
		}
	} else {
		u.ClearDueDate = true
	}
	laneID := parseInt64(form("lane_id"))
	if laneID != 0 {
		u.LaneID = &laneID
	}
	_, err := s.svc.UpdateTask(r.Context(), ref, u)
	if err != nil {
		b, berr := s.svc.GetBoard(r.Context(), pid)
		if berr != nil || b == nil {
			http.Error(w, "Projekt nicht gefunden: "+err.Error(), http.StatusNotFound)
			return
		}
		taskID := parseInt64(ref)
		s.renderModal(w, r, b, taskFormData{
			ProjectID: b.Project.ID, LaneID: laneID, TaskID: taskID,
			Description: form("description"), Result: form("result"), Owner: form("owner"),
			LabelID: parseInt64(form("label_id")), ModuleID: parseInt64(form("module_id")),
			PriorityID: parseInt64(form("priority_id")), DueDate: form("due_date"),
		}, err)
		return
	}
	refresh(w)
}

func ptr[T any](v T) *T { return &v }

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

func (s *Server) deleteTask(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteTask(r.Context(), r.PathValue("task")); err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	refresh(w)
}

// moveTask handles drag & drop: JSON {lane_id, ids:[visible task ids in order]}.
func (s *Server) moveTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LaneID int64   `json:"lane_id"`
		IDs    []int64 `json:"ids"`
		TaskID int64   `json:"task_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Ungültige JSON-Daten", http.StatusBadRequest)
		return
	}
	if body.TaskID == 0 {
		http.Error(w, "task_id fehlt", http.StatusBadRequest)
		return
	}
	ref := strconv.FormatInt(body.TaskID, 10)
	laneRef := strconv.FormatInt(body.LaneID, 10)
	if _, err := s.svc.MoveTask(r.Context(), ref, laneRef, 0, body.IDs); err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	(json.NewEncoder(w)).Encode(map[string]any{"ok": true})
}

// renderModal renders the task dialog partial (into #modal-slot).
func (s *Server) renderModal(w http.ResponseWriter, r *http.Request, b *service.Board, fd taskFormData, verr error) {
	errMsg := ""
	if verr != nil {
		errMsg = verr.Error()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	owners, _ := s.svc.ProjectOwners(r.Context(), b.Project.ID)
	// Den aktuellen Owner immer anbieten, auch wenn er nicht in der
	// Projekt-Owner-Liste steht — sonst leert Speichern das Feld.
	if fd.Owner != "" {
		found := false
		for _, o := range owners {
			if o == fd.Owner {
				found = true
				break
			}
		}
		if !found {
			owners = append([]string{fd.Owner}, owners...)
		}
	}
	lang := "de"
	if g, err := s.svc.GetGlobalSettings(r.Context()); err == nil {
		lang = i18n.Normalize(g.Language)
	}
	data := map[string]any{
		"Board":    b,
		"FormData": fd,
		"FormErr":  errMsg,
		"Owners":   owners,
		"Lang":     lang,
	}
	if err := rootweb.Tmpl.ExecuteTemplate(w, "task_modal.html", data); err != nil {
		s.log.Error("render modal", "err", err)
	}
}

// --- settings ---

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := s.svc.GetBoard(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	g, _ := s.svc.GetGlobalSettings(r.Context())
	po, _ := s.svc.ProjectOwners(r.Context(), b.Project.ID)
	poMap := map[string]bool{}
	for _, o := range po {
		poMap[o] = true
	}
	s.render(w, r, "settings.html", map[string]any{
		"Title":           "Einstellungen – " + b.Project.Name,
		"Board":           b,
		"ContentTpl":      "content-settings",
		"GlobalOwners":    g.Owners,
		"ProjectOwnerMap": poMap,
	})
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	form := r.FormValue
	section := form("section")
	switch section {
	case "project":
		if _, err := s.svc.UpdateProject(r.Context(), pid, form("name"), form("description"), true, true); err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
	case "owners":
		owners := r.Form["owner"]
		if form("action") == "add_one" && form("name") == "" {
			// "-" gewählt: nichts tun, Liste bleibt
			w.Header().Set("Hx-Refresh", "true")
			w.WriteHeader(http.StatusOK)
			return
		}
		if form("action") == "add_one" && form("name") != "" {
			cur, oerr := s.svc.ProjectOwners(r.Context(), parseInt64(pid))
			if oerr != nil {
				http.Error(w, oerr.Error(), statusFor(oerr))
				return
			}
			cur = append(cur, form("name"))
			owners = cur
		}
		if form("action") == "delete" && form("name") != "" {
			filtered := owners[:0:0]
			for _, o := range owners {
				if o != form("name") {
					filtered = append(filtered, o)
				}
			}
			owners = filtered
			if re := form("reassign_to"); re != "" {
				if err := s.svc.ReassignOwner(r.Context(), form("name"), re, pid); err != nil {
					http.Error(w, err.Error(), statusFor(err))
					return
				}
			}
		}
		if err := s.svc.SetProjectOwners(r.Context(), parseInt64(pid), owners); err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
	case "lane":
		op, err := metaOpFromForm(form)
		if err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
		if _, err := s.svc.ConfigureMetadata(r.Context(), pid, op); err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
	case "label", "module", "priority":
		op, err := metaOpFromForm(form)
		if err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
		if _, err := s.svc.ConfigureMetadata(r.Context(), pid, op); err != nil {
			http.Error(w, err.Error(), statusFor(err))
			return
		}
	default:
		http.Error(w, "Unbekannter Bereich", http.StatusBadRequest)
		return
	}
	refresh(w)
}

func metaOpFromForm(form func(string) string) (service.MetaOp, error) {
	kindStr := form("kind")
	kind := service.MetaKind(kindStr)
	switch kind {
	case service.KindLane, service.KindLabel, service.KindModule, service.KindPriority:
	default:
		return service.MetaOp{}, fmt.Errorf("Unbekannter Typ %q", kindStr)
	}
	action := service.MetaAction(form("action"))
	switch action {
	case service.ActionAdd, service.ActionUpdate, service.ActionDelete, service.ActionReorder:
	default:
		return service.MetaOp{}, fmt.Errorf("Unbekannte Aktion %q", action)
	}
	// Lane-Löschung liefert das Ziel-Lane-ID im Feld "target", Reorder die
	// Zielposition in "position".
	moveTo := form("position")
	if action == service.ActionDelete {
		if t := form("target"); t != "" {
			moveTo = t
		}
	}
	op := service.MetaOp{
		Kind:     kind,
		Action:   action,
		ID:       parseInt64(form("id")),
		Name:     form("name"),
		Color:    form("color"),
		MoveToID: int(parseInt64(moveTo)),
	}
	if form("is_done") == "1" {
		v := true
		op.IsDone = &v
	} else if kind == service.KindLane && (action == service.ActionAdd || action == service.ActionUpdate) {
		v := false
		op.IsDone = &v
	}
	return op, nil
}

// --- globale Einstellungen ---

func (s *Server) globalSettings(w http.ResponseWriter, r *http.Request) {
	g, err := s.svc.GetGlobalSettings(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, r, "global_settings.html", map[string]any{
		"Title":      "Globale Einstellungen",
		"Global":     g,
		"ContentTpl": "content-global",
	})
}

// Notify fires the change callback for every connected SSE client.
func (s *Server) Notify() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- struct{}{}:
		default: // Client hinkt hinterher → überspringen
		}
	}
}

// events is the SSE endpoint: every mutation (web or MCP) pushes a
// "data: refresh" event so clients update their board immediately.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming nicht unterstützt", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.clients[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, ch)
		s.mu.Unlock()
	}()
	// Write-Deadline des Servers aufheben, damit die SSE-Verbindung nicht
	// nach WriteTimeout (60s) getötet wird.
	if rc := http.NewResponseController(w); rc != nil {
		_ = rc.SetWriteDeadline(time.Time{})
	}
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ch:
			fmt.Fprint(w, "data: refresh\n\n")
			flusher.Flush()
		case <-heartbeat.C:
			fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) updateGlobalSettings(w http.ResponseWriter, r *http.Request) {
	form := r.FormValue
	g, err := s.svc.GetGlobalSettings(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	section := form("section")
	switch section {
	case "owners", "labels", "modules", "priorities", "language":
	default:
		http.Error(w, "Unbekannter Bereich", http.StatusBadRequest)
		return
	}
	isDone := form("is_done") == "1"
	if section == "owners" && form("action") == "delete" && form("name") != "" && form("reassign_to") != "" {
		if rerr := s.svc.ReassignOwner(r.Context(), form("name"), form("reassign_to"), ""); rerr != nil {
			http.Error(w, rerr.Error(), statusFor(rerr))
			return
		}
	}
	g, gerr := service.MutateGlobal(g, section, form("action"), form("name"), form("color"), isDone)
	if gerr != nil {
		s.renderFormError(w, r, "global_settings.html", gerr, map[string]any{"Global": g, "Lang": g.Language})
		return
	}
	if err := s.svc.SetGlobalSettings(r.Context(), g); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	refresh(w)
}

// archiveProject archived/unarchives a project.
func (s *Server) archiveProject(w http.ResponseWriter, r *http.Request) {
	archived := r.FormValue("archived") == "1"
	if err := s.svc.ArchiveProject(r.Context(), r.PathValue("id"), archived); err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	refresh(w)
}

// exportProject liefert das Projekt als Markdown-Download (text/markdown).
func (s *Server) exportProject(w http.ResponseWriter, r *http.Request) {
	b, err := s.svc.GetBoard(r.Context(), r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), statusFor(err))
		return
	}
	md, err := s.svc.ExportMarkdown(r.Context(), b.Project.Key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%s.md", b.Project.Key))
	fmt.Fprint(w, md)
}

// lang liefert die UI-Sprache für Fehlermeldungen im Handler-Kontext.
func (s *Server) lang(r *http.Request) string {
	g, err := s.svc.GetGlobalSettings(r.Context())
	if err != nil {
		return "de"
	}
	return i18n.Normalize(g.Language)
}
