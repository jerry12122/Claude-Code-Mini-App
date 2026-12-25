// Package schedrules 是排程的時間規則：只回答「下一次是什麼時候」，不讀時鐘、不碰資料庫。
package schedrules

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	Once     = "once"
	Daily    = "daily"
	Weekly   = "weekly"
	Interval = "interval"

	// MinIntervalMinutes 是「每 N 分鐘」的下限，避免一個打錯的數字不停燒額度。
	MinIntervalMinutes = 15
)

type Rule struct {
	Kind            string
	RunAt           time.Time // once
	TimeOfDay       string    // daily、weekly："HH:MM"，依 now 的時區解讀
	Weekdays        []int     // weekly：0=週日 … 6=週六
	IntervalMinutes int       // interval
}

// Validate 回傳給使用者看的原因。
func Validate(r Rule, now time.Time) error {
	switch r.Kind {
	case Once:
		if !r.RunAt.After(now) {
			return errors.New("單次排程的時間必須在未來")
		}
	case Daily, Weekly:
		if _, err := time.Parse("15:04", r.TimeOfDay); err != nil {
			return errors.New("時間格式須為 HH:MM")
		}
		if r.Kind == Weekly {
			if len(r.Weekdays) == 0 {
				return errors.New("至少選一個星期")
			}
			for _, d := range r.Weekdays {
				if d < 0 || d > 6 {
					return errors.New("星期須為 0 到 6")
				}
			}
		}
	case Interval:
		if r.IntervalMinutes < MinIntervalMinutes {
			return fmt.Errorf("間隔至少 %d 分鐘", MinIntervalMinutes)
		}
	default:
		return errors.New("不支援的排程類型")
	}
	return nil
}

// Next 回傳嚴格晚於 now 的下一次；沒有下一次（單次已過）回 false。
func Next(r Rule, now time.Time) (time.Time, bool) {
	switch r.Kind {
	case Once:
		if r.RunAt.After(now) {
			return r.RunAt, true
		}
	case Interval:
		if r.IntervalMinutes > 0 {
			return now.Add(time.Duration(r.IntervalMinutes) * time.Minute), true
		}
	case Daily, Weekly:
		clock, err := time.Parse("15:04", r.TimeOfDay)
		if err != nil {
			break
		}
		y, m, d := now.Date()
		for i := range 8 {
			t := time.Date(y, m, d+i, clock.Hour(), clock.Minute(), 0, 0, now.Location())
			if t.After(now) && (r.Kind == Daily || slices.Contains(r.Weekdays, int(t.Weekday()))) {
				return t, true
			}
		}
	}
	return time.Time{}, false
}
