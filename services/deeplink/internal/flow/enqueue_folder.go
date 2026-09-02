package flow

import (
	"errors"
	"fmt"
	"strings"

	"pianmu-deeplink/internal/pathx"
	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

// FolderEnqueueResult summarizes starting a folder URL scan run.
type FolderEnqueueResult struct {
	Run           queue.Run
	Inserted      int
	AutoRoot      int
	SkippedHaveDL int
	SkippedQueued int
	Candidates    int
	AlreadyActive bool
	Message       string
}

const folderEnqueueLimit = 3000

// BeginFolderScan validates the URL / share and creates an empty running scan_run.
// Call FillFolderRun afterwards (preferably in a goroutine) to enqueue items.
func BeginFolderScan(pdb *pianmudb.DB, qdb *queue.DB, rawURL string) (FolderEnqueueResult, error) {
	var out FolderEnqueueResult
	ref, err := pathx.ParseAlipanFolderURL(rawURL)
	if err != nil {
		return out, err
	}
	if active, ok, err := qdb.ActiveRun(ref.ShareID, ref.FolderID); err != nil {
		return out, err
	} else if ok {
		out.AlreadyActive = true
		out.Run = active
		out.Message = fmt.Sprintf("该文件夹已在扫描中（run #%d，状态 %s）", active.ID, active.Status)
		return out, queue.ErrRunActive
	}

	shares, err := pdb.FindAliyunSharesByShareID(ref.ShareID, ref.FolderID)
	if err != nil {
		return out, err
	}
	if len(shares) == 0 {
		out.Message = fmt.Sprintf("找不到对应的分享挂载：pianmu 的 shares 表里没有 share_id=%s 的阿里云条目。请确认官方分享已写入目录，或先在片目里「更新目录」。", ref.ShareID)
		return out, fmt.Errorf("%s", out.Message)
	}
	sh := shares[0]
	shareURL := pathx.ShareDeepURL(sh.Driver, sh.ShareID, ref.FolderID, "")
	run, err := qdb.CreateRun(queue.Run{
		ShareID:   ref.ShareID,
		FolderID:  ref.FolderID,
		ShareURL:  shareURL,
		MountPath: sh.MountPath,
		Driver:    sh.Driver,
		SharePwd:  sh.SharePwd,
		Status:    "running",
	})
	if err != nil {
		if errors.Is(err, queue.ErrRunActive) {
			out.AlreadyActive = true
			out.Message = err.Error()
			return out, err
		}
		return out, err
	}
	out.Run = run
	out.Message = fmt.Sprintf("已创建扫描 run #%d（挂载 %s），正在关联条目…", run.ID, sh.MountPath)
	return out, nil
}

// FillFolderRun enqueues items under the run's mount into the queue.
func FillFolderRun(pdb *pianmudb.DB, qdb *queue.DB, runID int64) (FolderEnqueueResult, error) {
	var out FolderEnqueueResult
	run, err := qdb.GetRun(runID)
	if err != nil {
		return out, err
	}
	out.Run = run
	if run.Status == "paused" {
		out.Message = "run 已暂停，跳过入队"
		return out, nil
	}

	shares, err := pdb.FindAliyunSharesByShareID(run.ShareID, run.FolderID)
	if err != nil {
		return out, err
	}
	if len(shares) == 0 {
		out.Message = fmt.Sprintf("找不到对应的分享挂载 share_id=%s", run.ShareID)
		_ = qdb.SetRunError(runID, "mount_missing: "+out.Message)
		return out, fmt.Errorf("%s", out.Message)
	}
	sh := shares[0]
	for _, cand := range shares {
		if cand.MountPath == run.MountPath {
			sh = cand
			break
		}
	}

	haveDL, err := pdb.DeepLinkPaths()
	if err != nil {
		return out, err
	}
	items, err := pdb.ListItemsUnderMount(sh.MountPath, folderEnqueueLimit*2)
	if err != nil {
		return out, err
	}
	out.Candidates = len(items)

	startID := run.FolderID
	for _, it := range items {
		if out.Inserted+out.AutoRoot >= folderEnqueueLimit {
			break
		}
		np := pathx.NormalizePath(it.Path)
		if np == "/" || np == "" {
			continue
		}
		if _, ok := haveDL[np]; ok {
			out.SkippedHaveDL++
			continue
		}
		dirRel := pathx.DirRelPath(np, sh.MountPath)
		job := queue.Job{
			Path:         np,
			ItemID:       it.ID,
			Title:        it.Title,
			Source:       it.Source,
			MountPath:    sh.MountPath,
			Driver:       sh.Driver,
			ShareID:      sh.ShareID,
			SharePwd:     sh.SharePwd,
			RootFolderID: sh.RootFolderID,
			RelPath:      dirRel,
			Priority:     queue.PriorityFolder,
			RunID:        run.ID,
		}
		if dirRel == "" {
			fid := startID
			if fid == "" {
				fid = sh.RootFolderID
			}
			if fid != "" && !strings.EqualFold(fid, "root") {
				if err := pdb.SetDeepLink(np, fid); err != nil {
					return out, err
				}
				haveDL[np] = struct{}{}
				job.Status = "ok"
				job.FolderID = fid
				job.ErrorCode = "at_start_folder"
				okIns, err := qdb.InsertJob(job)
				if err != nil {
					return out, err
				}
				if okIns {
					out.AutoRoot++
				}
			}
			continue
		}
		job.Status = "pending"
		okIns, err := qdb.InsertJob(job)
		if err != nil {
			return out, err
		}
		if okIns {
			out.Inserted++
		} else {
			out.SkippedQueued++
			_ = qdb.AttachJobRun(np, run.ID)
		}
	}

	total := out.Inserted + out.AutoRoot
	_ = qdb.SetRunCounts(run.ID, total, out.AutoRoot, 0)
	if out.Inserted == 0 && out.AutoRoot == 0 {
		_ = qdb.SetRunStatus(run.ID, "done")
		out.Message = fmt.Sprintf("run #%d：没有需要补深链的关联条目", run.ID)
	} else {
		_ = qdb.SetRunStatus(run.ID, "running")
		out.Message = fmt.Sprintf("run #%d 入队完成：新入队 %d，直接写根 %d，已有深链跳过 %d（上限 %d）",
			run.ID, out.Inserted, out.AutoRoot, out.SkippedHaveDL, folderEnqueueLimit)
	}
	out.Run, _ = qdb.GetRun(run.ID)
	return out, nil
}

// StartFolderScan is a synchronous convenience wrapper (tests / CLI).
func StartFolderScan(pdb *pianmudb.DB, qdb *queue.DB, rawURL string) (FolderEnqueueResult, error) {
	out, err := BeginFolderScan(pdb, qdb, rawURL)
	if err != nil {
		return out, err
	}
	filled, err := FillFolderRun(pdb, qdb, out.Run.ID)
	if err != nil {
		return filled, err
	}
	return filled, nil
}
