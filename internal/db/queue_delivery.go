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
	if items[0].BatchID != "" {
		return items[0], nil
	}
	settings, err := db.GetGeneralSettings()
	if err != nil {
		return QueuedMessage{}, err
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
