package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/logging"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/server"
)

// shutdownTimeout 是收到 Ctrl-C／SIGTERM 後，等 agent 子程序與進行中回合收尾的上限。
const shutdownTimeout = 10 * time.Second

func main() {
	syncLogs := logging.Init()
	defer syncLogs()

	srv, err := server.Start(context.Background())
	if err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}

	// 收到停止訊號時走正常關閉，才會一併停掉 claude、codex 等子程序。
	// 第二次 Ctrl-C 會因 stop() 還原預設行為而直接結束。
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-sigCtx.Done()
		stop()
		slog.Info("收到停止訊號，正在關閉伺服器並停止進行中的任務")
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			slog.Error(fmt.Sprintf("關閉伺服器: %v", err))
		}
	}()

	waitErr := srv.Wait()
	// Wait 在監聽關閉時就返回；要等關閉流程把子程序停完才能離開，否則行程先結束、子程序又被留下。
	if sigCtx.Err() != nil {
		<-shutdownDone
	}
	if err := waitErr; err != nil {
		slog.Error(fmt.Sprintf("server 結束: %v", err))
		os.Exit(1)
	}
}
