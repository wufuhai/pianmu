package pianmudb

import (
	"strings"

	"pianmu-deeplink/internal/pathx"
)

// FindAliyunSharesByShareID returns aliyun mounts for a share_id.
// Prefers exact root_folder_id match first in the returned slice.
func (d *DB) FindAliyunSharesByShareID(shareID, preferFolderID string) ([]pathx.Share, error) {
	shares, err := d.LoadShares()
	if err != nil {
		return nil, err
	}
	var exact, soft []pathx.Share
	for _, sh := range shares {
		if sh.ShareID != shareID {
			continue
		}
		if !pathx.IsAliyunDriver(sh.Driver) {
			continue
		}
		if preferFolderID != "" && strings.TrimSpace(sh.RootFolderID) == preferFolderID {
			exact = append(exact, sh)
		} else {
			soft = append(soft, sh)
		}
	}
	return append(exact, soft...), nil
}

// ListItemsUnderMount returns items whose path is under mountPath (normalized prefix).
func (d *DB) ListItemsUnderMount(mountPath string, limit int) ([]Item, error) {
	if limit <= 0 {
		limit = 5000
	}
	mp := pathx.NormalizePath(mountPath)
	if mp == "" || mp == "/" {
		return nil, nil
	}
	rows, err := d.db.Query(`
SELECT id, path, title, COALESCE(rating,''), COALESCE(poster,''), COALESCE(source,'aliyun')
FROM items
WHERE path LIKE ? OR path LIKE ? OR path = ? OR path = ?
LIMIT ?`,
		mp+"/%", "."+mp+"/%", mp, "."+mp, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Path, &it.Title, &it.Rating, &it.Poster, &it.Source); err != nil {
			return nil, err
		}
		np := pathx.NormalizePath(it.Path)
		if np != mp && !strings.HasPrefix(np, mp+"/") {
			continue
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
