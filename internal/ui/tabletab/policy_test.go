package tabletab_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/allanmedeiros71/vanitas/internal/ui/tabletab"
)

// press feeds keys to the tab and runs what they start (reads included).
func press(tab tabletab.Model, keys ...string) (tabletab.Model, []tabletab.StatusMsg) {
	var all []tabletab.StatusMsg
	for _, k := range keys {
		var cmd tea.Cmd
		tab, cmd = tab.Update(key(k))
		var st []tabletab.StatusMsg
		tab, st = run(tab, cmd)
		all = append(all, st...)
	}
	return tab, all
}

func typed(tab tabletab.Model, text string) tabletab.Model {
	for _, r := range text {
		tab, _ = tab.Update(key(string(r)))
	}
	return tab
}

func TestCompactFormat(t *testing.T) {
	t.Parallel()
	for n, want := range map[int64]string{
		950: "~950", 1000: "~1.0K", 150_000: "~150.0K", 4_300_000: "~4.3M", 2_500_000_000: "~2.5B",
	} {
		if got := tabletab.Compact(n); got != want {
			t.Errorf("Compact(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestLargeEstimateIsShownWithoutCounting(t *testing.T) {
	t.Parallel()
	for est, want := range map[int64]string{100_000: "1–40 of ~100.0K", 4_300_000: "1–40 of ~4.3M"} {
		c := newConn(1000, 1000)
		c.est, c.estKnown = est, true
		tab, cmd := openPage(newTab(c))
		if cmd != nil || segment(tab) != want {
			t.Errorf("estimate %d: segment %q (count started: %v), want %q", est, segment(tab), cmd != nil, want)
		}
		if c.countCalls() != 0 {
			t.Errorf("estimate %d: the database was asked to count", est)
		}
	}
}

func TestEstimateBelowTheLimitStartsTheCount(t *testing.T) {
	t.Parallel()
	c := newConn(1000, 1000)
	c.est, c.estKnown = 99_999, true
	tab, cmd := openPage(newTab(c))
	if cmd == nil || segment(tab) != "1–40 of counting…" {
		t.Fatalf("count started: %v, segment %q", cmd != nil, segment(tab))
	}
	tab, _ = feed(tab, cmd)
	if got := segment(tab); got != "1–40 of 1000" {
		t.Errorf("segment %q", got)
	}
}

func TestUnknownEstimateStartsTheCount(t *testing.T) {
	t.Parallel()
	_, cmd := openPage(newTab(newConn(1000, 1000)))
	if cmd == nil {
		t.Fatal("an unknown estimate must start the count")
	}
}

func TestWhereWithALargeEstimateCounts(t *testing.T) {
	t.Parallel()
	c := newConn(1000, 77)
	c.est, c.estKnown = 4_300_000, true
	tab, cmd := openPage(newTab(c))
	if cmd != nil {
		t.Fatal("the large estimate must not start a count")
	}
	tab, _ = tab.Update(key("/"))
	tab = typed(tab, "id > 0")
	tab, cmd = tab.Update(key("enter"))
	tab, count := feed(tab, cmd)
	if count == nil || !strings.Contains(segment(tab), "counting…") || !strings.Contains(segment(tab), "where: id > 0") {
		t.Fatalf("segment %q", segment(tab))
	}
	tab, _ = feed(tab, count)
	if got := segment(tab); got != "1–40 of 77 · where: id > 0" {
		t.Errorf("segment %q", got)
	}
}

func TestHashCancelsTheCountAndRestartsIt(t *testing.T) {
	t.Parallel()
	c := gated(1000, 1000)
	c.est, c.estKnown = 4_300_000, true
	tab, cmd := openPage(newTab(c))
	if cmd != nil || segment(tab) != "1–40 of ~4.3M" {
		t.Fatalf("segment %q", segment(tab))
	}
	tab, cmd = tab.Update(key("#"))
	first := async(cmd)
	c.waitCount(t, 1)
	if got := segment(tab); got != "1–40 of counting…" {
		t.Fatalf("segment %q", got)
	}
	tab, _ = tab.Update(key("#"))
	if got := segment(tab); got != "1–40 of ~4.3M" {
		t.Errorf("after the cancel: %q", got)
	}
	late := receive(t, first)
	if cm, ok := late.(tabletab.CountMsg); !ok || cm.Err == nil {
		t.Errorf("the cancelled count returned %#v", late)
	}
	_, ctxs, _, _ := c.snapshot()
	if ctxs[len(ctxs)-1].Err() == nil {
		t.Error("the count's context was not cancelled")
	}
	tab, _ = tab.Update(late)
	if got := segment(tab); got != "1–40 of ~4.3M" {
		t.Errorf("after the late message: %q", got)
	}
	tab, cmd = tab.Update(key("#"))
	second := async(cmd)
	if got := segment(tab); got != "1–40 of counting…" {
		t.Errorf("second count: %q", got)
	}
	close(c.gate)
	tab, _ = tab.Update(receive(t, second))
	if got := segment(tab); got != "1–40 of 1000" {
		t.Errorf("after the count: %q", got)
	}
}

func TestCancelledCountWithoutEstimateShowsAPlus(t *testing.T) {
	t.Parallel()
	c := gated(1000, 1000)
	tab, cmd := openPage(newTab(c))
	done := async(cmd)
	c.waitCount(t, 1)
	tab, _ = tab.Update(key("#"))
	if got := segment(tab); got != "1–40 of 40+" {
		t.Errorf("segment %q", got)
	}
	tab, _ = tab.Update(receive(t, done))
	if got := segment(tab); got != "1–40 of 40+" {
		t.Errorf("after the late message: %q", got)
	}
}

func TestShortPageMakesTheTotalExactAndCancelsTheCount(t *testing.T) {
	t.Parallel()
	c := gated(100, 100)
	tab, cmd := openPage(newTab(c))
	async(cmd)
	c.waitCount(t, 1)
	tab, _ = press(tab, ">", ">")
	if got := segment(tab); got != "81–100 of 100" {
		t.Fatalf("segment %q", got)
	}
	_, ctxs, _, _ := c.snapshot()
	counted := false
	for _, ctx := range ctxs {
		counted = counted || ctx.Err() != nil
	}
	if !counted {
		t.Error("the running count was not cancelled")
	}
}

func TestANewWhereCancelsTheCountAndIgnoresItsLateResult(t *testing.T) {
	t.Parallel()
	c := gated(1000, 555)
	c.stubborn = true
	tab, cmd := openPage(newTab(c))
	old := async(cmd)
	c.waitCount(t, 1)
	tab, _ = tab.Update(key("/"))
	tab = typed(tab, "id > 0")
	tab, cmd = tab.Update(key("enter"))
	tab, count := feed(tab, cmd)
	_, ctxs, _, _ := c.snapshot()
	if ctxs[len(ctxs)-2].Err() == nil {
		t.Error("the previous count's context is not cancelled")
	}
	async(count)
	close(c.gate)
	tab, _ = tab.Update(receive(t, old)) // the old request answers late with 555
	if got := segment(tab); got != "1–40 of counting… · where: id > 0" {
		t.Errorf("the late result of the old count was applied: %q", got)
	}
}

func TestPagingStopsAtTheExactEnds(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, ">", ">")
	if got := segment(tab); got != "81–100 of 100" {
		t.Fatalf("segment %q", got)
	}
	_, _, before, _ := c.snapshot()
	tab, st := press(tab, ">")
	_, _, after, _ := c.snapshot()
	if len(st) != 1 || st[0].Text != "last page" || st[0].Error || len(after) != len(before) {
		t.Errorf("status %v, reads %d -> %d", st, len(before), len(after))
	}
	tab, _ = press(tab, "<", "<")
	tab, st = press(tab, "<")
	if len(st) != 1 || st[0].Text != "first page" || segment(tab) != "1–40 of 100" {
		t.Errorf("status %v, segment %q", st, segment(tab))
	}
	_, _, again, _ := c.snapshot()
	press(tab, "<")
	_, _, last, _ := c.snapshot()
	if len(last) != len(again) {
		t.Error("'<' at the first page read the database")
	}
}

func TestEmptyNextPageKeepsTheRowsAndFixesTheTotal(t *testing.T) {
	t.Parallel()
	c := gated(80, 80)
	tab, _ := openPage(newTab(c))
	tab, _ = press(tab, ">")
	tab, st := press(tab, ">")
	if len(st) != 1 || st[0].Text != "last page" {
		t.Fatalf("status %v", st)
	}
	if got := segment(tab); got != "41–80 of 80" {
		t.Errorf("segment %q", got)
	}
	if n := len(tab.Snapshot().Rows); n != 40 || tab.Snapshot().Rows[0][0].Text != "41" {
		t.Errorf("the rows changed: %d", n)
	}
}

func TestWhereApplyShowsTheFilterAndClosesTheInput(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	if !strings.Contains(ansi.Strip(tab.View(80, 10)), "WHERE ") {
		t.Fatal("the WHERE line is not shown")
	}
	tab = typed(tab, "  id > 3 ")
	tab, _ = press(tab, "enter")
	if got := segment(tab); got != "1–40 of 100 · where: id > 3" {
		t.Errorf("segment %q", got)
	}
	if strings.Contains(ansi.Strip(tab.View(80, 10)), "WHERE ") {
		t.Error("the input stayed open")
	}
	_, _, sqls, _ := c.snapshot()
	if !strings.Contains(strings.Join(sqls, "\n"), "WHERE (id > 3\n)") {
		t.Errorf("the filter was not sent trimmed: %q", sqls)
	}
}

func TestWhereFailureKeepsTheInputRowsAndFilter(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	tab = typed(tab, "ok = 1")
	tab, _ = press(tab, "enter")
	c.badWhere = "nosuch"
	tab, _ = press(tab, "/")
	tab = typed(tab, " AND nosuch = 1")
	tab, st := press(tab, "enter")
	if len(st) != 1 || !st[0].Error || st[0].Text != "no such column: nosuch" {
		t.Fatalf("status %v", st)
	}
	view := ansi.Strip(tab.View(80, 10))
	if !strings.Contains(view, "WHERE ok = 1 AND nosuch = 1") {
		t.Errorf("the input is gone:\n%s", view)
	}
	if got := segment(tab); got != "1–40 of 100 · where: ok = 1" {
		t.Errorf("segment %q", got)
	}
	if len(tab.Snapshot().Rows) != 40 {
		t.Error("the rows changed")
	}
}

func TestEscKeepsOrRemovesTheFilter(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	tab = typed(tab, "id > 3")
	tab, _ = press(tab, "enter")
	tab, _ = press(tab, "/")
	tab = typed(tab, " AND id < 9")
	tab, _ = press(tab, "esc")
	if got := segment(tab); got != "1–40 of 100 · where: id > 3" {
		t.Errorf("esc with text changed the filter: %q", got)
	}
	if strings.Contains(ansi.Strip(tab.View(80, 10)), "WHERE ") {
		t.Error("esc did not close the input")
	}
	tab, _ = press(tab, "/")
	for range len("id > 3") {
		tab, _ = press(tab, "backspace")
	}
	tab, _ = press(tab, "esc")
	if got := segment(tab); got != "1–40 of 100" {
		t.Errorf("esc on an empty input kept the filter: %q", got)
	}
	// esc on an empty input without a filter reads nothing
	_, _, before, _ := c.snapshot()
	press(tab, "/", "esc")
	_, _, after, _ := c.snapshot()
	if len(before) != len(after) {
		t.Error("an empty esc without a filter read the database")
	}
}

func TestInputCapturesEverythingButCtrlAndAlt(t *testing.T) {
	t.Parallel()
	tab, _ := run(newTab(newConn(100, 100)), newTab(newConn(100, 100)).Init())
	tab, _ = tab.Update(key("/"))
	for _, k := range []string{"x", "X", "q", "[", "esc", "enter", "backspace"} {
		if !tab.Captures(key(k)) {
			t.Errorf("%q is not captured while typing", k)
		}
	}
	for _, k := range []string{"ctrl+q", "ctrl+f"} {
		if tab.Captures(key(k)) {
			t.Errorf("%q is captured while typing", k)
		}
	}
	tab, _ = tab.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt})
	if strings.Contains(ansi.Strip(tab.View(80, 10)), "WHERE x") {
		t.Error("an alt key was typed")
	}
}

func TestLongFilterIsCutAt40Cells(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	tab = typed(tab, strings.Repeat("a", 60))
	tab, _ = press(tab, "enter")
	seg := tab.StatusSegments()[1]
	where := strings.TrimPrefix(seg, "where: ")
	if ansi.StringWidth(where) != 40 || !strings.HasSuffix(where, "…") {
		t.Errorf("filter segment %q", seg)
	}
}

func TestFilterWithANewlineShowsTheArrow(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	tab = typed(tab, "a = 1 --")
	tab, _ = press(tab, "enter")
	if got := segment(tab); !strings.Contains(got, "where: a = 1 --") {
		t.Errorf("segment %q", got)
	}
}

func TestSortToggleReplaceAndKeepWhere(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	tab = typed(tab, "id > 3")
	tab, _ = press(tab, "enter")
	tab, _ = press(tab, ">")
	tab, _ = press(tab, "J")
	if got := segment(tab); got != "1–40 of 100 · where: id > 3 · sort: id desc" {
		t.Fatalf("segment %q", got)
	}
	_, _, sqls, _ := c.snapshot()
	last := sqls[len(sqls)-1]
	if !strings.Contains(last, `WHERE (id > 3`) || !strings.HasSuffix(last, `ORDER BY "id" DESC LIMIT 40`) {
		t.Errorf("the sort did not reset to page 1 with the filter: %q", last)
	}
	tab, _ = press(tab, "J")
	if got := segment(tab); got != "1–40 of 100 · where: id > 3" {
		t.Errorf("segment after the second J: %q", got)
	}
	_, _, sqls, _ = c.snapshot()
	if last = sqls[len(sqls)-1]; !strings.HasSuffix(last, `ORDER BY "id" ASC LIMIT 40`) {
		t.Errorf("the primary key order did not come back: %q", last)
	}
	tab, _ = press(tab, "l", "K")
	if got := segment(tab); got != "1–40 of 100 · where: id > 3 · sort: name asc" {
		t.Errorf("segment after K on another column: %q", got)
	}
	tab, _ = press(tab, "K")
	if got := segment(tab); strings.Contains(got, "sort:") {
		t.Errorf("K again kept the sort: %q", got)
	}
}

func TestViewWithoutAPrimaryKeyHasNoOrder(t *testing.T) {
	t.Parallel()
	c := newConn(100, 100)
	c.pk = nil
	run(newTab(c), newTab(c).Init())
	_, _, sqls, _ := c.snapshot()
	if strings.Contains(sqls[0], "ORDER BY") {
		t.Errorf("statement %q", sqls[0])
	}
}

func TestNoWriteAndNoWhereTextInTheLog(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	c := newConn(100, 100)
	tab, _ := run(newTab(c), newTab(c).Init())
	tab, _ = press(tab, "/")
	tab = typed(tab, "email = 'x@y'")
	press(tab, "enter")
	if buf.Len() == 0 {
		t.Fatal("nothing was logged at debug level")
	}
	if log := buf.String(); strings.Contains(log, "x@y") || strings.Contains(log, "email") {
		t.Errorf("the log has the filter:\n%s", log)
	}
	if _, _, _, execs := c.snapshot(); execs != 0 {
		t.Errorf("%d Exec calls", execs)
	}
	_ = context.Background
}
