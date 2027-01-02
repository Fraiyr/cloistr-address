package api

import "time"

// stepTimer records how long each step of a request took, for its log line.
//
// Purchases took 10-13 s with nothing logged while BTCPay alone answers in
// under a second (card #618). Each purchase log line now carries one
// <step>_ms field per step and total_ms, so a slow step names itself.
type stepTimer struct {
	start, last time.Time
	fields      []any
}

func newStepTimer() *stepTimer {
	now := time.Now()
	return &stepTimer{start: now, last: now}
}

// mark ends the step called name, which began at the previous mark.
func (t *stepTimer) mark(name string) {
	now := time.Now()
	t.fields = append(t.fields, name+"_ms", now.Sub(t.last).Milliseconds())
	t.last = now
}

// attrs returns the steps so far and total_ms, as slog key-value pairs.
func (t *stepTimer) attrs() []any {
	return append(append([]any{}, t.fields...), "total_ms", time.Since(t.start).Milliseconds())
}
