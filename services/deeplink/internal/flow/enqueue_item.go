package flow

import (
	"fmt"
	"strings"

	"pianmu-deeplink/internal/pathx"
	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

// ItemScanResult is the outcome of EnqueueItem (single-path scan request).
type ItemScanResult struct {
	OK       bool   `json:"ok"`
	Path     string `json:"path"`
	Status   string `json:"status"` // inserted|already|bumped|have_dl|auto_root|skipped_root|no_share|bad_driver|invalid
	Message  string `json:"message"`
	FolderID string `json:"folder_id,omitempty"`
}

// EnqueueItem queues one pianmu item for deep-link scanning at hot priority.
// If the path is already pending/error, it bumps priority and requeues.
func EnqueueItem(pdb *pianmudb.DB, qdb *queue.DB, it pianmudb.Item) (ItemScanResult, error) {
	out := ItemScanResult{Path: pathx.NormalizePath(it.Path)}
	if out.Path == "" || out.Path == "/" {
		out.Status = "invalid"
		out.Message = "路径无效"
		return out, fmt.Errorf("%s", out.Message)
	}
	it.Path = out.Path

	if fid, ok, err := pdb.GetDeepLink(out.Path); err != nil {
		return out, err
	} else if ok {
		out.OK = true
		out.Status = "have_dl"
		out.FolderID = fid
		out.Message = "已经有精确位置了，不用再扫"
		_ = pdb.ClearInterest(out.Path)
		return out, nil
	}

	shares, err := pdb.LoadShares()
	if err != nil {
		return out, err
	}
	haveDL, err := pdb.DeepLinkPaths()
	if err != nil {
		return out, err
	}

	exists, err := qdb.HasPath(out.Path)
	if err != nil {
		return out, err
	}
	if exists {
		bumped, berr := qdb.BumpHot(out.Path)
		if berr != nil {
			return out, berr
		}
		out.OK = true
		if bumped {
			out.Status = "bumped"
			out.Message = "已在队列中，已提到优先并重新排队"
		} else {
			out.Status = "already"
			out.Message = "已在队列中（正在处理或已完成）"
		}
		return out, nil
	}

	st, err := enqueueOne(pdb, qdb, shares, haveDL, it, queue.PriorityHot)
	if err != nil {
		return out, err
	}
	switch {
	case st.Inserted > 0:
		out.OK = true
		out.Status = "inserted"
		out.Message = "已加入定位队列，后台会尽快扫描"
	case st.AutoRoot > 0:
		fid, _, _ := pdb.GetDeepLink(out.Path)
		out.OK = true
		out.Status = "auto_root"
		out.FolderID = fid
		out.Message = "挂载根即可，已直接写入精确位置"
	case st.SkippedRoot > 0:
		out.Status = "skipped_root"
		out.Message = "在挂载根上且没有可用的文件夹 id"
	case st.SkippedNoShare > 0:
		out.Status = "no_share"
		out.Message = "没有匹配到分享挂载"
	case st.SkippedDriver > 0:
		out.Status = "bad_driver"
		out.Message = "仅支持阿里云分享挂载"
	case st.SkippedHaveDL > 0:
		out.OK = true
		out.Status = "have_dl"
		out.Message = "已经有精确位置了，不用再扫"
	case st.SkippedQueued > 0:
		out.OK = true
		out.Status = "already"
		out.Message = "已在队列中"
	default:
		out.Status = "invalid"
		out.Message = "未能入队"
	}
	if !out.OK && out.Message != "" && !strings.Contains(out.Status, "have") {
		return out, fmt.Errorf("%s", out.Message)
	}
	return out, nil
}
