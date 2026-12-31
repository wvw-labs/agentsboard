package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agentsboard/internal/db"
)

// GlobalSettings are the app-wide defaults and the global owner list.
type GlobalSettings struct {
	Language   string           `json:"language"` // UI-Sprache: "de" oder "en"
	Lanes      []GlobalLane     `json:"lanes"`
	Labels     []GlobalLabel    `json:"labels"`
	Modules    []string         `json:"modules"`
	Priorities []GlobalPriority `json:"priorities"`
	Owners     []string         `json:"owners"`
}

type GlobalLane struct {
	Name   string `json:"name"`
	IsDone bool   `json:"is_done"`
}

type GlobalLabel struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type GlobalPriority struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// DefaultGlobalSettings are the built-in defaults when nothing was saved yet.
func DefaultGlobalSettings() GlobalSettings {
	g := GlobalSettings{
		Owners:   []string{"alice", "bob", "carol", "mira", "bonsai", "james", "picasso"},
		Language: "de",
	}
	for i, l := range g.Lanes {
		if l.Name == "In Bearbeitung" {
			g.Lanes[i].Name = "In Arbeit"
		}
	}
	for _, l := range defaultLanes {
		g.Lanes = append(g.Lanes, GlobalLane{Name: l.name, IsDone: l.isDone})
	}
	for _, l := range defaultLabels {
		g.Labels = append(g.Labels, GlobalLabel{Name: l.Name, Color: l.Color})
	}
	g.Modules = append(g.Modules, defaultModules...)
	for _, p := range defaultPriorities {
		g.Priorities = append(g.Priorities, GlobalPriority{Name: p.name, Color: p.color})
	}
	return g
}

// GetGlobalSettings reads the global settings; falls back to defaults.
func (s *Service) GetGlobalSettings(ctx context.Context) (GlobalSettings, error) {
	return getGlobalTx(ctx, s.db.SQLDB())
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getGlobalTx(ctx context.Context, q queryRower) (GlobalSettings, error) {
	var raw sql.NullString
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'global'`).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return GlobalSettings{}, err
	}
	if !raw.Valid || raw.String == "" {
		return DefaultGlobalSettings(), nil
	}
	var g GlobalSettings
	if err := json.Unmarshal([]byte(raw.String), &g); err != nil {
		return GlobalSettings{}, fmt.Errorf("globale Einstellungen beschädigt: %w", err)
	}
	if g.Language == "" {
		g.Language = "de"
	}
	// Immer verfügbare Owner sicherstellen (auch bei gespeicherten Settings).
	for _, o := range []string{"mira", "bonsai", "james", "picasso"} {
		if !containsStr(g.Owners, o) {
			g.Owners = append(g.Owners, o)
		}
	}
	return g, nil
}

// SetGlobalSettings stores the global settings as JSON.
func (s *Service) SetGlobalSettings(ctx context.Context, g GlobalSettings) error {
	b, err := json.Marshal(g)
	if err != nil {
		return err
	}
	err = s.txNotify(ctx, func(tx db.TxIface) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES ('global', ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(b))
		return err
	})
	if err == nil {
		s.notify()
	}
	return err
}

// GlobalOwnerUnion returns the global owners plus the project's task owners,
// deduplicated, for dropdowns and datalists.
func (s *Service) GlobalOwnerUnion(ctx context.Context, projectID int64) ([]string, error) {
	g, err := s.GetGlobalSettings(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, o := range g.Owners {
		o = strings.TrimSpace(o)
		if o != "" && !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	proj, err := s.TaskOwners(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for _, o := range proj {
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	return out, nil
}

// mutateGlobal applies an add/delete operation to one list of the global settings.
func MutateGlobal(g GlobalSettings, section, action, name, color string, isDone bool) (GlobalSettings, error) {
	switch section {
	case "language":
		switch strings.TrimSpace(name) {
		case "de", "en":
			g.Language = strings.TrimSpace(name)
		}
	case "owners":
		if action == string(ActionDelete) {
			g.Owners = removeStr(g.Owners, name)
		} else if strings.TrimSpace(name) != "" && !containsStr(g.Owners, name) {
			if err := ValidateOwner(strings.TrimSpace(name)); err != nil {
				return g, err
			}
			g.Owners = append(g.Owners, strings.TrimSpace(name))
		}
	case "lanes":
		if action == string(ActionDelete) {
			g.Lanes = removeFunc(g.Lanes, name, func(l GlobalLane) string { return l.Name })
		} else if strings.TrimSpace(name) != "" {
			g.Lanes = append(g.Lanes, GlobalLane{Name: strings.TrimSpace(name), IsDone: isDone})
		}
	case "labels":
		if action != string(ActionDelete) {
			if err := validateMetaName(strings.TrimSpace(name)); err != nil {
				return g, err
			}
		}
		if action == string(ActionDelete) {
			g.Labels = removeFunc(g.Labels, name, func(l GlobalLabel) string { return l.Name })
		} else if strings.TrimSpace(name) != "" {
			c := color
			if c == "" {
				c = "#888888"
			}
			g.Labels = append(g.Labels, GlobalLabel{Name: strings.TrimSpace(name), Color: c})
		}
	case "modules":
		if action != string(ActionDelete) {
			if err := validateMetaName(strings.TrimSpace(name)); err != nil {
				return g, err
			}
		}
		if action == string(ActionDelete) {
			g.Modules = removeStr(g.Modules, name)
		} else if strings.TrimSpace(name) != "" && !containsStr(g.Modules, name) {
			g.Modules = append(g.Modules, strings.TrimSpace(name))
		}
	case "priorities":
		if action != string(ActionDelete) {
			if err := validateMetaName(strings.TrimSpace(name)); err != nil {
				return g, err
			}
		}
		if action == string(ActionDelete) {
			g.Priorities = removeFunc(g.Priorities, name, func(p GlobalPriority) string { return p.Name })
		} else if strings.TrimSpace(name) != "" {
			c := color
			if c == "" {
				c = "#888888"
			}
			g.Priorities = append(g.Priorities, GlobalPriority{Name: strings.TrimSpace(name), Color: c})
		}
	}
	return g, nil
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func removeStr(list []string, s string) []string {
	var out []string
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

func removeFunc[T any](list []T, s string, key func(T) string) []T {
	var out []T
	for _, x := range list {
		if key(x) != s {
			out = append(out, x)
		}
	}
	return out
}
