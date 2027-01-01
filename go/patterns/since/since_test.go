package since

import (
	"context"
	"errors"
	"iter"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReader_Run(t *testing.T) {
	tt := []struct {
		name           string
		mark           *MarkStub
		overlap        time.Duration
		items          []time.Time
		readError      error
		storeError     error
		expectedOutput Report
		expectedWindow Window
		expectedStored [][]time.Time
		expectedSaved  []time.Time
		expectedError  string
	}{
		{
			name:           "first run - should read from the start and mark the newest change",
			mark:           &MarkStub{},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(3), at(5), at(4)},
			expectedOutput: Report{Stored: 3, Mark: at(5)},
			expectedWindow: Window{From: at(0), To: at(20)},
			expectedStored: [][]time.Time{{at(3), at(5)}, {at(4)}},
			expectedSaved:  []time.Time{at(5)},
		},
		{
			name:           "later run - should start a little before the mark",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(9), at(12)},
			expectedOutput: Report{Stored: 2, Mark: at(12)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(9), at(12)}},
			expectedSaved:  []time.Time{at(12)},
		},
		{
			name:           "nothing changed - should leave the mark",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			expectedOutput: Report{Mark: at(10)},
			expectedWindow: Window{From: at(8), To: at(20)},
		},
		{
			name:           "only a late one - should store it and not move the mark back",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(9)},
			expectedOutput: Report{Stored: 1, Mark: at(10)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(9)}},
		},
		{
			name:           "one dated in the future - should not move the mark past the end",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(900)},
			expectedOutput: Report{Stored: 1, Mark: at(20)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(900)}},
			expectedSaved:  []time.Time{at(20)},
		},
		{
			name:           "reading breaks off - should leave the mark although some is stored",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(15), at(11), at(12)},
			readError:      errors.New("timeout"),
			expectedOutput: Report{Stored: 2, Mark: at(10)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(15), at(11)}},
			expectedError:  "read since 2026-05-04 08:00:00 +0000 UTC: timeout",
		},
		{
			name:           "storing fails - should leave the mark and stop",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(11), at(12), at(13)},
			storeError:     errors.New("disk full"),
			expectedOutput: Report{Mark: at(10)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(11), at(12)}},
			expectedError:  "store: disk full",
		},
		{
			name:           "storing the last few fails - should leave the mark",
			mark:           &MarkStub{LoadOutput: at(10)},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(11)},
			storeError:     errors.New("disk full"),
			expectedOutput: Report{Mark: at(10)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(11)}},
			expectedError:  "store: disk full",
		},
		{
			name:           "mark can't be saved - should say so, to read it again next time",
			mark:           &MarkStub{LoadOutput: at(10), SaveError: errors.New("disk full")},
			overlap:        2 * time.Hour,
			items:          []time.Time{at(11)},
			expectedOutput: Report{Stored: 1, Mark: at(10)},
			expectedWindow: Window{From: at(8), To: at(20)},
			expectedStored: [][]time.Time{{at(11)}},
			expectedSaved:  []time.Time{at(11)},
			expectedError:  "save mark 2026-05-04 11:00:00 +0000 UTC: disk full",
		},
		{
			name:          "mark can't be read - should not start over",
			mark:          &MarkStub{LoadError: errors.New("no connection")},
			overlap:       2 * time.Hour,
			expectedError: "load mark: no connection",
		},
		{
			name:           "mark is far ahead of the end - should say so",
			mark:           &MarkStub{LoadOutput: at(22)},
			overlap:        2 * time.Hour,
			expectedOutput: Report{Mark: at(22)},
			expectedError:  "nothing to read between 2026-05-04 20:00:00 +0000 UTC and 2026-05-04 20:00:00 +0000 UTC",
		},
		{
			name:          "no overlap - should ask for it",
			mark:          &MarkStub{},
			expectedError: "overlap or start is missing: how late can an item show up, and how far back do we need them?",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var window Window
			var stored [][]time.Time
			reader := Reader[time.Time]{
				Mark: tc.mark, Start: at(0), Overlap: tc.overlap, Batch: 2,
				Changed: func(item time.Time) time.Time { return item },
				Read: func(_ context.Context, w Window) iter.Seq2[time.Time, error] {
					window = w
					return func(yield func(time.Time, error) bool) {
						for _, item := range tc.items {
							if !yield(item, nil) {
								return
							}
						}
						if tc.readError != nil {
							yield(time.Time{}, tc.readError)
						}
					}
				},
				Store: func(_ context.Context, items []time.Time) error {
					stored = append(stored, items)
					return tc.storeError
				},
			}

			output, err := reader.Run(t.Context(), at(20))
			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedWindow, window)
			assert.Equal(t, tc.expectedStored, stored)
			assert.Equal(t, tc.expectedSaved, tc.mark.SaveCalledWith)
		})
	}
}

func TestReader_Run_Steps(t *testing.T) {
	mark := &MarkStub{}
	source := []time.Time{at(1), at(5), at(23), at(24)}
	var windows []Window
	var stored []time.Time
	reader := Reader[time.Time]{
		Mark: mark, Start: at(0), Overlap: time.Hour, Step: 6 * time.Hour,
		Changed: func(item time.Time) time.Time { return item },
		Read: func(_ context.Context, w Window) iter.Seq2[time.Time, error] {
			windows = append(windows, w)
			return func(yield func(time.Time, error) bool) {
				for _, item := range source {
					if !item.Before(w.From) && !item.After(w.To) && !yield(item, nil) {
						return
					}
				}
			}
		},
		Store: func(_ context.Context, items []time.Time) error {
			stored = append(stored, items...)
			return nil
		},
	}

	output, err := reader.Run(t.Context(), at(26))
	require.NoError(t, err)
	assert.Equal(t, Report{Stored: 5, Mark: at(24)}, output)
	assert.Equal(t, []Window{{at(0), at(6)}, {at(6), at(12)}, {at(12), at(18)}, {at(18), at(24)}, {at(24), at(26)}}, windows)
	assert.Equal(t, []time.Time{at(1), at(5), at(23), at(24), at(24)}, stored)
	assert.Equal(t, []time.Time{at(5), at(24)}, mark.SaveCalledWith)
}

func TestReader_Run_BreaksOffInALaterStep(t *testing.T) {
	mark := &MarkStub{}
	reads := 0
	reader := Reader[time.Time]{
		Mark: mark, Start: at(0), Overlap: time.Hour, Step: 6 * time.Hour,
		Changed: func(item time.Time) time.Time { return item },
		Read: func(context.Context, Window) iter.Seq2[time.Time, error] {
			reads++
			return func(yield func(time.Time, error) bool) {
				if reads == 2 {
					yield(time.Time{}, errors.New("timeout"))
					return
				}
				yield(at(15), nil)
			}
		},
		Store: func(context.Context, []time.Time) error { return nil },
	}

	output, err := reader.Run(t.Context(), at(20))
	require.EqualError(t, err, "read since 2026-05-04 06:00:00 +0000 UTC: timeout")
	assert.Equal(t, Report{Stored: 1, Mark: at(6)}, output)
	assert.Equal(t, []time.Time{at(6)}, mark.SaveCalledWith)
}

func TestReader_Run_DefaultBatch(t *testing.T) {
	var sizes []int
	reader := Reader[time.Time]{
		Mark: &MarkStub{}, Start: at(0), Overlap: time.Hour,
		Changed: func(item time.Time) time.Time { return item },
		Read: func(context.Context, Window) iter.Seq2[time.Time, error] {
			return func(yield func(time.Time, error) bool) {
				for range 150 {
					if !yield(at(1), nil) {
						return
					}
				}
			}
		},
		Store: func(_ context.Context, items []time.Time) error {
			sizes = append(sizes, len(items))
			return nil
		},
	}

	_, err := reader.Run(t.Context(), at(20))
	require.NoError(t, err)
	assert.Equal(t, []int{100, 50}, sizes)
}

func TestReader_Run_LocalTimes(t *testing.T) {
	ahead := time.FixedZone("ahead", 2*60*60)
	for _, loaded := range []time.Time{{}, at(10).In(ahead)} {
		mark := &MarkStub{LoadOutput: loaded}
		var windows []Window
		reader := Reader[time.Time]{
			Mark:    mark,
			Start:   at(8).In(ahead),
			Overlap: 2 * time.Hour,
			Changed: func(item time.Time) time.Time { return item },
			Read: func(_ context.Context, w Window) iter.Seq2[time.Time, error] {
				windows = append(windows, w)
				return func(yield func(time.Time, error) bool) { yield(at(12).In(ahead), nil) }
			},
			Store: func(context.Context, []time.Time) error { return nil },
		}

		output, err := reader.Run(t.Context(), at(20).In(ahead))
		require.NoError(t, err)
		assert.Equal(t, Report{Stored: 1, Mark: at(12)}, output)
		assert.Equal(t, []Window{{From: at(8), To: at(20)}}, windows)
		assert.Equal(t, []time.Time{at(12)}, mark.SaveCalledWith)
	}
}

func TestReader_Run_NoStart(t *testing.T) {
	_, err := Reader[time.Time]{Mark: &MarkStub{}, Overlap: time.Hour}.Run(t.Context(), at(20))
	require.ErrorContains(t, err, "start is missing")
}

func TestReader_Run_CancelledReadEndsQuietly(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	mark := &MarkStub{}
	reader := Reader[time.Time]{
		Mark: mark, Start: at(0), Overlap: time.Hour,
		Changed: func(item time.Time) time.Time { return item },
		Read: func(context.Context, Window) iter.Seq2[time.Time, error] {
			return func(yield func(time.Time, error) bool) {
				yield(at(9), nil)
				cancel()
			}
		},
		Store: func(context.Context, []time.Time) error { return nil },
	}

	_, err := reader.Run(ctx, at(20))
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, mark.SaveCalledWith)
}

func at(hour int) time.Time {
	return time.Date(2026, 5, 4, hour, 0, 0, 0, time.UTC)
}

type MarkStub struct {
	LoadOutput     time.Time
	LoadError      error
	SaveError      error
	SaveCalledWith []time.Time
}

func (s *MarkStub) Load(context.Context) (time.Time, error) {
	return s.LoadOutput, s.LoadError
}

func (s *MarkStub) Save(_ context.Context, mark time.Time) error {
	s.SaveCalledWith = append(s.SaveCalledWith, mark)
	return s.SaveError
}
