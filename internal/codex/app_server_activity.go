package codex

import (
	"encoding/json"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/media"
)

func appServerReasoningText(item *appServerItemPayload) string {
	if item == nil {
		return "思考中…"
	}
	var parts []string
	for _, part := range append(append([]string{}, item.Summary...), item.Content...) {
		if text := strings.TrimSpace(part); text != "" {
			parts = append(parts, text)
		}
	}
	if text := strings.Join(parts, "\n"); text != "" {
		return text
	}
	if text := strings.TrimSpace(item.Text); text != "" {
		return text
	}
	return "思考中…"
}

// appServerItemImages 取出看圖、MCP 工具與產生圖片帶回的圖，回傳要接進回覆的 markdown。
func appServerItemImages(item *appServerItemPayload, images *media.TurnImages) string {
	switch item.Type {
	case "imageView":
		return images.File(item.Path)
	case "imageGeneration":
		if text := images.File(item.SavedPath); text != "" {
			return text
		}
		var data string
		if json.Unmarshal(item.Result, &data) != nil || data == "" {
			return ""
		}
		return images.Base64(data)
	case "mcpToolCall":
		var result struct {
			Content []struct {
				Type string `json:"type"`
				Data string `json:"data"`
			} `json:"content"`
		}
		if json.Unmarshal(item.Result, &result) != nil {
			return ""
		}
		var out strings.Builder
		for _, block := range result.Content {
			if block.Type == "image" {
				out.WriteString(images.Base64(block.Data))
			}
		}
		return out.String()
	}
	return ""
}

func appServerItemActivity(item *appServerItemPayload) string {
	if item == nil {
		return ""
	}
	label, detail := ActivityLabel(appServerItemExecType(item.Type)), ""
	switch item.Type {
	case "commandExecution", "command_execution":
		detail = item.Command
	case "webSearch", "web_search":
		detail = item.Query
	case "fileChange", "file_change":
		var paths []string
		for _, change := range item.Changes {
			if change.Path != "" {
				paths = append(paths, change.Path)
			}
		}
		detail = strings.Join(paths, ", ")
	case "mcpToolCall", "mcp_tool_call":
		if item.Tool != "" {
			name := item.Tool
			if item.Server != "" {
				name = item.Server + "/" + name
			}
			return agent.ToolActivity(name, item.Arguments)
		}
		return "呼叫工具"
	case "todoList", "todo_list":
		for _, todo := range item.Items {
			if !todo.Completed {
				return "進行中：" + todo.Text
			}
		}
		return ""
	case "reasoning":
		return ""
	}
	if detail != "" {
		return label + "：" + detail
	}
	return label
}

func appServerItemExecType(itemType string) string {
	switch itemType {
	case "commandExecution":
		return "command_execution"
	case "webSearch":
		return "web_search"
	case "fileChange":
		return "file_change"
	case "mcpToolCall":
		return "mcp_tool_call"
	default:
		return itemType
	}
}
