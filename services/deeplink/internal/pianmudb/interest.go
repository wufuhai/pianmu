package pianmudb

import "pianmu-deeplink/internal/pathx"

// Interest is a path touched via pianmu item page (no deep link yet).
type Interest struct {
	Path   string
	ItemID int64
	Title  string
	Source string
	Hits   int
}

// EnsureInterestTable creates deep_link_interest if missing (same DDL as pianmu).
func (d *DB) EnsureInterestTable() error {
	_, err := d.db.Exec(`
CREATE TABLE IF NOT EXISTS deep_link_interest (
  path TEXT PRIMARY KEY,
  item_id INTEGER,
  title TEXT,
  source TEXT,
  hits INTEGER NOT NULL DEFAULT 1,
  first_seen_at TEXT NOT NULL,
  last_seen_at TEXT NOT NULL
);`)
	return err
}

// ListInterests returns interest rows ordered by hits then last_seen (most wanted first).
func (d *DB) ListInterests(limit int) ([]Interest, error) {
	if limit <= 0 {
		limit = 200
	}
	var n int
	err := d.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='deep_link_interest'`).Scan(&n)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	rows, err := d.db.Query(`
SELECT path, COALESCE(item_id,0), COALESCE(title,''), COALESCE(source,''), hits
FROM deep_link_interest
ORDER BY hits DESC, last_seen_at DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Interest
	for rows.Next() {
		var it Interest
		if err := rows.Scan(&it.Path, &it.ItemID, &it.Title, &it.Source, &it.Hits); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// ClearInterest removes a path from interest (after deep link written).
func (d *DB) ClearInterest(itemPath string) error {
	p := pathx.NormalizePath(itemPath)
	if p == "" || p == "/" {
		return nil
	}
	var n int
	err := d.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='deep_link_interest'`).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	_, err = d.db.Exec(`DELETE FROM deep_link_interest WHERE path = ?`, p)
	return err
}

// InterestCount returns number of interest rows (0 if table missing).
func (d *DB) InterestCount() (int, error) {
	var n int
	err := d.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='deep_link_interest'`).Scan(&n)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	err = d.db.QueryRow(`SELECT COUNT(*) FROM deep_link_interest`).Scan(&n)
	return n, err
}
