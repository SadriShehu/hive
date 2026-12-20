package antigravity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/store"
)

// Purge deletes a conversation and the files Antigravity keeps for it under
// each app data folder, and its rows in conversation_summaries.db.
func (a *Adapter) Purge(ctx context.Context, s store.Session) error {
	if !agent.SafeID(s.NativeID) {
		return fmt.Errorf("unexpected session ID %q", s.NativeID)
	}
	id := s.NativeID
	var errs []error
	for _, dir := range a.appDirs() {
		doomed := []string{
			filepath.Join(dir, "brain", id),
			filepath.Join(dir, "conversations", id+".db"),
			filepath.Join(dir, "conversations", id+".db-shm"),
			filepath.Join(dir, "conversations", id+".db-wal"),
			filepath.Join(dir, "conversations", id+".pb"),
			filepath.Join(dir, "annotations", id+".pbtxt"),
		}
		if backups, err := filepath.Glob(filepath.Join(dir, "conversations_precompact", id+"*")); err == nil {
			doomed = append(doomed, backups...)
		}
		for _, p := range doomed {
			if err := os.RemoveAll(p); err != nil {
				errs = append(errs, err)
			}
		}
		if err := unindex(ctx, filepath.Join(dir, "conversation_summaries.db"), id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// unindex removes a conversation from conversation_summaries.db: its row and
// every row in a table with a conversation_id column, the search index included.
func unindex(ctx context.Context, path, id string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	tables, err := conversationTables(ctx, db)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM "`+table+`" WHERE conversation_id = ?`, id); err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
	}
	return tx.Commit()
}

func conversationTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT m.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND c.name = 'conversation_id' ORDER BY m.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
