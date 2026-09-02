package worker

import (
	"errors"
	"log"
	"strings"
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
}

func (r *Runner) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log.Printf(format, args...)
	} else {
		log.Printf(format, args...)
	}
}

// Start loops until stop is closed.
func (r *Runner) Start(stop <-chan struct{}) {
	if r.Interval <= 0 {
		r.Interval = 12 * time.Second
	}
	if r.Client == nil {
		r.Client = aliyunshare.New(800 * time.Millisecond)
	}
	r.logf("worker started interval=%s", r.Interval)
	for {
		select {
		case <-stop:
			r.logf("worker stopped")
			return
		default:
		}
		job, ok, err := r.Queue.ClaimNext()
		if err != nil {
			r.logf("claim: %v", err)
			time.Sleep(r.Interval)
			continue
		}
		if !ok {
			select {
			case <-stop:
				return
			case <-time.After(r.Interval):
			}
			continue
		}
		r.process(job)
		select {
		case <-stop:
			return
		case <-time.After(r.Interval):
		}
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
