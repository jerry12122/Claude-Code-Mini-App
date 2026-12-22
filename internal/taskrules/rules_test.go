package taskrules

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func defaultLimits() Limits {
	return Limits{Global: 3, PerAgent: 2}
}

func job(id, agent, dir string, parallel bool) Job {
	return Job{ID: id, AgentType: agent, WorkDir: dir, ParallelOK: parallel}
}

func ids(jobs []Job) []string {
	out := make([]string, len(jobs))
	for i, j := range jobs {
		out[i] = j.ID
	}
	return out
}

func TestSameFolderQueuesUntilFree(t *testing.T) {
	occupying := []Job{job("run", "claude", `C:\work\app`, false)}
	waiting := []Job{
		job("same", "codex", `C:\work\app`, false),
		job("other", "codex", `C:\work\other`, false),
	}
	got := NextToRun(occupying, waiting, defaultLimits())
	if len(got) != 1 || got[0].ID != "other" {
		t.Fatalf("同資料夾應排隊且不擋後面：got %v", ids(got))
	}
	if CanStart(waiting[0], occupying, defaultLimits()) {
		t.Fatal("同資料夾且未標可並行時不該開始")
	}
}

func TestBlockedJobDoesNotHoldLaterFIFO(t *testing.T) {
	occupying := []Job{job("a", "claude", "/a", false)}
	waiting := []Job{
		job("blocked", "claude", "/a", false),
		job("next", "codex", "/b", false),
		job("later", "cursor", "/c", false),
	}
	got := NextToRun(occupying, waiting, defaultLimits())
	if strings.Join(ids(got), ",") != "next,later" {
		t.Fatalf("FIFO 且被擋住不擋後面：got %v", ids(got))
	}
}

func TestGlobalAndPerAgentLimits(t *testing.T) {
	limits := defaultLimits()
	occupying := []Job{
		job("1", "claude", "/1", false),
		job("2", "claude", "/2", false),
		job("3", "codex", "/3", false),
	}
	waiting := []Job{job("4", "cursor", "/4", false)}
	if got := NextToRun(occupying, waiting, limits); len(got) != 0 {
		t.Fatalf("全域已滿 3 不該再開：got %v", ids(got))
	}

	occupying = []Job{
		job("1", "claude", "/1", false),
		job("2", "claude", "/2", false),
	}
	waiting = []Job{
		job("3", "claude", "/3", false),
		job("4", "codex", "/4", false),
	}
	got := NextToRun(occupying, waiting, limits)
	if len(got) != 1 || got[0].ID != "4" {
		t.Fatalf("每種 agent 最多 2，claude 應被跳過：got %v", ids(got))
	}

	// 上限由參數傳入，不寫死 3 與 2。
	got = NextToRun(nil, []Job{
		job("a", "claude", "/a", false),
		job("b", "codex", "/b", false),
		job("c", "cursor", "/c", false),
	}, Limits{Global: 1, PerAgent: 1})
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("自訂上限 Global=1：got %v", ids(got))
	}
}

func TestParallelOKSharesFolder(t *testing.T) {
	occupying := []Job{job("run", "claude", "/app", true)}
	waiting := []Job{job("peer", "codex", "/app", true)}
	got := NextToRun(occupying, waiting, defaultLimits())
	if len(got) != 1 || got[0].ID != "peer" {
		t.Fatalf("雙方都可並行時同資料夾應能同時跑：got %v", ids(got))
	}

	waiting = []Job{job("solo", "codex", "/app", false)}
	if got := NextToRun(occupying, waiting, defaultLimits()); len(got) != 0 {
		t.Fatalf("只有一方可並行仍應排隊：got %v", ids(got))
	}

	// 路徑寫法不同仍視為同一資料夾。
	occupying = []Job{job("run", "claude", `C:\Work\App\`, false)}
	waiting = []Job{job("same", "codex", "c:/work/app", false)}
	if got := NextToRun(occupying, waiting, defaultLimits()); len(got) != 0 {
		t.Fatalf("正規化後同一資料夾應排隊：got %v", ids(got))
	}
}

func TestNextToRunCountsNewlyStarted(t *testing.T) {
	waiting := []Job{
		job("1", "claude", "/1", false),
		job("2", "claude", "/2", false),
		job("3", "claude", "/3", false),
	}
	got := NextToRun(nil, waiting, defaultLimits())
	if strings.Join(ids(got), ",") != "1,2" {
		t.Fatalf("剛開跑的也要算進每種 agent 上限：got %v", ids(got))
	}
}

func TestScreenStateSixValues(t *testing.T) {
	cases := []struct {
		phase, session string
		hasResult      bool
		want           string
	}{
		{PhaseQueued, SessionIdle, false, StateQueued},
		{PhaseActive, SessionRunning, false, StateRunning},
		{PhaseActive, SessionAwaitingConfirm, false, StateNeedsYou},
		{PhaseActive, SessionAwaitingInput, false, StateNeedsYou},
		{PhaseActive, SessionAwaitingShellConfirm, false, StateNeedsYou},
		{PhaseActive, SessionIdle, true, StateResult},
		{PhaseDone, SessionIdle, true, StateDone},
		{PhaseStopped, SessionIdle, false, StateStopped},
	}
	for _, c := range cases {
		got := ScreenState(c.phase, c.session, c.hasResult)
		if got != c.want {
			t.Errorf("ScreenState(%s,%s,%v)=%s, want %s", c.phase, c.session, c.hasResult, got, c.want)
		}
	}
}

func TestIllegalPhaseTransitionRejected(t *testing.T) {
	illegal := [][2]string{
		{PhaseQueued, PhaseDone},
		{PhaseQueued, PhaseQueued + "x"},
		{PhaseActive, PhaseQueued},
		{PhaseDone, PhaseQueued},
		{PhaseDone, PhaseStopped},
		{PhaseStopped, PhaseDone},
		{"", PhaseActive},
		{PhaseActive, "paused"},
	}
	for _, pair := range illegal {
		err := Transition(pair[0], pair[1])
		if err == nil {
			t.Errorf("%s → %s 應被拒絕", pair[0], pair[1])
			continue
		}
		if pair[0] == PhaseQueued && pair[1] == PhaseQueued+"x" || pair[0] == "" || pair[1] == "paused" {
			if !errors.Is(err, ErrUnknownPhase) {
				t.Errorf("%s → %s: err=%v, want ErrUnknownPhase", pair[0], pair[1], err)
			}
			continue
		}
		if !errors.Is(err, ErrIllegalTransition) {
			t.Errorf("%s → %s: err=%v, want ErrIllegalTransition", pair[0], pair[1], err)
		}
	}

	legal := [][2]string{
		{PhaseQueued, PhaseActive},
		{PhaseQueued, PhaseStopped},
		{PhaseActive, PhaseDone},
		{PhaseActive, PhaseStopped},
		{PhaseDone, PhaseActive},
		{PhaseStopped, PhaseActive},
		{PhaseStopped, PhaseQueued},
		{PhaseActive, PhaseActive},
	}
	for _, pair := range legal {
		if err := Transition(pair[0], pair[1]); err != nil {
			t.Errorf("%s → %s 應允許：%v", pair[0], pair[1], err)
		}
	}
}

func TestLongParentConclusionKeepsTail(t *testing.T) {
	head := "開頭不該留下"
	tail := strings.Repeat("結", MaxParentConclusionRunes)
	parent := head + tail
	if utf8.RuneCountInString(parent) <= MaxParentConclusionRunes {
		t.Fatal("測試資料應超過上限")
	}
	text := BuildContext(ContextPack{
		Goal:             "修登入",
		ParentConclusion: parent,
	})
	if strings.Contains(text, head) {
		t.Fatal("超長結論應丟掉開頭")
	}
	kept := strings.Repeat("結", MaxParentConclusionRunes-RuneCount(truncatedConclusionMark))
	if !strings.Contains(text, truncatedConclusionMark+kept) {
		t.Fatal("超長結論應在開頭加省略標記並保留結尾")
	}
	if !utf8.ValidString(text) {
		t.Fatal("截斷後必須仍是合法 UTF-8")
	}
	// 標記算進上限；結尾剛好是完整中文字，不可切在多位元組中間。
	section := text[strings.LastIndex(text, "父任務結論：\n")+len("父任務結論：\n"):]
	if RuneCount(section) != MaxParentConclusionRunes {
		t.Fatalf("保留字數=%d, want %d", RuneCount(section), MaxParentConclusionRunes)
	}
	if !strings.HasPrefix(section, truncatedConclusionMark) {
		t.Fatalf("截斷後應以省略標記開頭：%q", section)
	}
}

func TestEmptyWorkDirDoesNotOccupyFolder(t *testing.T) {
	occupying := []Job{job("run", "claude", "", false)}
	waiting := []Job{
		job("empty", "codex", "", false),
		job("root", "cursor", "/", false),
	}
	got := NextToRun(occupying, waiting, defaultLimits())
	if strings.Join(ids(got), ",") != "empty,root" {
		t.Fatalf("空資料夾不該互擋，也不該跟根目錄當成同一個：got %v", ids(got))
	}

	occupying = []Job{job("root", "claude", "/", false)}
	waiting = []Job{job("slash", "codex", `\`, false)}
	if got := NextToRun(occupying, waiting, defaultLimits()); len(got) != 0 {
		t.Fatalf("根目錄應保留 /，寫法不同仍算同一個：got %v", ids(got))
	}

	occupying = []Job{job("drive", "claude", `C:\`, false)}
	waiting = []Job{job("drive2", "codex", "c:/", false)}
	if got := NextToRun(occupying, waiting, defaultLimits()); len(got) != 0 {
		t.Fatalf("Windows 磁碟根目錄應視為同一個：got %v", ids(got))
	}

	// path.Clean("") 會變成 "."，空字串必須在 Clean 之前就當成沒選資料夾。
	occupying = []Job{job("dot", "claude", ".", false)}
	waiting = []Job{job("empty", "codex", "", false)}
	got = NextToRun(occupying, waiting, defaultLimits())
	if len(got) != 1 || got[0].ID != "empty" {
		t.Fatalf("空資料夾不該被 path.Clean 收成 . 而互擋：got %v", ids(got))
	}
}

func TestCleanedPathsShareFolder(t *testing.T) {
	occupying := []Job{job("run", "claude", "/r/a", false)}
	waiting := []Job{job("dotdot", "codex", "/r/a/../a", false)}
	if got := NextToRun(occupying, waiting, defaultLimits()); len(got) != 0 {
		t.Fatalf("整理後同一資料夾應排隊：got %v", ids(got))
	}

	occupying = []Job{job("run", "claude", `C:\r\a`, false)}
	waiting = []Job{job("dotdot", "codex", `C:\r\a\..\a`, false)}
	if got := NextToRun(occupying, waiting, defaultLimits()); len(got) != 0 {
		t.Fatalf("Windows 路徑整理後同一資料夾應排隊：got %v", ids(got))
	}

	// 上層與子資料夾不算同一個，這是刻意保留的行為。
	occupying = []Job{job("parent", "claude", "/r", false)}
	waiting = []Job{job("child", "codex", "/r/sub", false)}
	got := NextToRun(occupying, waiting, defaultLimits())
	if len(got) != 1 || got[0].ID != "child" {
		t.Fatalf("上層與子資料夾應可同時跑：got %v", ids(got))
	}
}

func TestZeroLimitsStartNothing(t *testing.T) {
	waiting := []Job{job("a", "claude", "/a", false)}
	if got := NextToRun(nil, waiting, Limits{}); len(got) != 0 {
		t.Fatalf("上限為 0 不該開始：got %v", ids(got))
	}
}

func TestAgreementsClipKeepsHeadAndValidUTF8(t *testing.T) {
	agreements := strings.Repeat("約", MaxAgreementsRunes) + "尾巴"
	text := BuildContext(ContextPack{Agreements: agreements, WorkDir: `C:\work`, Branch: "main"})
	if strings.Contains(text, "尾巴") {
		t.Fatal("共同約定超過上限應截掉尾巴")
	}
	if !strings.Contains(text, "資料夾：\nC:\\work") || !strings.Contains(text, "分支：\nmain") {
		t.Fatalf("應含資料夾與分支：%q", text)
	}
	if !utf8.ValidString(text) {
		t.Fatal("截斷後必須仍是合法 UTF-8")
	}
}

func TestBuildContextIncludesUserWords(t *testing.T) {
	text := BuildContext(ContextPack{
		Goal:      "目標甲",
		UserWords: "請修這個錯誤",
	})
	if !strings.Contains(text, "目標：\n目標甲") || !strings.Contains(text, "使用者原話：\n請修這個錯誤") {
		t.Fatalf("脈絡包缺欄：%q", text)
	}
	if RuneCount("目標") != 2 {
		t.Fatal("字數應以 rune 計")
	}
}

func TestMergeReportsWithinThreeSeconds(t *testing.T) {
	base := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	reports := []Report{
		{TaskID: "t2", Text: "二", At: base.Add(2 * time.Second)},
		{TaskID: "t1", Text: "一", At: base},
		{TaskID: "t3", Text: "三", At: base.Add(3 * time.Second)},
		{TaskID: "t4", Text: "四", At: base.Add(5 * time.Second)},
	}
	batches := MergeReports(reports, 3*time.Second)
	if len(batches) != 2 {
		t.Fatalf("應合成兩批，got %d", len(batches))
	}
	if batches[0][0].TaskID != "t1" || batches[0][1].TaskID != "t2" || len(batches[0]) != 2 {
		t.Fatalf("第一批應是 3 秒內的 t1、t2：%+v", batches[0])
	}
	if batches[1][0].TaskID != "t3" || batches[1][1].TaskID != "t4" {
		t.Fatalf("第二批應從 t3 起算：%+v", batches[1])
	}
}

func TestReportBatchUsesCallerClock(t *testing.T) {
	b := NewReportBatch(3 * time.Second)
	t0 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	if flushed := b.Add(Report{TaskID: "a", Text: "A"}, t0); flushed != nil {
		t.Fatalf("第一筆不該立刻交出：%+v", flushed)
	}
	if flushed := b.Add(Report{TaskID: "b", Text: "B"}, t0.Add(2*time.Second)); flushed != nil {
		t.Fatalf("視窗內第二筆不該交出：%+v", flushed)
	}
	if b.Pending() != 2 {
		t.Fatalf("pending=%d, want 2", b.Pending())
	}
	if flushed := b.FlushDue(t0.Add(2 * time.Second)); flushed != nil {
		t.Fatal("未滿 3 秒不該交出")
	}
	flushed := b.FlushDue(t0.Add(3 * time.Second))
	if len(flushed) != 2 || flushed[0].TaskID != "a" || flushed[1].TaskID != "b" {
		t.Fatalf("滿 3 秒應一次交出：%+v", flushed)
	}
	if b.Pending() != 0 {
		t.Fatal("交出後應清空")
	}

	// 下一筆在舊視窗到期後才到，應先交出舊批再開新批。
	b.Add(Report{TaskID: "c"}, t0.Add(4*time.Second))
	flushed = b.Add(Report{TaskID: "d"}, t0.Add(8*time.Second))
	if len(flushed) != 1 || flushed[0].TaskID != "c" {
		t.Fatalf("到期後新結果應先交出舊批：%+v", flushed)
	}
	if b.Pending() != 1 {
		t.Fatalf("新批 pending=%d, want 1", b.Pending())
	}
}

func TestReportBatchWindowStartsAtReportTime(t *testing.T) {
	b := NewReportBatch(3 * time.Second)
	t0 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	// 呼叫時刻晚於結果時間時，視窗仍從 At 起算，與 MergeReports 一致。
	if flushed := b.Add(Report{TaskID: "a", At: t0}, t0.Add(time.Second)); flushed != nil {
		t.Fatalf("第一筆不該立刻交出：%+v", flushed)
	}
	if flushed := b.Add(Report{TaskID: "b", At: t0.Add(2 * time.Second)}, t0.Add(2*time.Second)); flushed != nil {
		t.Fatalf("視窗內第二筆不該交出：%+v", flushed)
	}
	if flushed := b.FlushDue(t0.Add(2 * time.Second)); flushed != nil {
		t.Fatal("從 At 起算未滿 3 秒不該交出")
	}
	flushed := b.FlushDue(t0.Add(3 * time.Second))
	if len(flushed) != 2 || flushed[0].TaskID != "a" || flushed[1].TaskID != "b" {
		t.Fatalf("從第一筆 At 起算滿 3 秒應交出：%+v", flushed)
	}
}

func TestMergeReportsAgreesWithReportBatch(t *testing.T) {
	base := time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC)
	reports := []Report{
		{TaskID: "t1", At: base},
		{TaskID: "t2", At: base.Add(2 * time.Second)},
		{TaskID: "t3", At: base.Add(3 * time.Second)},
		{TaskID: "t4", At: base.Add(5 * time.Second)},
	}
	window := 3 * time.Second
	want := MergeReports(reports, window)

	b := NewReportBatch(window)
	var got [][]Report
	for _, r := range reports {
		if flushed := b.Add(r, r.At); len(flushed) > 0 {
			got = append(got, flushed)
		}
	}
	if flushed := b.FlushDue(reports[len(reports)-1].At.Add(window)); len(flushed) > 0 {
		got = append(got, flushed)
	}
	if len(got) != len(want) {
		t.Fatalf("兩種寫法批數不同：batch=%d merge=%d", len(got), len(want))
	}
	for i := range want {
		if reportIDs(got[i]) != reportIDs(want[i]) {
			t.Fatalf("第 %d 批不一致：batch=%s merge=%s", i, reportIDs(got[i]), reportIDs(want[i]))
		}
	}
}

func reportIDs(reports []Report) string {
	ids := make([]string, len(reports))
	for i, r := range reports {
		ids[i] = r.TaskID
	}
	return strings.Join(ids, ",")
}
