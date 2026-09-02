package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"pianmu-nas/internal/install"
	"pianmu-nas/internal/queue"
	"pianmu-nas/internal/settings"
	"pianmu-nas/internal/web"
	"pianmu-nas/internal/worker"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		os.Exit(runServe(os.Args[2:]))
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `pianmu-nas — 单条转存后用官方 aliyunpan 下载

  nasfetch serve [flags]

环境变量（均可选；未设时读 settings.json 与自动安装 CLI）:
  ALIYUNPAN_CONFIG_DIR   官方 CLI 配置目录
  PIANMU_NAS_BIN         官方 aliyunpan 二进制（优先于自动安装）
  PIANMU_NAS_SAVE_DIR    极空间本地落盘目录
  PIANMU_NAS_PAN_DIR     云盘父目录
  PIANMU_NAS_ADDR        监听地址
  PIANMU_NAS_DATA        数据目录（settings.json、队列、bin/）
`)
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func defaultAddr() string {
	if runtime.GOOS == "windows" {
		return "127.0.0.1:8789"
	}
	return ":8789"
}

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", envOr("PIANMU_NAS_ADDR", defaultAddr()), "listen")
	data := fs.String("data", envOr("PIANMU_NAS_DATA", "./data"), "data dir")
	binFlag := fs.String("bin", envOr("PIANMU_NAS_BIN", ""), "aliyunpan binary")
	configDir := fs.String("config-dir", envOr("ALIYUNPAN_CONFIG_DIR", ""), "aliyunpan config dir")
	panDir := fs.String("pan-dir", envOr("PIANMU_NAS_PAN_DIR", ""), "cloud dest parent")
	saveDir := fs.String("save-dir", envOr("PIANMU_NAS_SAVE_DIR", ""), "local NAS dest")
	_ = fs.Parse(args)

	st := settings.MergeEnv(*data)
	if *configDir != "" {
		st.ConfigDir = *configDir
	}
	if *panDir != "" {
		st.PanDir = *panDir
	}
	if *saveDir != "" {
		st.SaveDir = *saveDir
	}
	if *binFlag != "" {
		st.Bin = *binFlag
	}

	bin := strings.TrimSpace(st.Bin)
	if bin == "" {
		var err error
		bin, err = install.Ensure(*data, false)
		if err != nil {
			log.Printf("cli bootstrap: %v (可在 /settings 安装)", err)
			bin = install.BinPath(*data)
		} else {
			st.Bin = bin
			if strings.TrimSpace(os.Getenv("PIANMU_NAS_BIN")) == "" {
				_ = settings.Save(*data, st)
			}
		}
	} else if _, err := os.Stat(bin); err != nil {
		log.Printf("cli %s missing: %v", bin, err)
	}

	if err := os.MkdirAll(st.ConfigDir, 0o700); err != nil {
		log.Print(err)
		return 1
	}
	if err := os.MkdirAll(st.SaveDir, 0o755); err != nil {
		log.Print(err)
		return 1
	}

	q, err := queue.Open(filepath.Join(*data, "nas.db"))
	if err != nil {
		log.Print(err)
		return 1
	}
	defer q.Close()

	wk := &worker.Worker{Q: q}
	wk.SetConfig(worker.Config{
		Bin:       bin,
		ConfigDir: st.ConfigDir,
		PanDir:    st.PanDir,
		SaveDir:   st.SaveDir,
	})
	go wk.Loop()

	srv, err := web.New(web.Options{DataDir: *data, Q: q, W: wk})
	if err != nil {
		log.Print(err)
		return 1
	}
	hs := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 8 * time.Second,
	}
	log.Printf("nasfetch listening %s data=%s pan=%s save=%s bin=%s", *addr, *data, st.PanDir, st.SaveDir, bin)
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Print(err)
		return 1
	}
	return 0
}
