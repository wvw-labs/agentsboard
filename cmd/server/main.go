// Command server startet die Kanban-WebApp (HTTP + /mcp) oder den
// MCP-Server auf stdio (--mcp).
package main

import (
	"agentsboard/internal/seed"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	// Alpine ohne tzdata-Paket kann TZ sonst nicht auflösen.
	_ "time/tzdata"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"agentsboard/internal/db"
	appmcp "agentsboard/internal/mcp"
	"agentsboard/internal/service"
	"agentsboard/internal/web"
)

func main() {
	var (
		mcpMode      = flag.Bool("mcp", false, "MCP-Server auf stdio betreiben (nur Protokoll auf stdout)")
		addr         = flag.String("addr", "0.0.0.0:8080", "Listen-Adresse des Webservers")
		dbPath       = flag.String("db", "", "SQLite-Datei (Default: $AGENTSBOARD_DB oder ./data/agentsboard.db)")
		seedDemo     = flag.Bool("seed", false, "Demo-Daten anlegen, wenn die DB leer ist (auch via AGENTSBOARD_SEED=1)")
		allowedHosts = flag.String("allowed-hosts", "", "Zusätzliche erlaubte Host-Header (Kommaliste, z.B. board.example.com); immer erlaubt: localhost und alle IP-Literale (LAN/Docker)")
	)
	flag.Parse()

	// Logs immer auf stderr, damit stdio-MCP ungestört funktioniert.
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if *dbPath == "" {
		*dbPath = os.Getenv("AGENTSBOARD_DB")
	}
	if *dbPath == "" {
		*dbPath = "./data/agentsboard.db"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	d, err := db.Open(ctx, *dbPath)
	if err != nil {
		log.Error("db öffnen fehlgeschlagen", "err", err)
		os.Exit(1)
	}
	defer d.Close()
	svc := service.New(d)
	if err := svc.NormalizeLanes(ctx); err != nil {
		log.Error("lanes normalisieren fehlgeschlagen", "err", err)
		os.Exit(1)
	}
	if *seedDemo || os.Getenv("AGENTSBOARD_SEED") == "1" {
		n, err := svc.CountProjects(ctx)
		if err != nil {
			log.Error("count projects", "err", err)
			os.Exit(1)
		}
		if n == 0 {
			if err := seed.Run(ctx, svc); err != nil {
				log.Error("seed", "err", err)
				os.Exit(1)
			}
		}
	}

	if *mcpMode {
		server := appmcp.NewServer(svc, "")
		log.Info("mcp stdio", "db", *dbPath)
		if err := server.Run(ctx, &sdk.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
			log.Error("mcp", "err", err)
			os.Exit(1)
		}
		return
	}

	mcpHandler := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		// ?agent=<name>: Agent-Toolset + Session-Bindung an diesen Owner.
		// Ohne Parameter: volles Orchestrator-Toolset.
		return appmcp.NewServer(svc, r.URL.Query().Get("agent"))
	}, nil)
	wsrv := web.New(svc, log, mcpHandler)
	if *allowedHosts != "" {
		var hosts []string
		for _, h := range strings.Split(*allowedHosts, ",") {
			if h = strings.TrimSpace(h); h != "" {
				hosts = append(hosts, h)
			}
		}
		wsrv.SetAllowedHosts(hosts)
	}
	// Jede Mutation (Web oder MCP) stößt ein SSE-Event an → Board aktualisiert sich live.
	svc.SetChangeNotifier(wsrv.Notify)
	srv := &http.Server{
		Addr:              *addr,
		Handler:           wsrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("shutdown", "err", err)
		}
	}()

	log.Info("agentsboard", "addr", "http://"+*addr, "db", *dbPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server", "err", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "beendet.")
}
