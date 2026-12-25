package schedrules

import (
	"testing"
	"time"
)

var tpe = time.FixedZone("TPE", 8*3600)

// 2026-12-21 是週一。
func at(day, hour, min int) time.Time { return time.Date(2026, 12, day, hour, min, 0, 0, tpe) }

func TestNext(t *testing.T) {
	weekly := Rule{Kind: Weekly, TimeOfDay: "09:00", Weekdays: []int{1, 5}}
	daily := Rule{Kind: Daily, TimeOfDay: "00:05"}
	cases := []struct {
		name string
		rule Rule
		now  time.Time
		want time.Time
		ok   bool
	}{
		{"週一到點前", weekly, at(21, 8, 59), at(21, 9, 0), true},
		{"週一剛好到點跳到週五", weekly, at(21, 9, 0), at(25, 9, 0), true},
		{"週五過後跳到下週一", weekly, at(25, 10, 0), at(28, 9, 0), true},
		{"只有今天這一天且已過", Rule{Kind: Weekly, TimeOfDay: "09:00", Weekdays: []int{1}}, at(21, 9, 1), at(28, 9, 0), true},
		{"每天跨日", daily, at(21, 23, 59), at(22, 0, 5), true},
		{"每 N 分鐘從現在起算", Rule{Kind: Interval, IntervalMinutes: 15}, at(21, 8, 0), at(21, 8, 15), true},
		{"單次在未來", Rule{Kind: Once, RunAt: at(22, 1, 0)}, at(21, 0, 0), at(22, 1, 0), true},
		{"單次已過", Rule{Kind: Once, RunAt: at(20, 1, 0)}, at(21, 0, 0), time.Time{}, false},
	}
	for _, c := range cases {
		got, ok := Next(c.rule, c.now)
		if ok != c.ok || !got.Equal(c.want) {
			t.Errorf("%s: got %v %v, want %v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// 時間字串是當地時間：now 帶哪個時區，就用哪個時區解讀。
func TestNextUsesLocationOfNow(t *testing.T) {
	got, _ := Next(Rule{Kind: Daily, TimeOfDay: "09:00"}, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
	if want := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestValidate(t *testing.T) {
	now := at(21, 8, 0)
	bad := []Rule{
		{Kind: "cron"},
		{Kind: Interval, IntervalMinutes: 14},
		{Kind: Once, RunAt: at(21, 8, 0)},
		{Kind: Daily, TimeOfDay: "24:00"},
		{Kind: Daily, TimeOfDay: "9点"},
		{Kind: Weekly, TimeOfDay: "09:00"},
		{Kind: Weekly, TimeOfDay: "09:00", Weekdays: []int{7}},
	}
	for _, r := range bad {
		if Validate(r, now) == nil {
			t.Errorf("應該拒絕 %+v", r)
		}
	}
	if err := Validate(Rule{Kind: Interval, IntervalMinutes: 15}, now); err != nil {
		t.Errorf("15 分鐘是下限，應接受：%v", err)
	}
}
