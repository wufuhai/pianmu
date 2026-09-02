package queue

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	db *sql.DB
}

type Job struct {
	ID           int64
	ItemID       int64
	Title        string
	ShareID      string
	SharePwd     string
	RootFolderID string
	RelPath      string
	FolderID     string
	Priority     int
	Status       string
	PanPath      string
	Error        string
	Log          string
	CreatedAt    string
	UpdatedAt    string
}

func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode=WAL"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	q := &DB{db: db}
	if err := q.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return q, nil
}

func (q *DB) Close() error { return q.db.Close() }

func (q *DB) migrate() error {
	_, err := q.db.Exec(`
CREATE TABLE IF NOT EXISTS jobs (
  id INTEGER PRIMARY KEY,
  item_id INTEGER,
  title TEXT NOT NULL,
  share_id TEXT NOT NULL,
  share_pwd TEXT,
  root_folder_id TEXT,
  rel_path TEXT NOT NULL,
  folder_id TEXT,
  priority INTEGER NOT NULL DEFAULT 10,
  status TEXT NOT NULL DEFAULT 'pending',
  pan_path TEXT,
  error TEXT,
  log TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jobs_status_prio ON jobs(status, priority, id);
`)
	return err
}

func nowLocal() string {
	return time.Now().In(time.Local).Format("2006-01-02 15:04:05")
}

func (q *DB) Insert(j Job) (int64, error) {
	now := nowLocal()
	res, err := q.db.Exec(`
INSERT INTO jobs(item_id,title,share_id,share_pwd,root_folder_id,rel_path,folder_id,priority,status,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?, 'pending', ?, ?)`,
		j.ItemID, j.Title, j.ShareID, j.SharePwd, j.RootFolderID, j.RelPath, j.FolderID, j.Priority, now, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (q *DB) Get(id int64) (*Job, error) {
	row := q.db.QueryRow(`
SELECT id,item_id,title,share_id,share_pwd,root_folder_id,rel_path,folder_id,priority,status,COALESCE(pan_path,''),COALESCE(error,''),COALESCE(log,''),created_at,updated_at
FROM jobs WHERE id=?`, id)
	return scanJob(row)
}

func (q *DB) List(limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := q.db.Query(`
SELECT id,item_id,title,share_id,share_pwd,root_folder_id,rel_path,folder_id,priority,status,COALESCE(pan_path,''),COALESCE(error,''),COALESCE(log,''),created_at,updated_at
FROM jobs ORDER BY CASE status WHEN 'downloading' THEN 0 WHEN 'saving' THEN 1 WHEN 'pending' THEN 2 WHEN 'paused' THEN 3 ELSE 4 END, priority, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJobRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (q *DB) ClaimNext() (*Job, error) {
	tx, err := q.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	row := tx.QueryRow(`
SELECT id FROM jobs WHERE status='pending' ORDER BY priority ASC, id ASC LIMIT 1`)
	var id int64
	if err := row.Scan(&id); err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	now := nowLocal()
	if _, err := tx.Exec(`UPDATE jobs SET status='saving', updated_at=? WHERE id=? AND status='pending'`, now, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return q.Get(id)
}

func (q *DB) SetStatus(id int64, status, errMsg, panPath string) error {
	_, err := q.db.Exec(`UPDATE jobs SET status=?, error=?, pan_path=COALESCE(NULLIF(?,''), pan_path), updated_at=? WHERE id=?`,
		status, errMsg, panPath, nowLocal(), id)
	return err
}

func (q *DB) AppendLog(id int64, line string) error {
	_, err := q.db.Exec(`UPDATE jobs SET log=substr(COALESCE(log,'') || ?, -4000), updated_at=? WHERE id=?`,
		line+"\n", nowLocal(), id)
	return err
}

func (q *DB) Pause(id int64) error {
	j, err := q.Get(id)
	if err != nil || j == nil {
		return fmt.Errorf("not found")
	}
	switch j.Status {
	case "pending", "saving", "downloading":
		return q.SetStatus(id, "paused", "", "")
	default:
		return fmt.Errorf("cannot pause %s", j.Status)
	}
}

func (q *DB) Resume(id int64) error {
	j, err := q.Get(id)
	if err != nil || j == nil {
		return fmt.Errorf("not found")
	}
	if j.Status != "paused" && j.Status != "failed" {
		return fmt.Errorf("cannot resume %s", j.Status)
	}
	return q.SetStatus(id, "pending", "", "")
}

func (q *DB) BumpPriority(id int64) error {
	_, err := q.db.Exec(`UPDATE jobs SET priority=1, updated_at=? WHERE id=? AND status IN ('pending','paused')`, nowLocal(), id)
	return err
}

func (q *DB) Counts() (map[string]int, error) {
	rows, err := q.db.Query(`SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanJob(row scanner) (*Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.ItemID, &j.Title, &j.ShareID, &j.SharePwd, &j.RootFolderID, &j.RelPath, &j.FolderID, &j.Priority, &j.Status, &j.PanPath, &j.Error, &j.Log, &j.CreatedAt, &j.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func scanJobRows(rows *sql.Rows) (*Job, error) {
	return scanJob(rows)
}
