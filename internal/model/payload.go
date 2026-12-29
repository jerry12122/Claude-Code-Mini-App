package model

// Payload 是 WS / sync 用的精簡欄位（對齊 quota.Payload）。
type Payload struct {
	DisplayText string `json:"display_text,omitempty"`
	Source      string `json:"source,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

func (i Info) ToPayload() Payload {
	p := Payload{
		DisplayText: i.DisplayText,
		Source:      string(i.Source),
	}
	if p.DisplayText == "" {
		p.DisplayText = "—"
	}
	return p
}
