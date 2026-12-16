package web

import (
	"context"
	"database/sql"
	"sync"
)

type versionWatch struct {
	mu   sync.Mutex
	db   *sql.DB
	conn *sql.Conn
	last int64
}

func openVersionWatch(dbPath string) (*versionWatch, error) {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		db.Close()
		return nil, err
	}
	w := &versionWatch{db: db, conn: conn}
	if w.last, err = w.read(); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *versionWatch) read() (int64, error) {
	var version int64
	err := w.conn.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&version)
	return version, err
}

func (w *versionWatch) changed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	version, err := w.read()
	if err != nil || version == w.last {
		return false
	}
	w.last = version
	return true
}

func (w *versionWatch) rebase() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if version, err := w.read(); err == nil {
		w.last = version
	}
}

func (w *versionWatch) close() {
	w.conn.Close()
	w.db.Close()
}
