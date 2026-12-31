package db

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

func TestMigrateTwice(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/m.db"
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	// zweites Öffnen: Migrationen dürfen nicht fehlschlagen
	d2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	// Schema-Stand: tasks hat result, kein agent_report
	rows, err := d2.SQLDB().QueryContext(ctx, `PRAGMA table_info(tasks)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	hasResult, hasAgentReport := false, false
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt *string
		rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk)
		if name == "result" {
			hasResult = true
		}
		if name == "agent_report" {
			hasAgentReport = true
		}
	}
	if !hasResult || hasAgentReport {
		t.Fatalf("schema: result=%v agent_report=%v", hasResult, hasAgentReport)
	}
	// dritte Mal direkt auf dieselbe Datei, ohne vorheriges Schliessen
	d3, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	d3.Close()
}

func TestParallelWritesNoLock(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/p.db"
	d1, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d1.Close()
	d2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()

	for _, d := range []*DB{d1, d2} {
		if _, err := d.SQLDB().ExecContext(ctx, `INSERT INTO projects (key, name, created_at) VALUES (?, ?, '2026-01-01T00:00:00Z')`, "P"+randKey(d), "Test"); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			d := []*DB{d1, d2}[w%2]
			for i := 0; i < 10; i++ {
				err := d.Tx(ctx, func(tx TxIface) error {
					_, err := tx.ExecContext(ctx,
						`INSERT INTO lanes (project_id, name, position, is_done) VALUES (1, ?, ?, 0)`,
						fmt.Sprintf("lane-%d-%d", w, i), i)
					return err
				})
				if err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var n int
	if err := d1.SQLDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM lanes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 40 {
		t.Fatalf("lanes = %d", n)
	}
}

func randKey(d *DB) string {
	var n int
	d.SQLDB().QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&n)
	return fmt.Sprintf("%d", n)
}
