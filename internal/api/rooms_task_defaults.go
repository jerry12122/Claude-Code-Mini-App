package api

import (
	"encoding/json"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func parseRoomTaskDefaults(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "{}", nil
	}
	return db.NormalizeTaskDefaults(string(raw))
}

func taskDefaultsWorkDir(raw string) string {
	var parsed struct {
		WorkDir string `json:"work_dir"`
	}
	_ = json.Unmarshal([]byte(raw), &parsed)
	return strings.TrimSpace(parsed.WorkDir)
}

func requireTasksWorkDir(mode, defaults string) string {
	if mode == db.RoomModeTasks && taskDefaultsWorkDir(defaults) == "" {
		return "請選擇資料夾"
	}
	return ""
}

func hasTaskDefaults(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}

func (h *RoomsHandler) applyTaskDefaults(c *fiber.Ctx, id string, raw json.RawMessage) error {
	room, err := h.db.GetRoom(id)
	if err != nil {
		return h.writeErr(c, "update", err)
	}
	if room.Mode != db.RoomModeTasks {
		return jsonErr(c, 400, "只有任務空間可以設定預設值")
	}
	defaults, err := parseRoomTaskDefaults(raw)
	if err != nil {
		return jsonErr(c, 400, err.Error())
	}
	if msg := requireTasksWorkDir(room.Mode, defaults); msg != "" {
		return jsonErr(c, 400, msg)
	}
	if err := h.db.SetRoomMode(id, room.Mode, defaults); err != nil {
		return h.writeErr(c, "update", err)
	}
	return nil
}
