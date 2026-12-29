//go:build windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// frameReadyScript 告訴首頁這個視窗沒有系統外框，要自己畫標題列（internal/static/js/desktop-frame.js）。
const frameReadyScript = `window.dispatchEvent(new Event("desktop-frame"))`

// handleFrame 處理自製標題列的按鈕；拖曳與縮放由 Wails 自己處理。
// 不驗證來源：最多只能最小化、放大或收到系統匣，和使用者自己按一樣。
func handleFrame(w application.Window, msg string) bool {
	switch msg {
	case "window:minimise":
		w.Minimise()
	case "window:maximise":
		w.ToggleMaximise()
	case "window:close":
		w.Close()
	default:
		return false
	}
	return true
}
