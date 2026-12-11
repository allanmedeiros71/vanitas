package tabletab

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/allanmedeiros71/vanitas/internal/db/browse"
)

// autoCountLimit is the estimated size from which the exact count is not started on its own (D-40).
const autoCountLimit = 100_000

type totalKind int

const (
	totalUnknown  totalKind = iota // not counted: shown as "<rows so far>+"
	totalExact                     // counted, or seen from a short page
	totalEstimate                  // the catalog's estimate
)

// cnt is the row-count state of a tab.
type cnt struct {
	kind     totalKind
	total    int64
	est      int64
	estKnown bool
	cntRun   bool // an exact count is running
	cntSeq   int
	cntStop  context.CancelFunc
}

// compact writes an estimate as ~950, ~1.0K, ~4.3M or ~2.5B.
func compact(n int64) string {
	f := float64(n)
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("~%.1fB", f/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("~%.1fM", f/1e6)
	case n >= 1_000:
		return fmt.Sprintf("~%.1fK", f/1e3)
	}
	return "~" + strconv.FormatInt(n, 10)
}

// totalText is the total of the rows segment.
func (m Model) totalText() string {
	switch {
	case m.cntRun:
		return "counting…"
	case m.kind == totalExact:
		return strconv.FormatInt(m.total, 10)
	case m.kind == totalEstimate:
		return compact(m.est)
	}
	return strconv.Itoa(m.offset+m.n) + "+"
}

// cancelCount stops a running count; its late result is dropped by the sequence number.
func (m Model) cancelCount() Model {
	if m.cntStop != nil {
		m.cntStop()
	}
	m.cntStop, m.cntRun = nil, false
	m.cntSeq++
	return m
}

// startCount runs the exact count in a Cmd with a context of its own.
func (m Model) startCount() (Model, tea.Cmd) {
	m = m.cancelCount()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cntStop, m.cntRun = cancel, true
	parent, c, d, id, seq := ctx, m.cfg.Conn, m.cfg.Dialect, m.cfg.ID, m.cntSeq
	q := m.query(m.where, nil, 0)
	return m, func() tea.Msg {
		n, err := browse.Count(parent, c, d, q)
		return CountMsg{Tab: id, Seq: seq, N: n, Err: err}
	}
}

// applyCountPolicy decides what a new table or filter shows as total (D-40): the catalog's estimate
// when it is large and nothing filters, else the exact count.
func (m Model) applyCountPolicy() (Model, tea.Cmd) {
	m = m.cancelCount()
	if m.where == "" && m.estKnown && m.est >= autoCountLimit {
		m.kind = totalEstimate
		return m, nil
	}
	m.kind = totalUnknown
	return m.startCount()
}

// toggleCount is `#`: cancel a running count, else start one.
func (m Model) toggleCount() (Model, tea.Cmd) {
	if m.cntRun {
		return m.cancelCount(), nil
	}
	return m.startCount()
}

func (m Model) onCount(msg CountMsg) (Model, tea.Cmd) {
	if msg.Seq != m.cntSeq {
		return m, nil
	}
	m.cntStop, m.cntRun = nil, false
	switch {
	case errors.Is(msg.Err, context.Canceled):
		return m, nil
	case msg.Err != nil:
		return m, status(m.cfg.ID, msg.Err)
	}
	m.kind, m.total = totalExact, msg.N
	return m, nil
}
