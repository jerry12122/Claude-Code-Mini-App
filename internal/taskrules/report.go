package taskrules

import "time"

// DefaultReportWindow 是規格寫的合併視窗；實際長度仍由呼叫端傳入。
const DefaultReportWindow = 3 * time.Second

// Report 是一筆任務結果。At 由呼叫端填入，本套件不讀時鐘。
type Report struct {
	TaskID string
	Text   string
	At     time.Time
}

// ReportBatch 把短時間內到達的結果收成一批。
// 視窗從該批第一筆的時間起算，避免結果陸續到達時無限延後交出。
type ReportBatch struct {
	Window time.Duration
	first  time.Time
	items  []Report
}

// NewReportBatch 建立合併器。window <= 0 時改用 DefaultReportWindow。
func NewReportBatch(window time.Duration) *ReportBatch {
	if window <= 0 {
		window = DefaultReportWindow
	}
	return &ReportBatch{Window: window}
}

// Add 收下一個結果。視窗從該批第一筆的 At 起算，與 MergeReports 相同；At 為零值時才改用 now。
// 若 now 已超出目前視窗，先把舊批次交還再開新批次。
func (b *ReportBatch) Add(r Report, now time.Time) []Report {
	if r.At.IsZero() {
		r.At = now
	}
	flushed := b.FlushDue(now)
	if len(b.items) == 0 {
		b.first = r.At
	}
	b.items = append(b.items, r)
	return flushed
}

// FlushDue 在 now 已達視窗終點時交出目前批次；尚未到期則回傳 nil。
func (b *ReportBatch) FlushDue(now time.Time) []Report {
	if len(b.items) == 0 || b.first.IsZero() {
		return nil
	}
	if now.Sub(b.first) < b.Window {
		return nil
	}
	return b.take()
}

// Pending 回傳尚未交出的筆數，測試與呼叫端用來判斷是否還在等視窗。
func (b *ReportBatch) Pending() int {
	return len(b.items)
}

func (b *ReportBatch) take() []Report {
	out := b.items
	b.items = nil
	b.first = time.Time{}
	return out
}

// MergeReports 是無狀態版本：依 At 排序後，把落在同一視窗的結果合成一批。
// 視窗從每批第一筆起算；window <= 0 時改用 DefaultReportWindow。
func MergeReports(reports []Report, window time.Duration) [][]Report {
	if window <= 0 {
		window = DefaultReportWindow
	}
	if len(reports) == 0 {
		return nil
	}
	ordered := append([]Report(nil), reports...)
	sortReports(ordered)

	var batches [][]Report
	var current []Report
	var first time.Time
	for _, r := range ordered {
		if len(current) == 0 {
			current = []Report{r}
			first = r.At
			continue
		}
		if r.At.Sub(first) < window {
			current = append(current, r)
			continue
		}
		batches = append(batches, current)
		current = []Report{r}
		first = r.At
	}
	if len(current) > 0 {
		batches = append(batches, current)
	}
	return batches
}

func sortReports(reports []Report) {
	// 筆數很少，插入排序即可，也不必為了排序再拉其他套件。
	for i := 1; i < len(reports); i++ {
		j := i
		for j > 0 && reports[j].At.Before(reports[j-1].At) {
			reports[j], reports[j-1] = reports[j-1], reports[j]
			j--
		}
	}
}
