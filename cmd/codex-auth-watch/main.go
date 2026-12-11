package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/friddle-self-recursive-agent/connectops-codex/codex"
)

func main() {
	once := flag.Bool("once", false, "执行一次同步检查后退出")
	authFile := flag.String("auth-file", codex.DefaultAuthFile(), "Codex 授权文件路径")
	interval := flag.Duration("interval", 2*time.Second, "授权文件轮询间隔")
	flag.Parse()
	if flag.NArg() != 0 || *interval <= 0 {
		fmt.Fprintln(os.Stderr, "用法: codex-auth-watch [--once] [--auth-file PATH] [--interval DURATION]")
		os.Exit(2)
	}

	watcher := codex.NewWatcher(codex.Config{AuthFile: *authFile})
	if *once {
		synced, err := watcher.SyncOnce()
		if err != nil {
			log.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(map[string]bool{"synced": synced}); err != nil {
			log.Fatal(err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if _, err := watcher.SyncOnce(); err != nil {
			log.Print(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
