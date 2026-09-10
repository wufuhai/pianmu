package queue

import "database/sql"

// ClaimPath claims a pending job by path (for immediate scan-item).
func (q *DB) ClaimPath(path string) (Job, bool, error) {
	var j Job
	err := q.db.QueryRow(`
SELECT id, path, COALESCE(item_id,0), COALESCE(title,''), COALESCE(source,''),
 COALESCE(mount_path,''), COALESCE(driver,''), COALESCE(share_id,''), COALESCE(share_pwd,''),
 COALESCE(root_folder_id,''), COALESCE(rel_path,''), priority, status,
 COALESCE(folder_id,''), COALESCE(error_code,''), COALESCE(error_detail,''),
 created_at, updated_at, COALESCE(run_id,0)
FROM scan_jobs WHERE path=? AND status='pending'`, path).Scan(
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
	now := nowLocal()
	res, err := q.db.Exec(`
UPDATE scan_jobs SET status='running', locked_at=?, attempts=attempts+1, updated_at=?
WHERE id=? AND status='pending'`, now, now, j.ID)
	if err != nil {
		return Job{}, false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Job{}, false, nil
	}
	j.Status = "running"
	if j.RunID > 0 {
		_ = q.SetRunStatus(j.RunID, "running")
	}
	return j, true, nil
}

// ClaimNext picks the next pending job that is allowed to run.
// Order: priority ASC (hot first). Skips paused runs.
func (q *DB) ClaimNext() (Job, bool, error) {
	rows, err := q.db.Query(`
SELECT j.id, j.path, COALESCE(j.item_id,0), COALESCE(j.title,''), COALESCE(j.source,''),
 COALESCE(j.mount_path,''), COALESCE(j.driver,''), COALESCE(j.share_id,''), COALESCE(j.share_pwd,''),
 COALESCE(j.root_folder_id,''), COALESCE(j.rel_path,''), j.priority, j.status,
 COALESCE(j.folder_id,''), COALESCE(j.error_code,''), COALESCE(j.error_detail,''),
 j.created_at, j.updated_at, COALESCE(j.run_id,0)
FROM scan_jobs j
LEFT JOIN scan_runs r ON j.run_id = r.id
WHERE j.status = 'pending'
  AND (j.run_id IS NULL OR r.status IN ('pending','running'))
ORDER BY j.priority ASC, j.id ASC
LIMIT 8`)
	if err != nil {
		return Job{}, false, err
	}
	defer rows.Close()
	var candidates []Job
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.Path, &j.ItemID, &j.Title, &j.Source,
			&j.MountPath, &j.Driver, &j.ShareID, &j.SharePwd,
			&j.RootFolderID, &j.RelPath, &j.Priority, &j.Status,
			&j.FolderID, &j.ErrorCode, &j.ErrorDetail,
			&j.CreatedAt, &j.UpdatedAt, &j.RunID); err != nil {
			return Job{}, false, err
		}
		candidates = append(candidates, j)
	}
	if err := rows.Err(); err != nil {
		return Job{}, false, err
	}
	for _, j := range candidates {
		now := nowLocal()
		res, err := q.db.Exec(`
UPDATE scan_jobs SET status='running', locked_at=?, attempts=attempts+1, updated_at=?
WHERE id=? AND status='pending'`, now, now, j.ID)
		if err != nil {
			return Job{}, false, err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			continue
		}
		j.Status = "running"
		if j.RunID > 0 {
			_ = q.SetRunStatus(j.RunID, "running")
		}
		return j, true, nil
	}
	return Job{}, false, nil
}

// MarkJobOK marks job ok and updates run counters.
func (q *DB) MarkJobOK(id int64, folderID string) error {
	now := nowLocal()
	var runID sql.NullInt64
	_ = q.db.QueryRow(`SELECT run_id FROM scan_jobs WHERE id=?`, id).Scan(&runID)
	_, err := q.db.Exec(`
UPDATE scan_jobs SET status='ok', folder_id=?, error_code=NULL, error_detail=NULL, locked_at=NULL, updated_at=?
WHERE id=?`, folderID, now, id)
	if err != nil {
		return err
	}
	if runID.Valid && runID.Int64 > 0 {
		_ = q.IncrRunOK(runID.Int64)
		_ = q.MaybeFinishRun(runID.Int64)
	}
	return nil
}

// MarkJobFail marks job failed and may pause its run.
func (q *DB) MarkJobFail(id int64, code, detail string) (runPaused bool, err error) {
	now := nowLocal()
	var runID sql.NullInt64
	_ = q.db.QueryRow(`SELECT run_id FROM scan_jobs WHERE id=?`, id).Scan(&runID)
	_, err = q.db.Exec(`
UPDATE scan_jobs SET status='error', error_code=?, error_detail=?, locked_at=NULL, updated_at=?
WHERE id=?`, code, detail, now, id)
	if err != nil {
		return false, err
	}
	if runID.Valid && runID.Int64 > 0 {
		msg := detail
		if code != "" {
			if detail != "" {
				msg = code + ": " + detail
			} else {
				msg = code
			}
		}
		paused, err := q.RecordRunFail(runID.Int64, msg)
		if err != nil {
			return false, err
		}
		if !paused {
			_ = q.MaybeFinishRun(runID.Int64)
		}
		return paused, nil
	}
	return false, nil
}

// RequeueJob puts a running/error job back to pending (e.g. after resume).
func (q *DB) RequeuePausedRunJobs(runID int64) error {
	now := nowLocal()
	_, err := q.db.Exec(`
UPDATE scan_jobs SET status='pending', error_code=NULL, locked_at=NULL, updated_at=?
WHERE run_id=? AND status='error'`, now, runID)
	return err
}
