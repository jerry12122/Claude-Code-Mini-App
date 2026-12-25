package db

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// MaxScheduleFailures 是連續失敗幾次後自動停用排程。
const MaxScheduleFailures = 3

// Schedule 是一筆對既有會話定時送出指令的設定。時間欄位一律 UTC RFC3339，字串可直接比較先後。
type Schedule struct {
	ID              int64  `json:"id"`
	SessionID       string `json:"session_id"`
	Prompt          string `json:"prompt"`
	Kind            string `json:"kind"`
	RunAt           string `json:"run_at"`
	TimeOfDay       string `json:"time_of_day"`
	Weekdays        []int  `json:"weekdays"`
	IntervalMinutes int    `json:"interval_minutes"`
	FreshContext    bool   `json:"fresh_context"`
	Enabled         bool   `json:"enabled"`
	NextRunAt       string `json:"next_run_at"`
	PendingSince    string `json:"pending_since"`
	LastRunAt       string `json:"last_run_at"`
	LastResult      string `json:"last_result"`
	FailCount       int    `json:"fail_count"`
	CreatedAt       string `json:"created_at"`
}

// ScheduleTime 是排程時間欄位的儲存格式。
func ScheduleTime(t time.Time) string { return t.UTC().Truncate(time.Second).Format(time.RFC3339) }

const scheduleColumns = `id, session_id, prompt, kind, run_at, time_of_day, weekdays, interval_minutes, fresh_context, enabled, next_run_at, pending_since, last_run_at, last_result, fail_count, created_at`

func (db *DB) CreateSchedule(s Schedule) (*Schedule, error) {
	res, err := db.Exec(`INSERT INTO schedules (session_id, prompt, kind, run_at, time_of_day, weekdays, interval_minutes, fresh_context, enabled, next_run_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.SessionID, s.Prompt, s.Kind, s.RunAt, s.TimeOfDay, joinWeekdays(s.Weekdays), s.IntervalMinutes, s.FreshContext, s.Enabled, s.NextRunAt)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return db.GetSchedule(id)
}

// UpdateSchedule 覆寫使用者可編輯的欄位與 next_run_at、fail_count；執行紀錄不動。
func (db *DB) UpdateSchedule(s Schedule) error {
	_, err := db.Exec(`UPDATE schedules SET session_id=?, prompt=?, kind=?, run_at=?, time_of_day=?, weekdays=?, interval_minutes=?, fresh_context=?, enabled=?, next_run_at=?, fail_count=? WHERE id=?`,
		s.SessionID, s.Prompt, s.Kind, s.RunAt, s.TimeOfDay, joinWeekdays(s.Weekdays), s.IntervalMinutes, s.FreshContext, s.Enabled, s.NextRunAt, s.FailCount, s.ID)
	return err
}

func (db *DB) GetSchedule(id int64) (*Schedule, error) {
	list, err := db.querySchedules(db.Query, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, sql.ErrNoRows
	}
	return &list[0], nil
}

func (db *DB) ListSchedules() ([]Schedule, error) {
	return db.querySchedules(db.Query, `ORDER BY id`)
}

// PendingSchedules 是已送出、還沒判定成敗的排程。
func (db *DB) PendingSchedules() ([]Schedule, error) {
	return db.querySchedules(db.Query, `WHERE pending_since != '' ORDER BY id`)
}

func (db *DB) DeleteSchedule(id int64) error {
	res, err := db.Exec(`DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, sql.ErrNoRows)
	}
	return nil
}

// ClaimDueSchedules 取出到期的排程，並在同一筆交易裡先推進下次時間（沒有下一次就停用）。
// 先推進再送出：送到一半當機只會漏一次，不會重複執行。
func (db *DB) ClaimDueSchedules(now time.Time, next func(Schedule) (time.Time, bool)) ([]Schedule, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	due, err := db.querySchedules(tx.Query, `WHERE enabled = 1 AND next_run_at != '' AND next_run_at <= ? ORDER BY next_run_at, id`, ScheduleTime(now))
	if err != nil {
		return nil, err
	}
	for _, s := range due {
		at, enabled := "", false
		if t, ok := next(s); ok {
			at, enabled = ScheduleTime(t), true
		}
		if _, err := tx.Exec(`UPDATE schedules SET next_run_at = ?, enabled = ? WHERE id = ?`, at, enabled, s.ID); err != nil {
			return nil, err
		}
	}
	return due, tx.Commit()
}

// StartScheduleRun 記下已送出，等之後判定成敗。
func (db *DB) StartScheduleRun(id int64, now time.Time) error {
	_, err := db.Exec(`UPDATE schedules SET pending_since = ?, last_run_at = ?, last_result = '執行中' WHERE id = ?`,
		ScheduleTime(now), ScheduleTime(now), id)
	return err
}

// SkipScheduleRun 只記原因；跳過不算失敗。
func (db *DB) SkipScheduleRun(id int64, now time.Time, reason string) error {
	_, err := db.Exec(`UPDATE schedules SET last_run_at = ?, last_result = ? WHERE id = ?`, ScheduleTime(now), "跳過："+reason, id)
	return err
}

// FinishScheduleRun 依錯誤文字結算：空字串歸零失敗次數；連續 MaxScheduleFailures 次停用。
func (db *DB) FinishScheduleRun(id int64, errText string) error {
	if errText == "" {
		_, err := db.Exec(`UPDATE schedules SET pending_since = '', fail_count = 0, last_result = '成功' WHERE id = ?`, id)
		return err
	}
	if r := []rune(errText); len(r) > 300 {
		errText = string(r[:300]) + "…"
	}
	_, err := db.Exec(`UPDATE schedules SET pending_since = '', fail_count = fail_count + 1, last_result = ?,
		enabled = CASE WHEN fail_count + 1 >= ? THEN 0 ELSE enabled END WHERE id = ?`, "失敗："+errText, MaxScheduleFailures, id)
	return err
}

func (db *DB) querySchedules(query func(string, ...any) (*sql.Rows, error), tail string, args ...any) ([]Schedule, error) {
	rows, err := query(`SELECT `+scheduleColumns+` FROM schedules `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		var s Schedule
		var weekdays string
		if err := rows.Scan(&s.ID, &s.SessionID, &s.Prompt, &s.Kind, &s.RunAt, &s.TimeOfDay, &weekdays, &s.IntervalMinutes,
			&s.FreshContext, &s.Enabled, &s.NextRunAt, &s.PendingSince, &s.LastRunAt, &s.LastResult, &s.FailCount, &s.CreatedAt); err != nil {
			return nil, err
		}
		s.Weekdays = splitWeekdays(weekdays)
		out = append(out, s)
	}
	return out, rows.Err()
}

func joinWeekdays(days []int) string {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = strconv.Itoa(d)
	}
	return strings.Join(parts, ",")
}

func splitWeekdays(s string) []int {
	out := []int{}
	for _, part := range strings.Split(s, ",") {
		if d, err := strconv.Atoi(part); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// AbandonPendingSchedules 在啟動時收掉上一個行程沒結算完的執行。
func (db *DB) AbandonPendingSchedules() error {
	_, err := db.Exec(`UPDATE schedules SET pending_since = '', last_result = '結果不明（伺服器重啟）' WHERE pending_since != ''`)
	return err
}

// InterruptScheduleRuns 在回合被停止時結掉這個會話進行中的排程：不算成功也不算失敗。
func (db *DB) InterruptScheduleRuns(sessionID string) error {
	_, err := db.Exec(`UPDATE schedules SET pending_since = '', last_result = '已中斷' WHERE session_id = ? AND pending_since != ''`, sessionID)
	return err
}
