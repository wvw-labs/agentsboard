package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"agentsboard/internal/db"
)

// MetaKind identifies one of the four metadata entity types.
type MetaKind string

const (
	KindLane     MetaKind = "lane"
	KindLabel    MetaKind = "label"
	KindModule   MetaKind = "module"
	KindPriority MetaKind = "priority"
)

// MetaAction is what to do with the entity.
type MetaAction string

const (
	ActionAdd     MetaAction = "add"
	ActionUpdate  MetaAction = "update"
	ActionDelete  MetaAction = "delete"
	ActionReorder MetaAction = "reorder"
)

// MetaOp describes one metadata operation.
type MetaOp struct {
	Kind     MetaKind
	Action   MetaAction
	ID       int64  // required for update/delete/reorder
	Name     string // for add/update
	Color    string // for label/priority add/update; empty keeps/default
	IsDone   *bool  // lane only, on add/update
	MoveToID int    // lane delete: target lane id; reorder: target position (0-based)
}

// ConfigureMetadata applies a metadata operation and returns the fresh board.
func (s *Service) ConfigureMetadata(ctx context.Context, projectRef string, op MetaOp) (*Board, error) {
	var board *Board
	err := s.txNotify(ctx, func(tx db.TxIface) error {
		p, err := findProject(ctx, tx, projectRef)
		if err != nil {
			return err
		}
		switch op.Kind {
		case KindLane:
			err = metaLane(ctx, tx, p.ID, op)
		case KindLabel:
			err = metaLabel(ctx, tx, p.ID, op)
		case KindModule:
			err = metaModule(ctx, tx, p.ID, op)
		case KindPriority:
			err = metaPriority(ctx, tx, p.ID, op)
		default:
			err = vErr("Unbekannter Typ %q (lane, label, module, priority).", op.Kind)
		}
		if err != nil {
			return err
		}
		board, err = s.boardTx(ctx, tx, p.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return board, nil
}

func (s *Service) boardTx(ctx context.Context, tx db.TxIface, projectID int64) (*Board, error) {
	p, err := loadProject(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	b := &Board{Project: *p}
	var qerr error
	if b.Lanes, qerr = queryLanes(ctx, tx, projectID); qerr != nil {
		return nil, qerr
	}
	if b.Labels, qerr = queryLabels(ctx, tx, projectID); qerr != nil {
		return nil, qerr
	}
	if b.Modules, qerr = queryModules(ctx, tx, projectID); qerr != nil {
		return nil, qerr
	}
	if b.Priorities, qerr = queryPriorities(ctx, tx, projectID); qerr != nil {
		return nil, qerr
	}
	if b.Tasks, qerr = queryTasks(ctx, tx, `WHERE t.project_id = ?`, projectID); qerr != nil {
		return nil, qerr
	}
	return b, nil
}

func metaEntityCount(ctx context.Context, tx db.TxIface, table string, projectID int64) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE project_id = ?`, table), projectID).Scan(&n)
	return n, err
}

func requireMetaName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrEmptyName
	}
	return validateMetaName(name)
}

func metaLane(ctx context.Context, tx db.TxIface, projectID int64, op MetaOp) error {
	// Lanes sind fix: Backlog + die 4 Workflow-Lanes. Keine Custom-Lanes.
	return vErr("Lanes sind fix: Backlog + Offen/In Arbeit/Review/Abgeschlossen. Custom-Lanes gibt es nicht.")
}

func renumberLanes(ctx context.Context, tx db.TxIface, projectID int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM lanes WHERE project_id = ? ORDER BY position, id`, projectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE lanes SET position = ? WHERE id = ?`, i, id); err != nil {
			return err
		}
	}
	return nil
}

func metaLabel(ctx context.Context, tx db.TxIface, projectID int64, op MetaOp) error {
	switch op.Action {
	case ActionAdd:
		if err := requireMetaName(op.Name); err != nil {
			return err
		}
		color := op.Color
		if color == "" {
			color = "#888888"
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO labels (project_id, name, color) VALUES (?, ?, ?)`,
			projectID, strings.TrimSpace(op.Name), color)
		return err
	case ActionUpdate:
		if err := requireMetaName(op.Name); err != nil {
			return err
		}
		l, err := metaRow(ctx, tx, "labels", op.ID, projectID)
		if err != nil {
			return err
		}
		color := op.Color
		if color == "" {
			color = "#888888"
		}
		_, err = tx.ExecContext(ctx, `UPDATE labels SET name = ?, color = ? WHERE id = ?`, strings.TrimSpace(op.Name), color, l)
		return err
	case ActionDelete:
		l, err := metaRow(ctx, tx, "labels", op.ID, projectID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM labels WHERE id = ?`, l)
		return err
	default:
		return vErr("Aktion %q für Label nicht unterstützt (add, update, delete).", op.Action)
	}
}

func metaModule(ctx context.Context, tx db.TxIface, projectID int64, op MetaOp) error {
	switch op.Action {
	case ActionAdd:
		if err := requireMetaName(op.Name); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO modules (project_id, name) VALUES (?, ?)`,
			projectID, strings.TrimSpace(op.Name))
		return err
	case ActionUpdate:
		if err := requireMetaName(op.Name); err != nil {
			return err
		}
		m, err := metaRow(ctx, tx, "modules", op.ID, projectID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE modules SET name = ? WHERE id = ?`, strings.TrimSpace(op.Name), m)
		return err
	case ActionDelete:
		m, err := metaRow(ctx, tx, "modules", op.ID, projectID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM modules WHERE id = ?`, m)
		return err
	default:
		return vErr("Aktion %q für Modul nicht unterstützt (add, update, delete).", op.Action)
	}
}

func metaPriority(ctx context.Context, tx db.TxIface, projectID int64, op MetaOp) error {
	switch op.Action {
	case ActionAdd:
		if err := requireMetaName(op.Name); err != nil {
			return err
		}
		color := op.Color
		if color == "" {
			color = "#888888"
		}
		n, err := metaEntityCount(ctx, tx, "priorities", projectID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO priorities (project_id, name, color, rank) VALUES (?, ?, ?, ?)`,
			projectID, strings.TrimSpace(op.Name), color, n)
		return err
	case ActionUpdate:
		if err := requireMetaName(op.Name); err != nil {
			return err
		}
		p, err := metaRow(ctx, tx, "priorities", op.ID, projectID)
		if err != nil {
			return err
		}
		color := op.Color
		if color == "" {
			color = "#888888"
		}
		_, err = tx.ExecContext(ctx, `UPDATE priorities SET name = ?, color = ? WHERE id = ?`, strings.TrimSpace(op.Name), color, p)
		return err
	case ActionDelete:
		p, err := metaRow(ctx, tx, "priorities", op.ID, projectID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM priorities WHERE id = ?`, p)
		return err
	case ActionReorder:
		p, err := metaRow(ctx, tx, "priorities", op.ID, projectID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM priorities WHERE project_id = ? ORDER BY rank, id`, projectID)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		var rest []int64
		for _, id := range ids {
			if id != p {
				rest = append(rest, id)
			}
		}
		pos := op.MoveToID
		if pos < 0 || pos > len(rest) {
			pos = len(rest)
		}
		out := append([]int64{}, rest[:pos]...)
		out = append(out, p)
		out = append(out, rest[pos:]...)
		for i, id := range out {
			if _, err := tx.ExecContext(ctx, `UPDATE priorities SET rank = ? WHERE id = ?`, i, id); err != nil {
				return err
			}
		}
		return nil
	default:
		return vErr("Unbekannte Aktion %q.", op.Action)
	}
}

// metaRow verifies the entity exists in the project and returns its id.
func metaRow(ctx context.Context, tx db.TxIface, table string, id, projectID int64) (int64, error) {
	if id == 0 {
		return 0, vErr("ID fehlt.")
	}
	var owner int64
	err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT project_id FROM %s WHERE id = ?`, table), id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("%s %d: %w", table, id, ErrNotFound)
	}
	if err != nil {
		return 0, err
	}
	if owner != projectID {
		return 0, ErrForeignEntity
	}
	return id, nil
}
