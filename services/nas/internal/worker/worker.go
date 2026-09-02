package worker

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"

	"pianmu-nas/internal/alicfg"
	"pianmu-nas/internal/pathx"
	"pianmu-nas/internal/queue"
	"pianmu-nas/internal/save"
	"pianmu-nas/internal/sharewalk"
)

type Config struct {
	Bin       string
	ConfigDir string
	PanDir    string
	SaveDir   string
}

type Worker struct {
	Q *queue.DB

	cfgMu sync.RWMutex
	Cfg   Config

	mu     sync.Mutex
	cmd    *exec.Cmd
	jobID  int64
	cancel context.CancelFunc
}

func (w *Worker) SetConfig(c Config) {
	w.cfgMu.Lock()
	w.Cfg = c
	w.cfgMu.Unlock()
}

func (w *Worker) Config() Config {
	w.cfgMu.RLock()
	defer w.cfgMu.RUnlock()
	return w.Cfg
}

func (w *Worker) CancelCurrent() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		w.cancel()
	}
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
}

func (w *Worker) Loop() {
	for {
		j, err := w.Q.ClaimNext()
		if err != nil {
			log.Printf("claim: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		if j == nil {
			time.Sleep(time.Second)
			continue
		}
		w.run(j)
	}
}

func (w *Worker) run(j *queue.Job) {
	w.mu.Lock()
	w.jobID = j.ID
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		w.jobID = 0
		w.cmd = nil
		w.cancel = nil
		w.mu.Unlock()
	}()

	_ = w.Q.AppendLog(j.ID, "refresh login")
	if err := w.refreshLogin(); err != nil {
		_ = w.Q.AppendLog(j.ID, err.Error())
	}

	cfgSnap := w.Config()
	cfg, err := alicfg.Load(cfgSnap.ConfigDir)
	if err != nil {
		w.fail(j, err)
		return
	}

	if _, err := pathx.ParseRel(j.RelPath); err != nil {
		w.fail(j, err)
		return
	}

	_ = w.Q.AppendLog(j.ID, "resolve share item")
	sw := sharewalk.New()
	token, err := sw.ShareToken(j.ShareID, j.SharePwd)
	if err != nil {
		w.fail(j, fmt.Errorf("share token: %w", err))
		return
	}
	item, err := sw.Resolve(token, j.ShareID, j.RootFolderID, j.RelPath, j.FolderID)
	if err != nil {
		w.fail(j, err)
		return
	}
	_ = w.Q.AppendLog(j.ID, "item "+item.Name+" id="+item.FileID)

	folder := pathx.FolderName(j.Title, j.RelPath)
	_ = w.Q.SetStatus(j.ID, "saving", "", "")
	res, err := save.One(cfg, cfgSnap.PanDir, folder, j.ShareID, j.SharePwd, item)
	if err != nil {
		if w.wasPaused(j.ID) {
			return
		}
		w.fail(j, err)
		return
	}
	_ = w.Q.AppendLog(j.ID, "saved "+res.PanPath)
	if w.wasPaused(j.ID) {
		_ = w.Q.SetStatus(j.ID, "paused", "", res.PanPath)
		return
	}
	_ = w.Q.SetStatus(j.ID, "downloading", "", res.PanPath)
	if err := w.download(j.ID, res.PanPath); err != nil {
		if w.wasPaused(j.ID) {
			return
		}
		w.fail(j, err)
		return
	}
	_ = w.Q.SetStatus(j.ID, "done", "", res.PanPath)
	_ = w.Q.AppendLog(j.ID, "done")
}

func (w *Worker) fail(j *queue.Job, err error) {
	log.Printf("job %d: %v", j.ID, err)
	_ = w.Q.SetStatus(j.ID, "failed", err.Error(), "")
	_ = w.Q.AppendLog(j.ID, err.Error())
}

func (w *Worker) wasPaused(id int64) bool {
	j, err := w.Q.Get(id)
	return err == nil && j != nil && j.Status == "paused"
}

func (w *Worker) refreshLogin() error {
	cfg := w.Config()
	if cfg.Bin == "" {
		return fmt.Errorf("aliyunpan binary not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.Bin, "who")
	cmd.Env = append(os.Environ(), "ALIYUNPAN_CONFIG_DIR="+cfg.ConfigDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("aliyunpan who: %v %s", err, truncate(string(out), 200))
	}
	return nil
}

func (w *Worker) download(jobID int64, panPath string) error {
	cfg := w.Config()
	if cfg.SaveDir == "" {
		return fmt.Errorf("PIANMU_NAS_SAVE_DIR empty")
	}
	if err := os.MkdirAll(cfg.SaveDir, 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, cfg.Bin, "download", "--saveto", cfg.SaveDir, panPath, "-p", "1", "-sp", "3")
	cmd.Env = append(os.Environ(), "ALIYUNPAN_CONFIG_DIR="+cfg.ConfigDir)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	cmd.Stderr = cmd.Stdout
	w.mu.Lock()
	w.cmd = cmd
	w.cancel = cancel
	w.mu.Unlock()
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	go pipeLog(w.Q, jobID, stdout)
	err = cmd.Wait()
	cancel()
	return err
}

func pipeLog(q *queue.DB, id int64, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		_ = q.AppendLog(id, truncate(line, 240))
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
