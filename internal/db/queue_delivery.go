package db

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

// ApplyIdleDelivery 只在即將取出佇列時呼叫。逐筆回傳第一則且不寫批次；
// 一起送把當時連續、可併批的前綴（不分來源，派工除外）做成既有批次。超限不截斷、不消耗。
func (db *DB) ApplyIdleDelivery(ctx context.Context, sessionID string) (QueuedMessage, error) {
	items, err := db.ListQueuedMessages(sessionID)
	if err != nil || len(items) == 0 {
		return QueuedMessage{}, err
	}
	settings, err := db.GetGeneralSettings()
	if err != nil {
		return QueuedMessage{}, err
	}
	if items[0].BatchID != "" {
		if settings.QueueDelivery != QueueDeliveryBatch {
			return items[0], nil
		}
		return db.absorbIntoHeadBatch(ctx, sessionID, items)
	}
	if settings.QueueDelivery != QueueDeliveryBatch {
		return items[0], nil
	}
	prefix := idleBatchPrefix(items)
	if len(prefix) < 2 {
		return items[0], nil
	}
	size := 0
	for _, item := range prefix {
		size += len(item.Content)
	}
	if len(prefix) > 100 || size > 16<<20 {
		return QueuedMessage{}, ErrQueueBatchInvalid
	}
	batch := make([]QueueBatchItem, len(prefix))
	rows := make([]queueBatchRow, len(prefix))
	for i := range prefix {
		text := prefix[i].Content
		batch[i] = QueueBatchItem{ID: prefix[i].ID, Previous: &text}
		rows[i] = queueBatchRow{Author: prefix[i].Author, Source: prefix[i].SourceSessionID}
	}
	roomID := strings.TrimPrefix(roomOnlyAuthor(rows), RoomUserAuthorPrefix)
	id, err := db.ScheduleQueueBatch(ctx, roomID, sessionID, "idle-"+uuid.NewString(), batch)
	if err != nil {
		return QueuedMessage{}, err
	}
	again, err := db.ListQueuedMessages(sessionID)
	if err != nil {
		return QueuedMessage{}, err
	}
	if len(again) == 0 || again[0].ID != prefix[0].ID || again[0].BatchID != id {
		return QueuedMessage{}, ErrQueueBatchConflict
	}
	return again[0], nil
}

func idleBatchPrefix(items []QueuedMessage) []QueuedMessage {
	for i, item := range items {
		// ID <= 0 是額度自動繼續插到佇列最前的原訊息，批次 API 不收，讓它單獨送。
		if item.ID <= 0 || item.BatchID != "" || !queueBatchEligible("", item.Author, item.SourceSessionID) {
			return items[:i]
		}
	}
	return items
}

// absorbIntoHeadBatch 讓開頭已安排的會話批次在真正取出時，把緊接其後、可併批的新訊息一起帶走，
// 使用者不必先取消批次再重排。只處理會話範圍（room_id 空）且非額度自動繼續的批次；
// 工作室批次、額度重跑批次、合併後超限時都維持原批次單獨送。取消舊批與建立新批在同一筆交易。
func (db *DB) absorbIntoHeadBatch(ctx context.Context, sessionID string, items []QueuedMessage) (QueuedMessage, error) {
	head := items[0]
	n := 0
	for n < len(items) && items[n].BatchID == head.BatchID {
		if items[n].ID <= 0 || !queueBatchEligible("", items[n].Author, items[n].SourceSessionID) {
			return head, nil
		}
		n++
	}
	rest := idleBatchPrefix(items[n:])
	if len(rest) == 0 {
		return head, nil
	}
	merged := append(append([]QueuedMessage(nil), items[:n]...), rest...)
	size := 0
	for _, item := range merged {
		size += len(item.Content)
	}
	if len(merged) > 100 || size > 16<<20 {
		return head, nil
	}
	batch := make([]QueueBatchItem, len(merged))
	for i := range merged {
		text := merged[i].Content
		batch[i] = QueueBatchItem{ID: merged[i].ID, Previous: &text}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return QueuedMessage{}, err
	}
	defer tx.Rollback()
	var roomID, requestID, state string
	if err := tx.QueryRowContext(ctx, `SELECT room_id,request_id,state FROM queue_batches WHERE id=? AND session_id=?`, head.BatchID, sessionID).Scan(&roomID, &requestID, &state); err != nil {
		return QueuedMessage{}, err
	}
	if roomID != "" || state != "pending" || strings.HasPrefix(requestID, "quota-") {
		return head, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE queued_messages SET batch_id='' WHERE session_id=? AND batch_id=?`, sessionID, head.BatchID); err != nil {
		return QueuedMessage{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE queue_batches SET state='cancelled' WHERE id=?`, head.BatchID); err != nil {
		return QueuedMessage{}, err
	}
	id, err := scheduleQueueBatchTx(ctx, tx, "", sessionID, "idle-"+uuid.NewString(), batch)
	if err != nil {
		return QueuedMessage{}, err
	}
	if err := tx.Commit(); err != nil {
		return QueuedMessage{}, err
	}
	again, err := db.ListQueuedMessages(sessionID)
	if err != nil {
		return QueuedMessage{}, err
	}
	if len(again) == 0 || again[0].ID != head.ID || again[0].BatchID != id {
		return QueuedMessage{}, ErrQueueBatchConflict
	}
	return again[0], nil
}
