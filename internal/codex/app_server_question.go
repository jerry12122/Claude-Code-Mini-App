package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

const nativeQuestionTimeout = 10 * time.Minute
const maxSecretTurnOutput = 4 * 1024 * 1024

type nativeQuestionRequest struct {
	ThreadID  string           `json:"threadId"`
	TurnID    string           `json:"turnId"`
	ItemID    string           `json:"itemId"`
	Blocking  *bool            `json:"isBlocking"`
	Questions []agent.Question `json:"questions"`
}

type nativeQuestionReply struct {
	values map[string][]string
	err    error
}

type nativePendingQuestion struct {
	id      json.RawMessage
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	result  nativeQuestionReply
	request nativeQuestionRequest
}

func nativeRequestKey(id json.RawMessage) (string, bool) {
	if len(id) == 0 {
		return "", false
	}
	if id[0] == '"' {
		var value string
		if err := json.Unmarshal(id, &value); err != nil {
			return "", false
		}
		return "s:" + value, true
	}
	n, err := strconv.ParseInt(string(id), 10, 64)
	return "i:" + strconv.FormatInt(n, 10), err == nil
}

func (st *appServerTurnState) startQuestion(ctx context.Context, client *appServerClient, msg rpcMessage, ask func(context.Context, []agent.Question) (map[string][]string, error)) error {
	reject := func(text string) error {
		if _, ok := nativeRequestKey(msg.ID); ok {
			_ = client.replyError(msg.ID, appServerErrUnsupportedCode, text)
		}
		return errors.New(text)
	}
	if ask == nil {
		return reject("codex app-server: requestUserInput is unsupported without question callback")
	}
	id, ok := nativeRequestKey(msg.ID)
	if !ok {
		return errors.New("Codex 問答的 RPC ID 格式不支援")
	}
	var req nativeQuestionRequest
	if err := json.Unmarshal(msg.Params, &req); err != nil || req.ThreadID != st.threadID || req.TurnID != st.turnID || req.ItemID == "" {
		return reject("Codex 問答的執行緒、回合或項目無效")
	}
	if req.Blocking == nil || !*req.Blocking {
		return reject("Codex 目前只支援會暫停回合的問答")
	}
	// 同一個 RPC 最多只能回覆一次，即使子程序重送不同項目。
	if st.question != nil || st.questionIDs[id] {
		return errors.New("Codex 問答請求重疊或重複")
	}
	if !validNativeQuestions(req.Questions) {
		return reject("Codex 問答的題數、題目或選項格式不支援")
	}
	for _, q := range req.Questions {
		if st.redact(q.ID) != q.ID || st.redact(q.Header) != q.Header || st.redact(q.Question) != q.Question ||
			slices.ContainsFunc(q.Options, func(o agent.QuestionOption) bool {
				return st.redact(o.Label) != o.Label || st.redact(o.Description) != o.Description
			}) {
			return reject("Codex 問題含有先前的機密回答")
		}
	}
	st.questionIDs[id] = true
	qctx, cancel := context.WithTimeout(ctx, nativeQuestionTimeout)
	q := &nativePendingQuestion{id: msg.ID, ctx: qctx, cancel: cancel, done: make(chan struct{}), request: req}
	st.question = q
	go func() {
		defer close(q.done)
		q.result.values, q.result.err = ask(qctx, req.Questions)
	}()
	return nil
}

func validNativeQuestions(questions []agent.Question) bool {
	if len(questions) == 0 || len(questions) > 3 {
		return false
	}
	seen := map[string]bool{}
	valid := func(s string) bool { return len(s) <= agent.QuestionMaxBytes && utf8.ValidString(s) }
	for _, q := range questions {
		if !valid(q.ID) || !valid(q.Header) || !valid(q.Question) || strings.TrimSpace(q.ID) == "" || strings.TrimSpace(q.Question) == "" || seen[q.ID] {
			return false
		}
		seen[q.ID] = true
		if q.Options != nil && (len(q.Options) == 0 || len(q.Options) > 4) {
			return false
		}
		labels := map[string]bool{}
		for _, option := range q.Options {
			if !valid(option.Label) || !valid(option.Description) || strings.TrimSpace(option.Label) == "" || labels[option.Label] {
				return false
			}
			labels[option.Label] = true
		}
	}
	return true
}

func (st *appServerTurnState) clearQuestion() {
	if q := st.question; q != nil {
		q.cancel()
		<-q.done
		st.question = nil
	}
}

func (st *appServerTurnState) resolveQuestion(raw json.RawMessage) {
	if st.question == nil {
		return
	}
	var p struct {
		ThreadID  string          `json:"threadId"`
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID != st.threadID {
		return
	}
	id, ok := nativeRequestKey(p.RequestID)
	expected, _ := nativeRequestKey(st.question.id)
	if ok && id == expected {
		st.clearQuestion()
	}
}

func (st *appServerTurnState) sendQuestionAnswer(client *appServerClient) error {
	q := st.question
	defer st.clearQuestion()
	if err := q.ctx.Err(); err != nil {
		return err
	}
	if q.result.err != nil {
		return errors.New("Codex 問答通道已結束")
	}
	type answer struct {
		Answers []string `json:"answers"`
	}
	values := make(map[string]answer, len(q.request.Questions))
	if len(q.result.values) != len(q.request.Questions) {
		return errors.New("Codex 問答缺少必要回答")
	}
	for _, question := range q.request.Questions {
		parts := q.result.values[question.ID]
		if len(parts) != 1 || len(parts[0]) > agent.QuestionMaxBytes || !utf8.ValidString(parts[0]) || strings.TrimSpace(parts[0]) == "" {
			return errors.New("Codex 問答的回答格式無效")
		}
		if question.Options != nil && !question.IsOther && !slices.ContainsFunc(question.Options, func(o agent.QuestionOption) bool { return o.Label == parts[0] }) {
			return errors.New("Codex 問答含無效選項")
		}
		if question.IsSecret {
			st.secrets = append(st.secrets, parts[0])
		}
		values[question.ID] = answer{Answers: parts}
	}
	if err := q.ctx.Err(); err != nil {
		return err
	}
	if err := client.writeJSONBounded(q.ctx, map[string]any{"id": q.id, "result": map[string]any{"answers": values}}); err != nil {
		return fmt.Errorf("無法送出 Codex 問答回覆：%w", err)
	}
	return nil
}

func (st *appServerTurnState) redact(text string) string {
	for _, secret := range st.secrets {
		text = strings.ReplaceAll(text, secret, "[已隱藏]")
	}
	return text
}

func (st *appServerTurnState) emit(cb agent.EventCallback, event agent.Event) {
	if len(st.secrets) > 0 && event.Type == agent.EventDelta {
		// ponytail: 暫存機密回答後的文字，避免跨 delta 的回顯漏網；超過 4 MiB 結束本輪。
		if st.secretOutput.Len()+len(event.Text) > maxSecretTurnOutput {
			st.lastErrMsg = "Codex 問答的回覆超過安全輸出上限"
			return
		}
		st.secretOutput.WriteString(event.Text)
		return
	}
	event.Text = st.redact(event.Text)
	cb(event)
}
