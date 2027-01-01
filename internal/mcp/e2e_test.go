package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"agentsboard/internal/db"
	"agentsboard/internal/service"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func newE2ESvc(t *testing.T) (*service.Service, context.Context) {
	t.Helper()
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return service.New(d), t.Context()
}

// Echte HTTP-Tool-Calls über Streamable HTTP (rohe JSON-RPC-POSTs).
func TestMCPE2EHTTP(t *testing.T) {
	svc, _ := newE2ESvc(t)
	handler := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		return NewServer(svc, "")
	}, nil)
	srv := httptest.NewServer(handler)
	defer srv.Close()
	url := srv.URL + "/mcp"

	var sessionID string
	post := func(body map[string]any) map[string]any {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", url, strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
			sessionID = sid
		}
		// Antwort ist JSON oder SSE; JSON-Zeile mit "data:" extrahieren.
		var out map[string]any
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "data:") {
				line = strings.TrimPrefix(line, "data:")
			}
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) == nil && m["jsonrpc"] != nil {
				out = m
				break
			}
		}
		return out
	}

	r := post(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "e2e", "version": "1"}}})
	if r["result"] == nil {
		t.Fatalf("initialize: %v", r)
	}
	r = post(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	resMap, _ := r["result"].(map[string]any)
	if resMap == nil {
		t.Fatalf("tools/list: %v", r)
	}
	tools, _ := resMap["tools"].([]any)
	if len(tools) < 21 {
		t.Fatalf("nur %d Tools", len(tools))
	}
	r = post(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "create_project", "arguments": map[string]any{"name": "E2E Projekt"}}})
	if r["result"] == nil {
		t.Fatalf("create_project: %v", r)
	}
	r = post(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "create_task", "arguments": map[string]any{"project": "E2E", "description": "E2E Task", "owner": "mira"}}})
	if r["result"] == nil {
		t.Fatalf("create_task: %v", r)
	}
	r = post(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": map[string]any{"name": "list_projects", "arguments": map[string]any{}}})
	if r["result"] == nil {
		t.Fatalf("list_projects: %v", r)
	}
}

// Echte Tool-Calls über stdio (Binary mit --mcp, Zeilen-JSON-RPC).
func TestMCPE2EStdio(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "server")
	out, err := exec.Command("go", "build", "-o", bin, "../../cmd/server").CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	dbPath := filepath.Join(t.TempDir(), "stdio.db")
	cmd := exec.Command(bin, "--mcp", "--db", dbPath)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); cmd.Wait() }()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	send := func(v any) {
		b, _ := json.Marshal(v)
		stdin.Write(append(b, '\n'))
	}
	recv := func() map[string]any {
		if !sc.Scan() {
			t.Fatal("keine Antwort")
		}
		var m map[string]any
		json.Unmarshal(sc.Bytes(), &m)
		return m
	}

	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "e2e", "version": "1"}}})
	r := recv()
	if r["result"] == nil {
		t.Fatalf("initialize: %v", r)
	}
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	r = recv()
	resMap, _ := r["result"].(map[string]any)
	if resMap == nil {
		t.Fatalf("tools/list: %v", r)
	}
	tools, _ := resMap["tools"].([]any)
	if len(tools) < 21 {
		t.Fatalf("nur %d Tools", len(tools))
	}
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "create_project", "arguments": map[string]any{"name": "Stdio Projekt"}}})
	r = recv()
	if r["result"] == nil {
		t.Fatalf("create_project: %v", r)
	}
	if !strings.Contains(mustJSON(t, r["result"]), "Stdio") && mustJSON(t, r["result"]) == "" {
		t.Logf("result: %s", mustJSON(t, r["result"]))
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, _ := json.Marshal(v)
	return string(b)
}
