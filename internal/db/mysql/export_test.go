package mysql

import "github.com/allanmedeiros71/vanitas/internal/db"

// BreakRun runs the cancel watchdog of s now for its current statement, as if KILL QUERY had
// not stopped it within killGrace.
func BreakRun(s db.Session) {
	ss := s.(*session)
	ss.mu.Lock()
	gen := ss.gen
	ss.mu.Unlock()
	ss.breakRun(gen)
}
