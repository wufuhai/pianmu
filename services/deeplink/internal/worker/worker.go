package worker

import (
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"pianmu-deeplink/internal/aliyunshare"
	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
)

// Runner claims pending jobs and resolves deep folder_ids via share API.
type Runner struct {
	Queue    *queue.DB
	Pianmu   *pianmudb.DB
	Client   *aliyunshare.Client
	Interval time.Duration
	Log      *log.Logger

	mu   sync.Mutex
	kick chan struct{}
}

func (r *Runner) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log.Printf(format, args...)
	} else {
		log.Printf(format, args...)
	}
}

func (r *Runner) ensureKick() {
	if r.kick == nil {
		r.kick = make(chan struct{}, 1)
	}
}

// Kick wakes the idle worker loop early (non-blocking).
func (r *Runner) Kick() {
	r.ensureKick()
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// RunNow claims and processes one pending path immediately (used by scan-item).
func (r *Runner) RunNow(path string) (folderID string, status string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Client == nil {
		r.Client = aliyunshare.New(800 * time.Millisecond)
	}
	job, ok, err := r.Queue.ClaimPath(path)
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "not_pending", nil
	}
	r.process(job)
	got, ok, err := r.Queue.GetByPath(path)
	if err != nil {
		return "", "done", err
	}
	if !ok {
		return "", "done", nil
	}
	if got.Status == "ok" {
		return got.FolderID, "ok", nil
	}
	if got.Status == "error" {
		return "", "error", errors.New(failMsg(got))
	}
	return "", got.Status, nil
}

func failMsg(j queue.Job) string {
	if j.ErrorDetail != "" {
		if j.ErrorCode != "" {
			return j.ErrorCode + ": " + j.ErrorDetail
		}
		return j.ErrorDetail
	}
	if j.ErrorCode != "" {
		return j.ErrorCode
	}
	return "定位失败"
}

// Start loops until stop is closed.
func (r *Runner) Start(stop <-chan struct{}) {
	if r.Interval <= 0 {
		r.Interval = 12 * time.Second
	}
	if r.Client == nil {
		r.Client = aliyunshare.New(800 * time.Millisecond)
	}
	r.ensureKick()
	r.logf("worker started interval=%s", r.Interval)
	for {
		select {
		case <-stop:
			r.logf("worker stopped")
			return
		default:
		}

		r.mu.Lock()
		job, ok, err := r.Queue.ClaimNext()
		if err != nil {
			r.mu.Unlock()
			r.logf("claim: %v", err)
			r.wait(stop, r.Interval)
			continue
		}
		if !ok {
			r.mu.Unlock()
			r.wait(stop, r.Interval)
			continue
		}
		hot := job.Priority <= queue.PriorityHot
		r.process(job)
		r.mu.Unlock()

		// 热任务不强制长间隔；批量扫仍限速。
		pause := r.Interval
		if hot {
			pause = 500 * time.Millisecond
		}
		r.wait(stop, pause)
	}
}

func (r *Runner) wait(stop <-chan struct{}, d time.Duration) {
	if d <= 0 {
		d = time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-stop:
	case <-t.C:
	case <-r.kick:
	}
}

func (r *Runner) process(job queue.Job) {
	// 起点：分享挂载根 folder；RelPath 各段是「从挂载往下的目录名」（文件名已在入队时剥掉）。
	// ResolveDir 匿名列目录逐级匹配名称 → 最终 folder_id。详见 docs/resolve.md。
	startFolder := job.RootFolderID
	if job.RunID > 0 {
		if run, err := r.Queue.GetRun(job.RunID); err == nil && run.FolderID != "" {
			startFolder = run.FolderID
		}
	}
	segments := splitRel(job.RelPath)
	fid, err := r.Client.ResolveDir(job.ShareID, job.SharePwd, startFolder, segments)
	if err != nil {
		code, detail := classify(err)
		r.logf("job #%d path=%s fail %s: %s", job.ID, job.Path, code, detail)
		paused, merr := r.Queue.MarkJobFail(job.ID, code, detail)
		if merr != nil {
			r.logf("mark fail: %v", merr)
		}
		if paused {
			r.logf("run #%d paused after consecutive failures", job.RunID)
		}
		return
	}
	if r.Pianmu != nil {
		if err := r.Pianmu.SetDeepLink(job.Path, fid); err != nil {
			r.logf("set deeplink: %v", err)
			_, _ = r.Queue.MarkJobFail(job.ID, "write_error", err.Error())
			return
		}
	}
	if err := r.Queue.MarkJobOK(job.ID, fid); err != nil {
		r.logf("mark ok: %v", err)
		return
	}
	r.logf("job #%d path=%s ok folder=%s", job.ID, job.Path, fid)
}

func splitRel(rel string) []string {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return nil
	}
	parts := strings.Split(rel, "/")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func classify(err error) (code, detail string) {
	var re *aliyunshare.ResolveError
	if errors.As(err, &re) {
		return re.Code, re.Message
	}
	return "error", err.Error()
}
