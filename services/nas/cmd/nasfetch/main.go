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

	"pianmu-nas/internal/queue"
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

环境变量:
  ALIYUNPAN_CONFIG_DIR   官方 CLI 配置目录（含 aliyunpan_config.json）
  PIANMU_NAS_BIN         官方 aliyunpan 二进制
  PIANMU_NAS_SAVE_DIR    极空间本地落盘目录
  PIANMU_NAS_PAN_DIR     云盘父目录，默认 /新影视资源库小能储存文件夹
  PIANMU_NAS_ADDR        监听地址
  PIANMU_NAS_DATA        队列数据库目录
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
	data := fs.String("data", envOr("PIANMU_NAS_DATA", "./data"), "queue dir")
	bin := fs.String("bin", envOr("PIANMU_NAS_BIN", ""), "aliyunpan binary")
	configDir := fs.String("config-dir", envOr("ALIYUNPAN_CONFIG_DIR", ""), "aliyunpan config dir")
	panDir := fs.String("pan-dir", envOr("PIANMU_NAS_PAN_DIR", "/新影视资源库小能储存文件夹"), "cloud dest parent")
	saveDir := fs.String("save-dir", envOr("PIANMU_NAS_SAVE_DIR", ""), "local NAS dest")
	_ = fs.Parse(args)

	if *configDir == "" {
		fmt.Fprintln(os.Stderr, "need ALIYUNPAN_CONFIG_DIR / -config-dir")
		return 2
	}
	if *bin == "" {
		fmt.Fprintln(os.Stderr, "need PIANMU_NAS_BIN / -bin")
		return 2
	}
	if *saveDir == "" {
		fmt.Fprintln(os.Stderr, "need PIANMU_NAS_SAVE_DIR / -save-dir")
		return 2
	}

	q, err := queue.Open(filepath.Join(*data, "nas.db"))
	if err != nil {
		log.Print(err)
		return 1
	}
	defer q.Close()

	wk := &worker.Worker{Q: q, Cfg: worker.Config{
		Bin:       *bin,
		ConfigDir: *configDir,
		PanDir:    *panDir,
		SaveDir:   *saveDir,
	}}
	go wk.Loop()

	srv, err := web.New(q, wk, *panDir, *saveDir)
	if err != nil {
		log.Print(err)
		return 1
	}
	hs := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 8 * time.Second,
	}
	log.Printf("nasfetch listening %s pan=%s save=%s", *addr, *panDir, *saveDir)
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Print(err)
		return 1
	}
	return 0
}
