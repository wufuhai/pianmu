package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pianmu-deeplink/internal/flow"
	"pianmu-deeplink/internal/pathx"
	"pianmu-deeplink/internal/pianmudb"
	"pianmu-deeplink/internal/queue"
	"pianmu-deeplink/internal/web"
	"pianmu-deeplink/internal/worker"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "enqueue":
		os.Exit(runEnqueue(args))
	case "export":
		os.Exit(runExport(args))
	case "commit":
		os.Exit(runCommit(args))
	case "status":
		os.Exit(runStatus(args))
	case "serve":
		os.Exit(runServe(args))
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `pianmu-deeplink — semi-automatic deep-link queue for pianmu

Usage:
  deeplink <command> [flags]

  enqueue   Queue from pianmu deep_link_interest (user-opened items; default)
  export    Export pending/needs_review jobs as CSV for human fill-in
  commit    Write path,folder_id from CSV into pianmu deep_links
  status    Show local queue counts
  serve     LAN HTTP dashboard (progress / CSV / sync interest)

Flags (most commands):
  -pianmu   path to pianmu.db (env PIANMU_DB)
  -data     data dir for deeplink.db (env PIANMU_DEEPLINK_DATA, default ./data)
  -addr     listen addr for serve (env PIANMU_DEEPLINK_ADDR; Windows default 127.0.0.1:8788)
  -mode     enqueue mode: interest (default) | p0 (legacy bulk high-rating)

`)
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func nowLocal() string {
	return time.Now().In(time.Local).Format("2006-01-02 15:04:05")
}

func openStores(pianmuPath, dataDir string) (*pianmudb.DB, *queue.DB, error) {
	if pianmuPath == "" {
		return nil, nil, fmt.Errorf("pianmu db path required (-pianmu or PIANMU_DB)")
	}
	pdb, err := pianmudb.Open(pianmuPath)
	if err != nil {
		return nil, nil, fmt.Errorf("open pianmu: %w", err)
	}
	qdb, err := queue.Open(filepath.Join(dataDir, "deeplink.db"))
	if err != nil {
		pdb.Close()
		return nil, nil, fmt.Errorf("open queue: %w", err)
	}
	return pdb, qdb, nil
}

func runEnqueue(args []string) int {
	fs := flag.NewFlagSet("enqueue", flag.ExitOnError)
	pianmuPath := fs.String("pianmu", envOr("PIANMU_DB", ""), "path to pianmu.db")
	dataDir := fs.String("data", envOr("PIANMU_DEEPLINK_DATA", "./data"), "dir for deeplink.db")
	limit := fs.Int("limit", 100, "max new jobs this run")
	minRating := fs.Float64("min-rating", 8.0, "minimum rating (mode=p0 only)")
	mode := fs.String("mode", "interest", "interest (default) or p0")
	_ = fs.Parse(args)

	pdb, qdb, err := openStores(*pianmuPath, *dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pdb.Close()
	defer qdb.Close()

	var stats flow.Stats
	switch strings.ToLower(strings.TrimSpace(*mode)) {
	case "p0":
		stats, err = flow.EnqueueP0(pdb, qdb, *minRating, *limit)
	default:
		stats, err = flow.EnqueueInterest(pdb, qdb, *limit)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "enqueue:", err)
		return 1
	}
	_ = qdb.SetMeta("last_enqueue_at", nowLocal())
	fmt.Printf("enqueue done mode=%s: inserted=%d auto_root=%d skipped_root=%d no_share=%d non_aliyun=%d have_deeplink=%d already_queued=%d candidates=%d\n",
		*mode, stats.Inserted, stats.AutoRoot, stats.SkippedRoot, stats.SkippedNoShare, stats.SkippedDriver, stats.SkippedHaveDL, stats.SkippedQueued, stats.Candidates)
	return 0
}

func runExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	dataDir := fs.String("data", envOr("PIANMU_DEEPLINK_DATA", "./data"), "dir for deeplink.db")
	outPath := fs.String("o", "", "output CSV path (default stdout)")
	status := fs.String("status", "pending,needs_review", "comma-separated statuses")
	limit := fs.Int("limit", 10000, "max rows")
	_ = fs.Parse(args)

	qdb, err := queue.Open(filepath.Join(*dataDir, "deeplink.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer qdb.Close()

	jobs, err := qdb.ListByStatuses(splitCSV(*status), *limit)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	var w io.Writer = os.Stdout
	if *outPath != "" {
		if dir := filepath.Dir(*outPath); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0o755)
		}
		f, err := os.Create(*outPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer f.Close()
		w = f
	}

	cw := csv.NewWriter(w)
	header := []string{
		"path", "folder_id", "title", "rel_path", "find_name", "mount_path",
		"share_id", "share_url", "has_pwd", "root_folder_id", "status", "action",
	}
	if err := cw.Write(header); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, j := range jobs {
		hasPwd := "0"
		if j.SharePwd != "" {
			hasPwd = "1"
		}
		findName := pathx.MediaFileName(j.Path)
		shareURL := pathx.ShareDeepURL(j.Driver, j.ShareID, j.RootFolderID, "") // never embed pwd in CSV
		action := "Open share_url; walk rel_path; paste address-bar /folder/{id} into folder_id; then deeplink commit"
		if findName != "" {
			action = "Flat file: Ctrl+F find_name in folder; " + action
		}
		if j.SharePwd != "" {
			action = "Copy extract code from pianmu item page first; " + action
		}
		row := []string{
			j.Path, j.FolderID, j.Title, j.RelPath, findName, j.MountPath,
			j.ShareID, shareURL, hasPwd, j.RootFolderID, j.Status, action,
		}
		if err := cw.Write(row); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if *outPath != "" {
		fmt.Fprintf(os.Stderr, "exported %d rows to %s\n", len(jobs), *outPath)
	}
	return 0
}

func runCommit(args []string) int {
	fs := flag.NewFlagSet("commit", flag.ExitOnError)
	pianmuPath := fs.String("pianmu", envOr("PIANMU_DB", ""), "path to pianmu.db")
	dataDir := fs.String("data", envOr("PIANMU_DEEPLINK_DATA", "./data"), "dir for deeplink.db")
	inPath := fs.String("in", "", "CSV with path,folder_id (required)")
	dryRun := fs.Bool("dry-run", false, "parse only; do not write")
	_ = fs.Parse(args)

	if *inPath == "" {
		fmt.Fprintln(os.Stderr, "-in CSV required")
		return 1
	}
	pdb, qdb, err := openStores(*pianmuPath, *dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pdb.Close()
	defer qdb.Close()

	f, err := os.Open(*inPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer f.Close()

	rows, err := readCommitCSV(f)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	var upserted, deleted, skipped int
	for _, r := range rows {
		p := pathx.NormalizePath(r.Path)
		if p == "" || p == "/" {
			skipped++
			continue
		}
		if *dryRun {
			fmt.Printf("dry-run path=%s folder_id=%q\n", p, r.FolderID)
			continue
		}
		if err := pdb.SetDeepLink(p, r.FolderID); err != nil {
			fmt.Fprintf(os.Stderr, "set %s: %v\n", p, err)
			return 1
		}
		fid := strings.TrimSpace(r.FolderID)
		if strings.EqualFold(fid, "root") {
			fid = ""
		}
		if fid == "" {
			_ = qdb.MarkCleared(p)
			deleted++
		} else {
			_ = qdb.MarkOK(p, fid)
			upserted++
		}
	}
	if *dryRun {
		fmt.Printf("dry-run done: rows=%d\n", len(rows))
		return 0
	}
	fmt.Printf("commit done: upserted=%d deleted=%d skipped=%d\n", upserted, deleted, skipped)
	return 0
}

type commitRow struct {
	Path     string
	FolderID string
}

func readCommitCSV(r io.Reader) ([]commitRow, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("empty CSV")
	}
	pathIdx, folderIdx := -1, -1
	start := 0
	header := recs[0]
	for i, h := range header {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "path":
			pathIdx = i
		case "folder_id", "folderid":
			folderIdx = i
		}
	}
	if pathIdx >= 0 && folderIdx >= 0 {
		start = 1
	} else if len(header) >= 2 && pathIdx < 0 {
		pathIdx, folderIdx = 0, 1
		start = 0
	} else {
		return nil, fmt.Errorf("CSV needs path and folder_id columns")
	}
	var out []commitRow
	for _, rec := range recs[start:] {
		if pathIdx >= len(rec) || folderIdx >= len(rec) {
			continue
		}
		p := strings.TrimSpace(rec[pathIdx])
		if p == "" {
			continue
		}
		out = append(out, commitRow{Path: p, FolderID: strings.TrimSpace(rec[folderIdx])})
	}
	return out, nil
}

func runStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	dataDir := fs.String("data", envOr("PIANMU_DEEPLINK_DATA", "./data"), "dir for deeplink.db")
	_ = fs.Parse(args)

	qdb, err := queue.Open(filepath.Join(*dataDir, "deeplink.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer qdb.Close()

	total, err := qdb.Total()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	counts, err := qdb.StatusCounts()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	last, _ := qdb.Meta("last_enqueue_at")
	fmt.Printf("deeplink queue: total=%d\n", total)
	order := []string{"pending", "needs_review", "ok", "skipped", "not_found", "share_invalid", "error", "captcha_blocked", "auth_required", "rate_limited", "running"}
	seen := map[string]bool{}
	for _, st := range order {
		if n, ok := counts[st]; ok {
			fmt.Printf("  %-16s %d\n", st, n)
			seen[st] = true
		}
	}
	for st, n := range counts {
		if !seen[st] {
			fmt.Printf("  %-16s %d\n", st, n)
		}
	}
	if last != "" {
		fmt.Printf("last_enqueue_at: %s\n", last)
	}
	return 0
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func defaultServeAddr() string {
	if runtime.GOOS == "windows" {
		return "127.0.0.1:8788"
	}
	return ":8788"
}

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	pianmuPath := fs.String("pianmu", envOr("PIANMU_DB", ""), "path to pianmu.db (needed for enqueue button)")
	dataDir := fs.String("data", envOr("PIANMU_DEEPLINK_DATA", "./data"), "dir for deeplink.db")
	addr := fs.String("addr", envOr("PIANMU_DEEPLINK_ADDR", defaultServeAddr()), "listen address")
	syncEvery := fs.String("sync", envOr("PIANMU_DEEPLINK_SYNC", "30m"), "interest sync interval (0 to disable)")
	interval := fs.String("interval", envOr("PIANMU_DEEPLINK_INTERVAL", "12s"), "worker interval between jobs")
	_ = fs.Parse(args)

	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	qdb, err := queue.Open(filepath.Join(*dataDir, "deeplink.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer qdb.Close()

	var pdb *pianmudb.DB
	if *pianmuPath != "" {
		pdb, err = pianmudb.Open(*pianmuPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "open pianmu:", err)
			return 1
		}
		defer pdb.Close()
	}

	srv, err := web.New(qdb, pdb, *dataDir, web.PublicMode())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if every, err := time.ParseDuration(*syncEvery); err == nil && every > 0 {
		srv.StartInterestSync(every)
		log.Printf("interest sync every %s", every)
	}
	jobEvery, err := time.ParseDuration(*interval)
	if err != nil || jobEvery <= 0 {
		jobEvery = 12 * time.Second
	}
	stopWorker := make(chan struct{})
	defer close(stopWorker)
	wk := &worker.Runner{Queue: qdb, Pianmu: pdb, Interval: jobEvery}
	go wk.Start(stopWorker)
	srv.Worker = wk
	log.Printf("deeplink serve on http://%s (public=%v pianmu=%v interval=%s)", *addr, web.PublicMode(), pdb != nil, jobEvery)
	if err := http.ListenAndServe(*addr, srv.Handler()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
