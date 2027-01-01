package timewindow

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSplit(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 21, hour, 0, 0, 0, time.UTC) }

	tt := []struct {
		name           string
		from           time.Time
		to             time.Time
		size           time.Duration
		expectedOutput []Window
	}{
		{
			name:           "range longer than a window - should touch without overlapping and cut the last one short",
			from:           at(0),
			to:             at(5),
			size:           2 * time.Hour,
			expectedOutput: []Window{{at(0), at(2)}, {at(2), at(4)}, {at(4), at(5)}},
		},
		{
			name:           "range of whole windows - should not add an empty one",
			from:           at(0),
			to:             at(4),
			size:           2 * time.Hour,
			expectedOutput: []Window{{at(0), at(2)}, {at(2), at(4)}},
		},
		{
			name:           "range shorter than a window - should return it whole",
			from:           at(0),
			to:             at(1),
			size:           2 * time.Hour,
			expectedOutput: []Window{{at(0), at(1)}},
		},
		{
			name:           "no size - should return the range whole",
			from:           at(0),
			to:             at(5),
			expectedOutput: []Window{{at(0), at(5)}},
		},
		{
			name: "empty range - should return nothing",
			from: at(1),
			to:   at(1),
			size: time.Hour,
		},
		{
			name: "range backwards - should return nothing",
			from: at(2),
			to:   at(1),
			size: time.Hour,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedOutput, slices.Collect(Split(tc.from, tc.to, tc.size)))
		})
	}
}

func TestSplit_LocalTimes(t *testing.T) {
	ahead := time.FixedZone("ahead", 2*60*60)
	from, to := time.Date(2026, 3, 29, 2, 0, 0, 0, ahead), time.Date(2026, 3, 30, 14, 0, 0, 0, ahead)

	midnight := time.Date(2026, 3, 30, 0, 0, 0, 0, time.UTC)
	expected := []Window{
		{time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC), midnight},
		{midnight, time.Date(2026, 3, 30, 12, 0, 0, 0, time.UTC)},
	}
	assert.Equal(t, expected, slices.Collect(Split(from, to, 24*time.Hour)))
}

func TestSplit_ConsumerStops(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	seen := 0
	for range Split(from, from.AddDate(0, 0, 3), 24*time.Hour) {
		seen++
		break
	}
	assert.Equal(t, 1, seen)
}

func TestWindow_Halve_LocalTimes(t *testing.T) {
	ahead := time.FixedZone("ahead", 2*60*60)
	at := func(hour int) time.Time { return time.Date(2026, 3, 29, hour, 0, 0, 0, time.UTC) }

	first, second, ok := Window{at(0).In(ahead), at(4).In(ahead)}.Halve(time.Hour)
	assert.True(t, ok)
	assert.Equal(t, []Window{{at(0), at(2)}, {at(2), at(4)}}, []Window{first, second})
}

func TestWindow_Halve(t *testing.T) {
	at := func(second int) time.Time { return time.Date(2026, 12, 21, 0, 0, second, 0, time.UTC) }

	tt := []struct {
		name           string
		window         Window
		expectedFirst  Window
		expectedSecond Window
		expectedOutput bool
	}{
		{
			name:           "even length - should cut it in the middle",
			window:         Window{at(0), at(10)},
			expectedFirst:  Window{at(0), at(5)},
			expectedSecond: Window{at(5), at(10)},
			expectedOutput: true,
		},
		{
			name:           "middle between two steps - should cut on the step before it",
			window:         Window{at(0), at(5)},
			expectedFirst:  Window{at(0), at(2)},
			expectedSecond: Window{at(2), at(5)},
			expectedOutput: true,
		},
		{
			name:   "one step long - should not cut it",
			window: Window{at(0), at(1)},
		},
		{
			name:   "empty - should not cut it",
			window: Window{at(1), at(1)},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			first, second, output := tc.window.Halve(time.Second)
			assert.Equal(t, tc.expectedFirst, first)
			assert.Equal(t, tc.expectedSecond, second)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}
