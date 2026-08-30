package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"pianmu/internal/index"
	"pianmu/internal/store"
	"pianmu/internal/web"
)

func main() {
	addr := env("PIANMU_ADDR", defaultAddr())
	dataDir := env("PIANMU_DATA", "./data")
	baseURL := env("PIANMU_INDEX_URL", "https://tvv.tw/https://raw.githubusercontent.com/xiaoyaDev/data/main")

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dataDir, "pianmu.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	if uzip := filepath.Join(dataDir, "update.zip"); fileExists(uzip) {
		if n, err := index.ImportUpdateZip(uzip, st); err != nil {
			log.Printf("reload shares: %v", err)
		} else {
			log.Printf("shares %d", n)
		}
	}

	srv, err := web.New(st, index.NewFetcher(baseURL), dataDir)
	if err != nil {
		log.Fatal(err)
	}

	srv.StartAutoRefresh()

	go func() {
		n, _ := st.Count()
		if n == 0 {
			log.Print("empty index, first refresh")
			srv.RefreshAsync()
		}
	}()

	log.Printf("pianmu listening on %s", addr)
	httpSrv := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(httpSrv.ListenAndServe())
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Windows 本机只绑回环，避免每次 go run 编出新 exe 都弹防火墙。
// iStoreOS / Linux 默认仍是 :8787。要本机对局域网开放时设 PIANMU_ADDR=:8787。
func defaultAddr() string {
	if runtime.GOOS == "windows" {
		return "127.0.0.1:8787"
	}
	return ":8787"
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
