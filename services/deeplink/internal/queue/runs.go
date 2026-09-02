package queue

import (
	"database/sql"
	"errors"
	"fmt"
)

const FailStreakPause = 5
const PriorityFolder = 3

var (
	ErrRunActive   = errors.New("scan run already active for this folder")
	ErrRunNotFound = errors.New("scan run not found")
)

// Run is one scan_runs row — task unit = share folder URL.
type Run struct {
	ID           int64
	ShareID      string
	FolderID     string // URL /folder/{id} — walk start
	ShareURL     string
	MountPath    string
	Driver       string
	SharePwd     string
	Status       string // pending|running|paused|done|error
	FailStreak   int
	LastError    string
	JobsTotal    int
	JobsOK       int
	JobsFail     int
	CreatedAt    string
	UpdatedAt    string
	PausedAt     string
}

func (q *DB) migrateV2() error {
	_, err := q.db.Exec(`
CREATE TABLE IF NOT EXISTS scan_runs (
  id            INTEGER PRIMARY KEY,
  share_id      TEXT NOT NULL,
  folder_id     TEXT NOT NULL,
  share_url     TEXT,
  mount_path    TEXT,
  driver        TEXT,
  share_pwd     TEXT,
  status        TEXT NOT NULL DEFAULT 'pending',
  fail_streak   INTEGER NOT NULL DEFAULT 0,
  last_error    TEXT,
  jobs_total    INTEGER NOT NULL DEFAULT 0,
  jobs_ok       INTEGER NOT NULL DEFAULT 0,
  jobs_fail     INTEGER NOT NULL DEFAULT 0,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  paused_at     TEXT,
  UNIQUE(share_id, folder_id)
);
CREATE INDEX IF NOT EXISTS idx_scan_runs_status ON scan_runs(status);
`)
	if err != nil {
		return err
	}
	_, _ = q.db.Exec(`ALTER TABLE scan_jobs ADD COLUMN run_id INTEGER`)
	_, _ = q.db.Exec(`CREATE INDEX IF NOT EXISTS idx_scan_jobs_run ON scan_jobs(run_id, status)`)
	var ver int
	_ = q.db.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_version`).Scan(&ver)
	if ver < 2 {
		_, err = q.db.Exec(`INSERT INTO schema_version(version) VALUES(2)`)
	}
	return err
}

// ActiveRun returns an active (pending/running) run for share+folder, if any.
func (q *DB) ActiveRun(shareID, folderID string) (Run, bool, error) {
	var r Run
	err := q.db.QueryRow(`
SELECT id, share_id, folder_id, COALESCE(share_url,''), COALESCE(mount_path,''), COALESCE(driver,''),
 COALESCE(share_pwd,''), status, fail_streak, COALESCE(last_error,''),
 jobs_total, jobs_ok, jobs_fail, created_at, updated_at, COALESCE(paused_at,'')
FROM scan_runs
WHERE share_id=? AND folder_id=? AND status IN ('pending','running')
LIMIT 1`, shareID, folderID).Scan(
		&r.ID, &r.ShareID, &r.FolderID, &r.ShareURL, &r.MountPath, &r.Driver,
		&r.SharePwd, &r.Status, &r.FailStreak, &r.LastError,
		&r.JobsTotal, &r.JobsOK, &r.JobsFail, &r.CreatedAt, &r.UpdatedAt, &r.PausedAt)
	if err == sql.ErrNoRows {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, err
	}
	return r, true, nil
}

// CreateRun inserts a new run. Returns ErrRunActive if pending/running exists.
func (q *DB) CreateRun(r Run) (Run, error) {
	if r.ShareID == "" || r.FolderID == "" {
		return Run{}, fmt.Errorf("share_id and folder_id required")
	}
	if _, ok, err := q.ActiveRun(r.ShareID, r.FolderID); err != nil {
		return Run{}, err
	} else if ok {
		return Run{}, ErrRunActive
	}
	now := nowLocal()
	if r.Status == "" {
		r.Status = "pending"
	}
	res, err := q.db.Exec(`
INSERT INTO scan_runs(
  share_id, folder_id, share_url, mount_path, driver, share_pwd,
  status, fail_streak, last_error, jobs_total, jobs_ok, jobs_fail,
  created_at, updated_at
) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ShareID, r.FolderID, r.ShareURL, r.MountPath, r.Driver, r.SharePwd,
		r.Status, 0, nullStr(r.LastError), r.JobsTotal, r.JobsOK, r.JobsFail,
		now, now)
	if err != nil {
		return Run{}, err
	}
	id, _ := res.LastInsertId()
	r.ID = id
	r.CreatedAt, r.UpdatedAt = now, now
	return r, nil
}

func (q *DB) GetRun(id int64) (Run, error) {
	var r Run
	err := q.db.QueryRow(`
SELECT id, share_id, folder_id, COALESCE(share_url,''), COALESCE(mount_path,''), COALESCE(driver,''),
 COALESCE(share_pwd,''), status, fail_streak, COALESCE(last_error,''),
 jobs_total, jobs_ok, jobs_fail, created_at, updated_at, COALESCE(paused_at,'')
FROM scan_runs WHERE id=?`, id).Scan(
		&r.ID, &r.ShareID, &r.FolderID, &r.ShareURL, &r.MountPath, &r.Driver,
		&r.SharePwd, &r.Status, &r.FailStreak, &r.LastError,
		&r.JobsTotal, &r.JobsOK, &r.JobsFail, &r.CreatedAt, &r.UpdatedAt, &r.PausedAt)
	if err == sql.ErrNoRows {
		return Run{}, ErrRunNotFound
	}
	return r, err
}

func (q *DB) ListRuns(limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 40
	}
	rows, err := q.db.Query(`
SELECT id, share_id, folder_id, COALESCE(share_url,''), COALESCE(mount_path,''), COALESCE(driver,''),
 COALESCE(share_pwd,''), status, fail_streak, COALESCE(last_error,''),
 jobs_total, jobs_ok, jobs_fail, created_at, updated_at, COALESCE(paused_at,'')
FROM scan_runs
ORDER BY updated_at DESC, id DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		if err := rows.Scan(
			&r.ID, &r.ShareID, &r.FolderID, &r.ShareURL, &r.MountPath, &r.Driver,
			&r.SharePwd, &r.Status, &r.FailStreak, &r.LastError,
			&r.JobsTotal, &r.JobsOK, &r.JobsFail, &r.CreatedAt, &r.UpdatedAt, &r.PausedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetRunError marks a run as error with a visible last_error (e.g. fill failed).
func (q *DB) SetRunError(id int64, errMsg string) error {
	now := nowLocal()
	_, err := q.db.Exec(`
UPDATE scan_runs SET status='error', last_error=?, updated_at=? WHERE id=?`,
		errMsg, now, id)
	return err
}

func (q *DB) SetRunStatus(id int64, status string) error {
	now := nowLocal()
	_, err := q.db.Exec(`UPDATE scan_runs SET status=?, updated_at=? WHERE id=?`, status, now, id)
	return err
}

func (q *DB) SetRunCounts(id int64, total, ok, fail int) error {
	now := nowLocal()
	_, err := q.db.Exec(`
UPDATE scan_runs SET jobs_total=?, jobs_ok=?, jobs_fail=?, updated_at=? WHERE id=?`,
		total, ok, fail, now, id)
	return err
}

func (q *DB) IncrRunOK(id int64) error {
	now := nowLocal()
	_, err := q.db.Exec(`
UPDATE scan_runs SET jobs_ok=jobs_ok+1, fail_streak=0, last_error=NULL, status='running', updated_at=?
WHERE id=?`, now, id)
	return err
}

// RecordRunFail bumps fail_streak; pauses at FailStreakPause. Returns paused=true if paused.
func (q *DB) RecordRunFail(id int64, errMsg string) (paused bool, err error) {
	now := nowLocal()
	_, err = q.db.Exec(`
UPDATE scan_runs SET
  jobs_fail=jobs_fail+1,
  fail_streak=fail_streak+1,
  last_error=?,
  updated_at=?
WHERE id=?`, errMsg, now, id)
	if err != nil {
		return false, err
	}
	var streak int
	_ = q.db.QueryRow(`SELECT fail_streak FROM scan_runs WHERE id=?`, id).Scan(&streak)
	if streak >= FailStreakPause {
		_, err = q.db.Exec(`
UPDATE scan_runs SET status='paused', paused_at=?, updated_at=? WHERE id=?`, now, now, id)
		return true, err
	}
	_, err = q.db.Exec(`UPDATE scan_runs SET status='running', updated_at=? WHERE id=?`, now, id)
	return false, err
}

func (q *DB) ResumeRun(id int64) error {
	now := nowLocal()
	res, err := q.db.Exec(`
UPDATE scan_runs SET status='running', fail_streak=0, last_error=NULL, paused_at=NULL, updated_at=?
WHERE id=? AND status='paused'`, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrRunNotFound
	}
	_ = q.RequeuePausedRunJobs(id)
	return nil
}

// PauseRun manually pauses an active run (pending/running).
func (q *DB) PauseRun(id int64, reason string) error {
	now := nowLocal()
	if reason == "" {
		reason = "手动暂停"
	}
	res, err := q.db.Exec(`
UPDATE scan_runs SET status='paused', last_error=?, paused_at=?, updated_at=?
WHERE id=? AND status IN ('pending','running')`, reason, now, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrRunNotFound
	}
	// Put in-flight running jobs back to pending so resume can pick them up.
	_, _ = q.db.Exec(`
UPDATE scan_jobs SET status='pending', locked_at=NULL, updated_at=?
WHERE run_id=? AND status='running'`, now, id)
	return nil
}

func (q *DB) MaybeFinishRun(id int64) error {
	var pending int
	err := q.db.QueryRow(`
SELECT COUNT(*) FROM scan_jobs WHERE run_id=? AND status='pending'`, id).Scan(&pending)
	if err != nil {
		return err
	}
	if pending > 0 {
		return nil
	}
	now := nowLocal()
	_, err = q.db.Exec(`
UPDATE scan_runs SET status='done', updated_at=? WHERE id=? AND status IN ('pending','running')`, now, id)
	return err
}

// AttachJobRun sets run_id on an existing job path (if present) or no-op.
func (q *DB) AttachJobRun(path string, runID int64) error {
	now := nowLocal()
	_, err := q.db.Exec(`UPDATE scan_jobs SET run_id=?, updated_at=? WHERE path=?`, runID, now, path)
	return err
}
