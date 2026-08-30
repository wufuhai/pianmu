package store

import (
	"strconv"
	"strings"
)

// GroupPage 先按片合并再分页，返回本页主条目和合并后的部数。
// 索引里同一部片常有十几个版本（不同画质 / 来源 / 路径），不合并的话
// 一页 60 张卡可能只有 4 部不同的片。
func GroupPage(items []Item, page, limit int) (primaries []Item, total int) {
	groups := GroupItems(items)
	total = len(groups)
	if limit <= 0 {
		limit = 60
	}
	if page < 1 {
		page = 1
	}
	start := (page - 1) * limit
	if start >= total {
		return nil, total
	}
	end := start + limit
	if end > total {
		end = total
	}
	out := make([]Item, 0, end-start)
	for _, g := range groups[start:end] {
		out = append(out, g.Primary)
	}
	return out, total
}

// GroupedItem 把同名片收成一张主卡片，其它来源/版本挂在 Alts，避免海报墙刷同一部。
type GroupedItem struct {
	Primary Item
	Alts    []Item
}

func groupKey(it Item) string {
	if id := strings.TrimSpace(it.DoubanID); id != "" && id != "0" {
		return "d:" + id
	}
	return "t:" + strings.ToLower(strings.TrimSpace(it.Title)) + "\t" + strings.TrimSpace(it.Year)
}

func itemScore(it Item) int {
	score := 0
	if it.Source == "" || it.Source == "aliyun" {
		score += 100
	}
	q := strings.ToLower(QualityFromPath(it.Path))
	switch {
	case strings.Contains(q, "4k"):
		score += 30
	case strings.Contains(q, "1080"):
		score += 20
	case strings.Contains(q, "720"):
		score += 10
	}
	if strings.Contains(q, "remux") {
		score += 5
	}
	if ValidRating(it.Rating) {
		if n, err := strconv.ParseFloat(strings.TrimSpace(it.Rating), 64); err == nil {
			score += int(n * 10)
		}
	}
	if it.Poster != "" {
		score += 3
	}
	if DailyUpdatePath(it.Path) {
		score += 20
	}
	return score
}

func preferItem(a, b Item) bool {
	sa, sb := itemScore(a), itemScore(b)
	if sa != sb {
		return sa > sb
	}
	return a.ID < b.ID
}

// GroupItems 保持首次出现的顺序；同组里阿里云、更高画质/评分的当主条目。
func GroupItems(items []Item) []GroupedItem {
	type bucket struct {
		g GroupedItem
	}
	order := make([]string, 0, len(items))
	seen := make(map[string]*bucket, len(items))
	for _, it := range items {
		k := groupKey(it)
		b := seen[k]
		if b == nil {
			order = append(order, k)
			seen[k] = &bucket{g: GroupedItem{Primary: it}}
			continue
		}
		if preferItem(it, b.g.Primary) {
			b.g.Alts = append([]Item{b.g.Primary}, b.g.Alts...)
			b.g.Primary = it
		} else {
			b.g.Alts = append(b.g.Alts, it)
		}
	}
	out := make([]GroupedItem, 0, len(order))
	for _, k := range order {
		out = append(out, seen[k].g)
	}
	return out
}
