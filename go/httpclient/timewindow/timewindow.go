package timewindow

import (
	"iter"
	"time"
)

// Window is the time from From up to, and not including, To. What this package returns is in UTC.
type Window struct {
	From time.Time
	To   time.Time
}

// Halve cuts a window in two that touch, a whole number of steps after its start: the finest time
// the API tells apart. It returns false for a window that is too short for that.
func (w Window) Halve(step time.Duration) (first, second Window, ok bool) {
	from, to := w.From.UTC(), w.To.UTC()
	half := (to.Sub(from) / 2).Truncate(step)
	if half <= 0 {
		return Window{}, Window{}, false
	}
	middle := from.Add(half)
	return Window{From: from, To: middle}, Window{From: middle, To: to}, true
}

// Split cuts a range into windows no longer than size, oldest first. Each starts where the
// one before it ended, and the last one ends with the range. Without a size it stays whole.
func Split(from, to time.Time, size time.Duration) iter.Seq[Window] {
	return func(yield func(Window) bool) {
		from, to := from.UTC(), to.UTC()
		for from.Before(to) {
			end := to
			if size > 0 && from.Add(size).Before(to) {
				end = from.Add(size)
			}
			if !yield(Window{From: from, To: end}) {
				return
			}
			from = end
		}
	}
}
