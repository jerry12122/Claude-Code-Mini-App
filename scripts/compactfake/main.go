// 本機假 CLI（支援 claude 與 agy）：只依 COMPACT_FAKE 吐 stream-json，不連線供應商。
package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// readPrompt 讀第一則輸入。stream-json 只取第一行 user 訊息，不必等 stdin 關閉。
func readPrompt(r io.Reader) []byte {
	br := bufio.NewReader(r)
	line, err := br.ReadBytes('\n')
	if err != nil && len(line) == 0 {
		rest, _ := io.ReadAll(br)
		return rest
	}
	trim := strings.TrimSpace(string(line))
	if strings.HasPrefix(trim, "{") {
		var msg struct {
			Type    string `json:"type"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(trim), &msg) == nil && msg.Type == "user" {
			go io.Copy(io.Discard, br)
			return []byte(msg.Message.Content)
		}
	}
	rest, _ := io.ReadAll(br)
	return append(line, rest...)
}

func main() {
	prompt := readPrompt(os.Stdin)
	if path := os.Getenv("COMPACT_FAKE_LOG"); path != "" {
		_ = os.WriteFile(path, append(append([]byte{}, prompt...), '\n'), 0o644)
	}
	resume := ""
	conversation := ""
	isAGY := false
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		if args[i] == "--resume" && i+1 < len(args) {
			resume = args[i+1]
		}
		if args[i] == "--conversation" && i+1 < len(args) {
			conversation = args[i+1]
			isAGY = true
		}
	}
	write := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	mode := os.Getenv("COMPACT_FAKE")
	if mode == "" {
		mode = "success"
	}

	if isAGY {
		convID := conversation
		if convID == "" {
			convID = resume
		}
		write(map[string]any{
			"event":           "init",
			"conversation_id": convID,
		})
		stepConvID := convID
		if mode == "wrongid" {
			stepConvID = "other-session"
		}
		if mode == "success" || mode == "exit" {
			write(map[string]any{
				"event": "step_update",
				"step_update": map[string]any{
					"state":           "DONE",
					"conversation_id": stepConvID,
					"step_type":       "checkpoint",
					"step_index":      13,
				},
			})
		} else if mode == "active" {
			write(map[string]any{
				"event": "step_update",
				"step_update": map[string]any{
					"state":           "ACTIVE",
					"conversation_id": stepConvID,
					"step_type":       "checkpoint",
					"step_index":      13,
				},
			})
		}
		resStatus := "SUCCESS"
		if mode == "error" {
			resStatus = "ERROR"
		}
		write(map[string]any{
			"event": "result",
			"result": map[string]any{
				"status":          resStatus,
				"conversation_id": stepConvID,
				"response":        "summary secret",
			},
		})
		if mode == "exit" {
			os.Exit(2)
		}
		return
	}

	if mode == "success" || mode == "exit" {
		write(map[string]string{"type": "system", "subtype": "compact_boundary", "session_id": resume})
	}
	write(map[string]any{
		"type": "result", "subtype": "success", "is_error": false,
		"session_id": resume, "result": "summary secret",
	})
	if mode == "exit" {
		os.Exit(2)
	}
}
