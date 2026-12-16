package store

const accountLimitSchema = `CREATE TABLE IF NOT EXISTS account_limits (
		tool          TEXT NOT NULL,
		account       TEXT NOT NULL,
		limited_until INTEGER NOT NULL DEFAULT 0,
		at            INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (tool, account)
	);`

func QuotaKey(tool, account string) string {
	if account == "" || account == "default" {
		return tool
	}
	return tool + "@" + account
}

func (s *Store) LimitAccount(tool, account string, untilMs, atMs int64) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO account_limits (tool, account, limited_until, at) VALUES (?, ?, ?, ?)`,
		tool, account, untilMs, atMs)
	return err
}

func (s *Store) ClearAccountLimit(tool, account string) error {
	_, err := s.db.Exec(`DELETE FROM account_limits WHERE tool = ? AND account = ?`, tool, account)
	return err
}

func (s *Store) LimitedAccounts(tool string, nowMs int64) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT account, limited_until FROM account_limits WHERE tool = ? AND limited_until > ?`, tool, nowMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	untilByAccount := map[string]int64{}
	for rows.Next() {
		var name string
		var until int64
		if err := rows.Scan(&name, &until); err != nil {
			return nil, err
		}
		untilByAccount[name] = until
	}
	return untilByAccount, rows.Err()
}
