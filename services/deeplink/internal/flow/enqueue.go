package flow

import (
	"strings"

	"pianmu-deeplink/internal/pathx"
	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

// Stats summarizes an enqueue run.
type Stats struct {
	Inserted       int
	SkippedRoot    int
	SkippedNoShare int
	SkippedDriver  int
	SkippedHaveDL  int
	SkippedQueued  int
	AutoRoot       int // RelPath empty → wrote root_folder_id into deep_links
	Candidates     int
}

// EnqueueInterest queues paths from pianmu deep_link_interest (user-opened items).
// Prefer this over EnqueueP0 to avoid full-catalog scanning / 风控.
func EnqueueInterest(pdb *pianmudb.DB, qdb *queue.DB, limit int) (Stats, error) {
	var st Stats
	if limit <= 0 {
		limit = 100
	}
	shares, err := pdb.LoadShares()
	if err != nil {
		return st, err
	}
	haveDL, err := pdb.DeepLinkPaths()
	if err != nil {
		return st, err
	}
	ints, err := pdb.ListInterests(limit * 3)
	if err != nil {
		return st, err
	}
	st.Candidates = len(ints)
	for _, it := range ints {
		if st.Inserted+st.SkippedRoot+st.AutoRoot >= limit {
			break
		}
		item := pianmudb.Item{
			ID: it.ItemID, Path: it.Path, Title: it.Title, Source: it.Source,
		}
		prio := queue.PriorityInterest
		if it.Hits >= 3 {
			prio = queue.PriorityHot
		}
		sub, err := enqueueOne(pdb, qdb, shares, haveDL, item, prio)
		if err != nil {
			return st, err
		}
		addStats(&st, sub)
	}
	return st, nil
}

// EnqueueP0 queues aliyun high-rating items (legacy / optional bulk). Prefer EnqueueInterest.
func EnqueueP0(pdb *pianmudb.DB, qdb *queue.DB, minRating float64, limit int) (Stats, error) {
	var st Stats
	shares, err := pdb.LoadShares()
	if err != nil {
		return st, err
	}
	haveDL, err := pdb.DeepLinkPaths()
	if err != nil {
		return st, err
	}
	cands, err := pdb.ListP0Candidates(minRating, limit)
	if err != nil {
		return st, err
	}
	st.Candidates = len(cands)
	for _, it := range cands {
		if st.Inserted+st.SkippedRoot+st.AutoRoot >= limit {
			break
		}
		sub, err := enqueueOne(pdb, qdb, shares, haveDL, it, queue.PriorityP0)
		if err != nil {
			return st, err
		}
		addStats(&st, sub)
	}
	return st, nil
}

func addStats(dst *Stats, s Stats) {
	dst.Inserted += s.Inserted
	dst.SkippedRoot += s.SkippedRoot
	dst.SkippedNoShare += s.SkippedNoShare
	dst.SkippedDriver += s.SkippedDriver
	dst.SkippedHaveDL += s.SkippedHaveDL
	dst.SkippedQueued += s.SkippedQueued
	dst.AutoRoot += s.AutoRoot
}

func enqueueOne(pdb *pianmudb.DB, qdb *queue.DB, shares []pathx.Share, haveDL map[string]struct{}, it pianmudb.Item, priority int) (Stats, error) {
	var st Stats
	np := pathx.NormalizePath(it.Path)
	if np == "/" || np == "" {
		return st, nil
	}
	if _, ok := haveDL[np]; ok {
		st.SkippedHaveDL++
		_ = pdb.ClearInterest(np)
		return st, nil
	}
	exists, err := qdb.HasPath(np)
	if err != nil {
		return st, err
	}
	if exists {
		st.SkippedQueued++
		return st, nil
	}
	sh, ok := pathx.ResolveShare(np, shares)
	if !ok {
		st.SkippedNoShare++
		return st, nil
	}
	if !pathx.IsAliyunDriver(sh.Driver) {
		st.SkippedDriver++
		return st, nil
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
		Priority:     priority,
	}
	if dirRel == "" {
		job.Status = "skipped"
		job.ErrorCode = "at_root"
		job.ErrorDetail = "RelPath empty after strip; use mount share URL"
		if sh.RootFolderID != "" && !strings.EqualFold(sh.RootFolderID, "root") {
			job.FolderID = sh.RootFolderID
			if err := pdb.SetDeepLink(np, sh.RootFolderID); err != nil {
				return st, err
			}
			haveDL[np] = struct{}{}
			_ = pdb.ClearInterest(np)
			st.AutoRoot++
		} else {
			st.SkippedRoot++
		}
		okIns, err := qdb.InsertJob(job)
		if err != nil {
			return st, err
		}
		if !okIns && st.AutoRoot > 0 {
			st.AutoRoot--
		}
		if !okIns && st.SkippedRoot > 0 {
			st.SkippedRoot--
		}
		_ = okIns
		return st, nil
	}
	job.Status = "pending"
	okIns, err := qdb.InsertJob(job)
	if err != nil {
		return st, err
	}
	if okIns {
		st.Inserted++
	}
	return st, nil
}
