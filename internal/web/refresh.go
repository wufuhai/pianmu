package web

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"pianmu/internal/store"
)

const (
	defaultRefreshInterval = 168 * time.Hour
	refreshNever           = time.Duration(0)
	defaultRefreshHour     = 3
)

const (
	metaLastRefresh     = "last_refresh"
	metaRefreshInterval = "refresh_interval"
)

var refreshPresets = []time.Duration{
	24 * time.Hour,
	72 * time.Hour,
	168 * time.Hour,
	336 * time.Hour,
	720 * time.Hour,
}

var errBadInterval = errString("interval must be 24h, 72h, 168h, 336h, 720h, or off")

func intervalFromEnv(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return defaultRefreshInterval
	}
	if d, ok := parsePreset(s); ok {
		return d
	}
	log.Printf("invalid PIANMU_REFRESH_INTERVAL %q, using 168h", s)
	return defaultRefreshInterval
}

func parsePreset(s string) (time.Duration, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "off", "never", "0", "0s", "0h":
		return refreshNever, true
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, false
	}
	for _, p := range refreshPresets {
		if d == p {
			return p, true
		}
	}
	return 0, false
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func nearestPreset(d time.Duration) time.Duration {
	if d <= 0 {
		return refreshNever
	}
	best := defaultRefreshInterval
	bestDist := absDuration(d - best)
	for _, p := range refreshPresets {
		dist := absDuration(d - p)
		if dist < bestDist || (dist == bestDist && absDuration(p-defaultRefreshInterval) < absDuration(best-defaultRefreshInterval)) {
			best, bestDist = p, dist
		}
	}
	return best
}

// intervalFromMeta 把库里可能存在的奇怪小时数归一到常用档；认不出则每周。
func intervalFromMeta(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return defaultRefreshInterval
	}
	if d, ok := parsePreset(s); ok {
		return d
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		log.Printf("invalid saved refresh_interval %q, using 168h", s)
		return defaultRefreshInterval
	}
	got := nearestPreset(d)
	log.Printf("normalized refresh_interval %q → %s", s, formatInterval(got))
	return got
}

func parseRefreshHour(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return defaultRefreshHour
	}
	h, err := strconv.Atoi(s)
	if err != nil || h < 0 || h > 23 {
		log.Printf("invalid PIANMU_REFRESH_HOUR %q, using %d", s, defaultRefreshHour)
		return defaultRefreshHour
	}
	return h
}

func formatInterval(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	if d, ok := parsePreset(d.String()); ok && d > 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return d.String()
}

func intervalPreset(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	if got, ok := parsePreset(formatInterval(d)); ok {
		if got <= 0 {
			return "off"
		}
		return formatInterval(got)
	}
	return formatInterval(nearestPreset(d))
}

func intervalLabel(d time.Duration) string {
	switch {
	case d <= 0:
		return "永不"
	case d == 24*time.Hour:
		return "每天"
	case d == 72*time.Hour:
		return "每 3 天"
	case d == 168*time.Hour:
		return "每周"
	case d == 336*time.Hour:
		return "每两周"
	case d == 720*time.Hour:
		return "每月"
	default:
		return intervalLabel(nearestPreset(d))
	}
}

func parseMetaTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local); err == nil {
		return t
	}
	return time.Time{}
}

func sameLocalDay(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	a = a.In(b.Location())
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func inDawnWindow(now time.Time, hour int) bool {
	if hour < 0 || hour > 23 {
		hour = defaultRefreshHour
	}
	return now.Hour() == hour
}

func nextDawn(now time.Time, hour int) time.Time {
	loc := now.Location()
	if hour < 0 || hour > 23 {
		hour = defaultRefreshHour
	}
	dawn := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, loc)
	if now.Before(dawn) {
		return dawn
	}
	if now.Hour() == hour {
		return now
	}
	return dawn.Add(24 * time.Hour)
}

func snapToDawn(due time.Time, hour int) time.Time {
	loc := due.Location()
	if hour < 0 || hour > 23 {
		hour = defaultRefreshHour
	}
	dawn := time.Date(due.Year(), due.Month(), due.Day(), hour, 0, 0, 0, loc)
	if due.Before(dawn) {
		return dawn
	}
	if due.Hour() == hour {
		return due
	}
	return dawn.Add(24 * time.Hour)
}

// shouldAutoRefresh：空库立刻拉；「永不」跳过；已有数据须到期、当天还没成功过，且落在凌晨窗口。
func shouldAutoRefresh(now, last time.Time, interval time.Duration, hour, count int) bool {
	if interval <= 0 {
		return false
	}
	if count == 0 {
		return true
	}
	if last.IsZero() {
		return false
	}
	if sameLocalDay(last, now) {
		return false
	}
	if now.Before(last.Add(interval)) {
		return false
	}
	return inDawnWindow(now, hour)
}

func nextAutoAt(now, last time.Time, interval time.Duration, hour, count int) time.Time {
	if interval <= 0 {
		return time.Time{}
	}
	if count == 0 {
		return now
	}
	if last.IsZero() {
		return snapToDawn(now.Add(interval), hour)
	}
	if sameLocalDay(last, now) {
		return snapToDawn(last.Add(interval), hour)
	}
	dueAt := last.Add(interval)
	if !now.Before(dueAt) {
		return nextDawn(now, hour)
	}
	return snapToDawn(dueAt, hour)
}

func formatNextRefresh(next, now time.Time, interval time.Duration, count int) string {
	if interval <= 0 {
		return "仅手动更新"
	}
	if count == 0 || next.IsZero() || !next.After(now.Add(time.Minute)) {
		return "即将自动拉取"
	}
	return next.In(now.Location()).Format("2006-01-02 15:04")
}

func (s *Server) refreshHour() int {
	if s.EnvHour >= 0 && s.EnvHour <= 23 {
		return s.EnvHour
	}
	return defaultRefreshHour
}

func (s *Server) refreshInterval() time.Duration {
	if s.Store != nil {
		if v, err := s.Store.Meta(metaRefreshInterval); err == nil && v != "" {
			d := intervalFromMeta(v)
			if canon := formatInterval(d); canon != v {
				_ = s.Store.SetMeta(metaRefreshInterval, canon)
			}
			return d
		}
	}
	return s.EnvInterval
}

func (s *Server) lastRefreshTime() time.Time {
	if s.Store == nil {
		return time.Time{}
	}
	if v, err := s.Store.Meta(metaLastRefresh); err == nil && v != "" {
		if t := parseMetaTime(v); !t.IsZero() {
			return t
		}
	}
	if v, err := s.Store.Meta("updated_at"); err == nil && v != "" {
		return parseMetaTime(v)
	}
	return time.Time{}
}

func (s *Server) manageView(r *http.Request) map[string]any {
	n, _ := s.Store.Count()
	now := time.Now()
	last := s.lastRefreshTime()
	interval := s.refreshInterval()
	hour := s.refreshHour()
	next := nextAutoAt(now, last, interval, hour, n)
	updated, _ := s.Store.Meta("updated_at")
	if updated == "" && !last.IsZero() {
		updated = last.In(time.Local).Format("2006-01-02 15:04")
	}
	picksBuilt, _ := s.Store.HomePicksBuiltAt()
	if len(picksBuilt) > 16 {
		picksBuilt = picksBuilt[:16] // 显示到分钟
	}
	canManage := s.canManage(r)
	deeplinkURL := ""
	nasURL := ""
	if canManage {
		deeplinkURL = deeplinkDashboardURL()
		nasURL = nasDashboardURL()
	}
	return map[string]any{
		"CanManage":       canManage,
		"Updated":         updated,
		"NextRefresh":     formatNextRefresh(next, now, interval, n),
		"RefreshEvery":    intervalLabel(interval),
		"RefreshInterval": intervalPreset(interval),
		"RefreshHour":     hour,
		"PicksBuiltAt":    picksBuilt,
		"DeeplinkURL":     deeplinkURL,
		"NasURL":          nasURL,
	}
}

func mergeView(dst map[string]any, extra map[string]any) {
	for k, v := range extra {
		dst[k] = v
	}
}

func (s *Server) alreadyAutoAttempted(now time.Time) bool {
	s.autoMu.Lock()
	defer s.autoMu.Unlock()
	return s.autoAttemptDay == now.Format("2006-01-02")
}

func (s *Server) markAutoAttempt(now time.Time) {
	s.autoMu.Lock()
	s.autoAttemptDay = now.Format("2006-01-02")
	s.autoMu.Unlock()
}

func (s *Server) maybeAutoRefresh(reason string) {
	n, _ := s.Store.Count()
	now := time.Now()
	if n > 0 && s.alreadyAutoAttempted(now) {
		return
	}
	if !shouldAutoRefresh(now, s.lastRefreshTime(), s.refreshInterval(), s.refreshHour(), n) {
		return
	}
	if !s.RefreshAsync() {
		return
	}
	if n > 0 {
		s.markAutoAttempt(now)
	}
	log.Printf("auto refresh started (%s) interval=%s hour=%d:00", reason, formatInterval(s.refreshInterval()), s.refreshHour())
}

// StartAutoRefresh 后台定时：到期后等本地凌晨窗口再拉，不挡启动；顺带维护首页推荐快照。
func (s *Server) StartAutoRefresh() {
	s.StartHomePicks()
	go s.autoRefreshLoop()
}

// maybeRebuildHomePicks 凌晨窗口内若今日尚无快照则重建；目录「永不」时也每天跑一次。
func (s *Server) maybeRebuildHomePicks() {
	now := time.Now()
	if !inDawnWindow(now, s.refreshHour()) {
		return
	}
	built, _ := s.Store.HomePicksBuiltAt()
	n, _ := s.Store.HomePicksCount()
	if n > 0 && !store.NeedsHomePicksRebuild(built, now) {
		return
	}
	s.rebuildHomePicksAsync("dawn")
}

func (s *Server) autoRefreshLoop() {
	if s.refreshInterval() <= 0 {
		log.Print("auto refresh off (manual only); home picks still rebuild at dawn")
	} else {
		log.Printf("auto refresh every %s at %02d:00 local", formatInterval(s.refreshInterval()), s.refreshHour())
	}
	for {
		s.maybeAutoRefresh("schedule")
		s.maybeRebuildHomePicks()
		now := time.Now()
		interval := s.refreshInterval()
		if interval <= 0 {
			// 目录不自动时，仍每小时探一次凌晨推荐窗口。
			wait := time.Hour
			if inDawnWindow(now, s.refreshHour()) {
				wait = 30 * time.Second
			}
			time.Sleep(wait)
			continue
		}
		n, _ := s.Store.Count()
		next := nextAutoAt(now, s.lastRefreshTime(), interval, s.refreshHour(), n)
		wait := next.Sub(now)
		if wait < 30*time.Second {
			wait = 30 * time.Second
		}
		if wait > time.Hour {
			wait = time.Hour
		}
		time.Sleep(wait)
	}
}

func intervalFromForm(r *http.Request) (time.Duration, error) {
	if d, ok := parsePreset(r.FormValue("interval")); ok {
		return d, nil
	}
	return 0, errBadInterval
}

func (s *Server) refreshIntervalPost(w http.ResponseWriter, r *http.Request) {
	if !s.canManage(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	d, err := intervalFromForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.Store.SetMeta(metaRefreshInterval, formatInterval(d)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	log.Printf("refresh interval saved %s (next auto uses new interval)", formatInterval(d))
	http.Redirect(w, r, "/admin/catalog", http.StatusSeeOther)
}

func initRefreshEnv() (time.Duration, int) {
	return intervalFromEnv(os.Getenv("PIANMU_REFRESH_INTERVAL")), parseRefreshHour(os.Getenv("PIANMU_REFRESH_HOUR"))
}
