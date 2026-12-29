//go:build windows

package main

import (
	"log/slog"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/folderpick"
)

// attachFolderPicker 讓主視窗首頁能開系統的資料夾選擇視窗（新建會話、設定頁、首次設定精靈的目錄欄位）。
// 桌面視窗一定連到本程式啟動的本機伺服器，選到的資料夾就在伺服器這台電腦上；
// 從其他電腦的瀏覽器或 Telegram 連進來的頁面沒有 bridge，維持手動輸入。
// 回傳值給 RawMessageHandler 使用：訊息屬於本功能時處理並回傳 true。
func attachFolderPicker(app *application.App, window *application.WebviewWindow, homeURL func() string) func(application.Window, string, *application.OriginInfo) bool {
	picker := folderpick.New(homeURL,
		func(dir string) (string, error) {
			path, err := app.Dialog.OpenFile().
				CanChooseFiles(false).
				CanChooseDirectories(true).
				CanCreateDirectories(true).
				SetTitle("選擇資料夾").
				SetDirectory(dir).
				AttachToWindow(window).
				PromptForSingleSelection()
			// Wails 的取消錯誤在 internal 套件裡，只能比對訊息（cfd.ErrorCancelled = "cancelled by user"）。
			if (err != nil && strings.Contains(err.Error(), "cancelled by user")) || (err == nil && (path == "" || path == ".")) {
				return "", folderpick.ErrCancelled
			}
			return path, err
		},
		func(r folderpick.Result) {
			js := folderpick.ResultScript(r)
			application.InvokeAsync(func() { window.ExecJS(js) })
		},
	)
	picker.ShowFiles = func(multiple bool) ([]string, error) {
		d := app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("選擇檔案").AttachToWindow(window)
		var paths []string
		var err error
		if multiple {
			paths, err = d.PromptForMultipleSelection()
		} else {
			var path string
			if path, err = d.PromptForSingleSelection(); path != "" && path != "." {
				paths = []string{path}
			}
		}
		if err != nil && strings.Contains(err.Error(), "cancelled by user") {
			return nil, folderpick.ErrCancelled
		}
		return paths, err
	}
	elevated := windows.GetCurrentProcessToken().IsElevated()
	// 每次導航完成後注入；腳本只在首頁（頂層、本機 origin、路徑 "/"）安裝 bridge。
	window.RegisterHook(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		window.ExecJS(folderpick.BridgeScript(originOf(homeURL())))
		if elevated {
			window.ExecJS(folderpick.FileInputScript)
		}
	})
	return func(w application.Window, msg string, origin *application.OriginInfo) bool {
		if !folderpick.IsMessage(msg) {
			return false
		}
		in := folderpick.Inbound{Message: msg, Window: w.Name()}
		if origin != nil {
			in.Origin, in.TopOrigin = origin.Origin, origin.TopOrigin
		}
		go func() {
			if err := picker.Handle(in); err != nil {
				slog.Debug("資料夾選擇: " + err.Error())
			}
		}()
		return true
	}
}
