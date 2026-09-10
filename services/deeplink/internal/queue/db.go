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

func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := path + "?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)"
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
CREATE TABLE IF NOT EXISTS scan_jobs (
  id            INTEGER PRIMARY KEY,
  path          TEXT NOT NULL UNIQUE,
  item_id       INTEGER,
  title         TEXT,
  source        TEXT,
  mount_path    TEXT,
  driver        TEXT,
  share_id      TEXT,
  share_pwd     TEXT,
  root_folder_id TEXT,
  rel_path      TEXT,
  priority      INTEGER NOT NULL DEFAULT 100,
  status        TEXT NOT NULL DEFAULT 'pending',
  folder_id     TEXT,
  confidence    REAL,
  error_code    TEXT,
  error_detail  TEXT,
  attempts      INTEGER NOT NULL DEFAULT 0,
  next_run_at   TEXT,
  locked_at     TEXT,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_scan_jobs_status_prio
  ON scan_jobs(status, priority, next_run_at);
CREATE INDEX IF NOT EXISTS idx_scan_jobs_share
  ON scan_jobs(share_id, status);

CREATE TABLE IF NOT EXISTS scan_meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS schema_version (
  version INTEGER NOT NULL
);
`)
	if err != nil {
		return err
	}
	var n int
	_ = q.db.QueryRow(`SELECT COUNT(*) FROM schema_version`).Scan(&n)
	if n == 0 {
		_, err = q.db.Exec(`INSERT INTO schema_version(version) VALUES(1)`)
		if err != nil {
			return err
		}
	}
	return q.migrateV2()
}

func nowLocal() string {
	return time.Now().In(time.Local).Format("2006-01-02 15:04:05")
}

// Job is one scan_jobs row.
type Job struct {
	ID           int64
	Path         string
	ItemID       int64
	Title        string
	Source       string
	MountPath    string
	Driver       string
	ShareID      string
	SharePwd     string
	RootFolderID string
	RelPath      string
	Priority     int
	Status       string
	FolderID     string
	ErrorCode    string
	ErrorDetail  string
	CreatedAt    string
	UpdatedAt    string
	RunID        int64
}

const PriorityHot = 1 // 条目页「帮我定位」：高于 folder 批量扫
const PriorityInterest = 8
const PriorityP0 = 10

// InsertJob inserts a new job; if path exists, returns inserted=false without error.
func (q *DB) InsertJob(j Job) (inserted bool, err error) {
	now := nowLocal()
	if j.Priority == 0 {
		j.Priority = PriorityP0
	}
	if j.Status == "" {
		j.Status = "pending"
	}
	res, err := q.db.Exec(`
INSERT OR IGNORE INTO scan_jobs(
  path, item_id, title, source, mount_path, driver, share_id, share_pwd,
  root_folder_id, rel_path, priority, status, folder_id, error_code, error_detail,
  created_at, updated_at, run_id
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.Path, nullInt(j.ItemID), j.Title, j.Source, j.MountPath, j.Driver, j.ShareID, j.SharePwd,
		j.RootFolderID, j.RelPath, j.Priority, j.Status, nullStr(j.FolderID), nullStr(j.ErrorCode), nullStr(j.ErrorDetail),
		now, now, nullInt(j.RunID))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		return true, nil
	}
	// Path exists: attach run_id if provided and job still pending/error.
	if j.RunID > 0 {
		_, _ = q.db.Exec(`
UPDATE scan_jobs SET run_id=?, updated_at=?
WHERE path=? AND status IN ('pending','error','needs_review')`, j.RunID, now, j.Path)
	}
	return false, nil
}

func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (q *DB) HasPath(path string) (bool, error) {
	var n int
	err := q.db.QueryRow(`SELECT COUNT(*) FROM scan_jobs WHERE path = ?`, path).Scan(&n)
	return n > 0, err
}

// GetByPath returns the job for path, if any.
func (q *DB) GetByPath(path string) (Job, bool, error) {
	var j Job
	err := q.db.QueryRow(`
SELECT id, path, COALESCE(item_id,0), COALESCE(title,''), COALESCE(source,''),
 COALESCE(mount_path,''), COALESCE(driver,''), COALESCE(share_id,''), COALESCE(share_pwd,''),
 COALESCE(root_folder_id,''), COALESCE(rel_path,''), priority, status,
 COALESCE(folder_id,''), COALESCE(error_code,''), COALESCE(error_detail,''),
 created_at, updated_at, COALESCE(run_id,0)
FROM scan_jobs WHERE path=?`, path).Scan(
		&j.ID, &j.Path, &j.ItemID, &j.Title, &j.Source,
		&j.MountPath, &j.Driver, &j.ShareID, &j.SharePwd,
		&j.RootFolderID, &j.RelPath, &j.Priority, &j.Status,
		&j.FolderID, &j.ErrorCode, &j.ErrorDetail,
		&j.CreatedAt, &j.UpdatedAt, &j.RunID)
	if err == sql.ErrNoRows {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	return j, true, nil
}

// BumpHot raises an existing pending/error job to hot priority and requeues it.
// Returns bumped=false if no matching row (ok/running/skipped stay untouched).
func (q *DB) BumpHot(path string) (bumped bool, err error) {
	now := nowLocal()
	res, err := q.db.Exec(`
UPDATE scan_jobs SET
  status='pending',
  priority=?,
  error_code=NULL,
  error_detail=NULL,
  locked_at=NULL,
  updated_at=?
WHERE path=? AND status IN ('pending','error','needs_review')`, PriorityHot, now, path)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (q *DB) StatusCounts() (map[string]int, error) {
	rows, err := q.db.Query(`SELECT status, COUNT(*) FROM scan_jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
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

func (q *DB) Total() (int, error) {
	var n int
	err := q.db.QueryRow(`SELECT COUNT(*) FROM scan_jobs`).Scan(&n)
	return n, err
}

// ListByStatuses returns jobs whose status is in the given set, ordered by priority.
func (q *DB) ListByStatuses(statuses []string, limit int) ([]Job, error) {
	if len(statuses) == 0 {
		statuses = []string{"pending", "needs_review"}
	}
	if limit <= 0 {
		limit = 10000
	}
	query := `SELECT id, path, COALESCE(item_id,0), COALESCE(title,''), COALESCE(source,''),
 COALESCE(mount_path,''), COALESCE(driver,''), COALESCE(share_id,''), COALESCE(share_pwd,''),
 COALESCE(root_folder_id,''), COALESCE(rel_path,''), priority, status,
 COALESCE(folder_id,''), COALESCE(error_code,''), COALESCE(error_detail,''),
 created_at, updated_at
FROM scan_jobs WHERE status IN (` + placeholders(len(statuses)) + `)
ORDER BY priority ASC, id ASC LIMIT ?`
	args := make([]any, 0, len(statuses)+1)
	for _, s := range statuses {
		args = append(args, s)
	}
	args = append(args, limit)
	rows, err := q.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Path, &j.ItemID, &j.Title, &j.Source,
			&j.MountPath, &j.Driver, &j.ShareID, &j.SharePwd,
			&j.RootFolderID, &j.RelPath, &j.Priority, &j.Status,
			&j.FolderID, &j.ErrorCode, &j.ErrorDetail,
			&j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	s := "?"
	for i := 1; i < n; i++ {
		s += ",?"
	}
	return s
}

// MarkOK sets status=ok and folder_id after a successful commit.
func (q *DB) MarkOK(path, folderID string) error {
	now := nowLocal()
	res, err := q.db.Exec(`
UPDATE scan_jobs SET status='ok', folder_id=?, error_code=NULL, error_detail=NULL, updated_at=?
WHERE path=?`, folderID, now, path)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		// Path may not be in queue; that's fine for commit-from-CSV.
		return nil
	}
	return nil
}

// MarkDeleted clears a deep link in the queue (status stays, folder cleared) — used when commit deletes.
func (q *DB) MarkCleared(path string) error {
	now := nowLocal()
	_, err := q.db.Exec(`
UPDATE scan_jobs SET status='skipped', folder_id=NULL, error_code='cleared',
  error_detail='deep link cleared by commit', updated_at=?
WHERE path=?`, now, path)
	return err
}

func (q *DB) SetMeta(key, value string) error {
	_, err := q.db.Exec(`
INSERT INTO scan_meta(key, value) VALUES(?,?)
ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (q *DB) Meta(key string) (string, error) {
	var v string
	err := q.db.QueryRow(`SELECT value FROM scan_meta WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// ListRecent returns newest jobs (any status), newest first.
func (q *DB) ListRecent(limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 40
	}
	rows, err := q.db.Query(`SELECT id, path, COALESCE(item_id,0), COALESCE(title,''), COALESCE(source,''),
 COALESCE(mount_path,''), COALESCE(driver,''), COALESCE(share_id,''), COALESCE(share_pwd,''),
 COALESCE(root_folder_id,''), COALESCE(rel_path,''), priority, status,
 COALESCE(folder_id,''), COALESCE(error_code,''), COALESCE(error_detail,''),
 created_at, updated_at
FROM scan_jobs
ORDER BY updated_at DESC, id DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Path, &j.ItemID, &j.Title, &j.Source,
			&j.MountPath, &j.Driver, &j.ShareID, &j.SharePwd,
			&j.RootFolderID, &j.RelPath, &j.Priority, &j.Status,
			&j.FolderID, &j.ErrorCode, &j.ErrorDetail,
			&j.CreatedAt, &j.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (q *DB) String() string {
	return fmt.Sprintf("queue.DB")
}
