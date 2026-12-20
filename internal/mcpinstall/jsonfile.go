package mcpinstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// orderedObject 是保留鍵順序的 JSON 物件。改寫使用者的設定檔時不打亂原本的順序。
type orderedObject struct {
	keys []string
	vals map[string]json.RawMessage
}

func newOrderedObject() *orderedObject {
	return &orderedObject{vals: map[string]json.RawMessage{}}
}

func (o *orderedObject) set(k string, v json.RawMessage) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = v
}

var errNotObject = errors.New("設定檔最外層不是 JSON 物件")

// parseOrderedObject 解析一個 JSON 物件；空白內容視為空物件。
func parseOrderedObject(data []byte) (*orderedObject, error) {
	o := newOrderedObject()
	if len(bytes.TrimSpace(data)) == 0 {
		return o, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errNotObject
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errNotObject
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		o.set(key, raw)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("JSON 物件後面還有多餘內容")
	}
	return o, nil
}

func (o *orderedObject) encode() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := marshalNoEscape(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(o.vals[k])
	}
	buf.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, buf.Bytes(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// marshalNoEscape 不把 < > & 轉成 \u003c 之類，讓網址保持原樣。
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func jsonEntry(format, url, token string) any {
	headers := map[string]string{"Authorization": "Bearer " + token}
	switch format {
	case formatClaude:
		return struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}{"http", url, headers}
	case formatServerURL:
		return struct {
			ServerURL string            `json:"serverUrl"`
			Headers   map[string]string `json:"headers"`
		}{url, headers}
	default:
		return struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}{url, headers}
	}
}

// jsonUpsert 在 mcpServers 底下新增或取代 name 這一筆，其他內容不動。
func jsonUpsert(orig []byte, name string, entry any) ([]byte, bool, error) {
	top, err := parseOrderedObject(orig)
	if err != nil {
		return nil, false, fmt.Errorf("原設定檔不是有效的 JSON，沒有修改：%w", err)
	}
	servers := newOrderedObject()
	if raw, ok := top.vals["mcpServers"]; ok && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		servers, err = parseOrderedObject(raw)
		if err != nil {
			return nil, false, fmt.Errorf("原設定檔的 mcpServers 不是物件，沒有修改：%w", err)
		}
	}
	_, replaced := servers.vals[name]
	eb, err := marshalNoEscape(entry)
	if err != nil {
		return nil, false, err
	}
	servers.set(name, eb)
	sb, err := servers.encode()
	if err != nil {
		return nil, false, err
	}
	top.set("mcpServers", bytes.TrimSpace(sb))
	out, err := top.encode()
	if err != nil {
		return nil, false, err
	}
	return out, replaced, nil
}

func jsonHasServer(data []byte, name string) (bool, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return false, nil
	}
	var top struct {
		McpServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &top); err != nil {
		return false, err
	}
	_, ok := top.McpServers[name]
	return ok, nil
}
