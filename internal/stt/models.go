package stt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	modelsTTL     = 24 * time.Hour
	modelsRetry   = time.Minute     // 剛失敗過就先別再抓，不讓每次辨識都多等
	modelsTimeout = 3 * time.Second // 清單只影響詞彙怎麼送，不值得讓辨識久等
)

// Model 是 OpenRouter 的一個轉錄模型。Keyterms 是可接受的詞彙數，0 代表不支援。
type Model struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Keyterms int    `json:"keyterms"`
}

type modelCache struct {
	mu   sync.Mutex
	list []Model
	next time.Time // 在這之前不再抓
}

// Models 回傳 OpenRouter 公開的轉錄模型清單，保留一天；抓不到新的就繼續用舊的。
func (c *Client) Models(ctx context.Context) ([]Model, error) {
	c.models.mu.Lock()
	defer c.models.mu.Unlock()
	if now := c.now(); !now.Before(c.models.next) {
		if list, err := c.fetchModels(ctx); err == nil {
			c.models.list, c.models.next = list, now.Add(modelsTTL)
		} else {
			c.models.next = now.Add(modelsRetry)
		}
	}
	if c.models.list == nil {
		return nil, &Error{CodeFailed}
	}
	return c.models.list, nil
}

func (c *Client) fetchModels(ctx context.Context) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ModelsURL, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Data []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Output []struct {
				Parameters struct {
					Keyterms struct {
						Max int `json:"max_items"`
					} `json:"keyterms"`
				} `json:"supported_parameters"`
			} `json:"output_modalities"`
		} `json:"data"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out)
	if err != nil || res.StatusCode != http.StatusOK || len(out.Data) == 0 {
		return nil, &Error{CodeFailed}
	}
	list := make([]Model, 0, len(out.Data))
	for _, m := range out.Data {
		model := Model{ID: m.ID, Name: m.Name}
		for _, o := range m.Output {
			model.Keyterms = max(model.Keyterms, o.Parameters.Keyterms.Max)
		}
		list = append(list, model)
	}
	return list, nil
}

// keyterms 回傳模型可接受的詞彙數；清單拿不到或沒有這個模型時當成不支援，因為不支援的模型會拒絕整個請求。
func (c *Client) keyterms(ctx context.Context, model string) int {
	list, _ := c.Models(ctx)
	for _, m := range list {
		if m.ID == model {
			return m.Keyterms
		}
	}
	return 0
}
