package codex

import "encoding/json"

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcErrorObj    `json:"error,omitempty"`
}

type rpcErrorObj struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type initializeParams struct {
	ClientInfo   clientInfoPayload   `json:"clientInfo"`
	Capabilities capabilitiesPayload `json:"capabilities"`
}

type clientInfoPayload struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type capabilitiesPayload struct {
	ExperimentalAPI bool `json:"experimentalApi"`
}

type threadStartParams struct {
	Model                 string `json:"model,omitempty"`
	CWD                   string `json:"cwd,omitempty"`
	ApprovalPolicy        string `json:"approvalPolicy"`
	Sandbox               string `json:"sandbox,omitempty"`
	DeveloperInstructions string `json:"developerInstructions,omitempty"`
}

type threadResumeParams struct {
	ThreadID              string `json:"threadId"`
	Model                 string `json:"model,omitempty"`
	CWD                   string `json:"cwd,omitempty"`
	ApprovalPolicy        string `json:"approvalPolicy"`
	Sandbox               string `json:"sandbox,omitempty"`
	DeveloperInstructions string `json:"developerInstructions,omitempty"`
	ExcludeTurns          bool   `json:"excludeTurns"`
}

type threadForkParams struct {
	ThreadID              string         `json:"threadId"`
	Model                 string         `json:"model,omitempty"`
	CWD                   string         `json:"cwd,omitempty"`
	Ephemeral             bool           `json:"ephemeral"`
	ApprovalPolicy        string         `json:"approvalPolicy"`
	Sandbox               string         `json:"sandbox"`
	DeveloperInstructions string         `json:"developerInstructions,omitempty"`
	ExcludeTurns          bool           `json:"excludeTurns"`
	Config                map[string]any `json:"config"`
}

type sandboxPolicy struct {
	Type string `json:"type"`
}

type configReadParams struct {
	CWD            string `json:"cwd,omitempty"`
	ExcludeOrigins bool   `json:"excludeOrigins"`
}

type configReadResult struct {
	Config struct {
		Model                string `json:"model"`
		ModelReasoningEffort string `json:"model_reasoning_effort"`
		// 只取名稱：側問要逐一關掉。內容可能含密鑰，不解析。
		MCPServers map[string]json.RawMessage `json:"mcp_servers"`
	} `json:"config"`
}

type turnInterruptParams struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

type threadSessionResult struct {
	Thread struct {
		ID string `json:"id"`
	} `json:"thread"`
	Model          string          `json:"model"`
	CWD            string          `json:"cwd"`
	ApprovalPolicy string          `json:"approvalPolicy"`
	Sandbox        json.RawMessage `json:"sandbox"`
}

type collaborationModePayload struct {
	Mode     string                    `json:"mode"`
	Settings collaborationModeSettings `json:"settings"`
}

type collaborationModeSettings struct {
	Model                 string  `json:"model"`
	ReasoningEffort       *string `json:"reasoning_effort"`
	DeveloperInstructions *string `json:"developer_instructions"`
}

type turnStartParams struct {
	ThreadID          string                    `json:"threadId"`
	Input             []turnInputTextItem       `json:"input"`
	Model             string                    `json:"model,omitempty"`
	Effort            string                    `json:"effort,omitempty"`
	ApprovalPolicy    string                    `json:"approvalPolicy,omitempty"`
	SandboxPolicy     *sandboxPolicy            `json:"sandboxPolicy,omitempty"`
	CollaborationMode *collaborationModePayload `json:"collaborationMode,omitempty"`
}

// turnSteerParams 對應官方 TurnSteerParams：expectedTurnId 必須是目前進行中的回合。
type turnSteerParams struct {
	ThreadID       string              `json:"threadId"`
	Input          []turnInputTextItem `json:"input"`
	ExpectedTurnID string              `json:"expectedTurnId"`
}

type turnSteerResult struct {
	TurnID string `json:"turnId"`
}

type turnInputTextItem struct {
	Type         string `json:"type"`
	Text         string `json:"text"`
	TextElements []any  `json:"text_elements"`
}

type turnStartResult struct {
	Turn struct {
		ID string `json:"id"`
	} `json:"turn"`
}

type threadSettingsUpdateParams struct {
	ThreadID          string                    `json:"threadId"`
	CollaborationMode *collaborationModePayload `json:"collaborationMode"`
}

type threadSettingsUpdatedParams struct {
	ThreadID       string `json:"threadId"`
	ThreadSettings struct {
		CollaborationMode struct {
			Mode string `json:"mode"`
		} `json:"collaborationMode"`
	} `json:"threadSettings"`
}
