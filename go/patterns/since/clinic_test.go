package since_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/since"
)

func TestClinic_ImportResults(t *testing.T) {
	lab := &Lab{}
	clinic := openNew(t, lab)
	steps := []struct {
		name           string
		appears        []Result
		breaksAfter    int
		now            time.Time
		expectedMark   time.Time
		expectedValues map[string]string
		expectedError  string
	}{
		{
			name:           "first run - should read everything",
			appears:        []Result{{"b", "7", day(3)}, {"a", "5", day(2)}},
			now:            day(4),
			expectedMark:   day(3),
			expectedValues: map[string]string{"a": "5", "b": "7"},
		},
		{
			name:           "one shows up a day after its change - should still be read",
			appears:        []Result{{"late", "1", day(2)}},
			now:            day(4),
			expectedMark:   day(3),
			expectedValues: map[string]string{"a": "5", "b": "7", "late": "1"},
		},
		{
			name:           "one is corrected, and the reading breaks off after the newest - should keep the old mark",
			appears:        []Result{{"c", "9", day(8)}, {"a", "6", day(7)}},
			breaksAfter:    1,
			now:            day(9),
			expectedMark:   day(3),
			expectedValues: map[string]string{"a": "5", "b": "7", "late": "1"},
			expectedError:  "read since 2026-05-01 00:00:00 +0000 UTC: connection reset",
		},
		{
			name:           "next run - should get all of it",
			now:            day(9),
			expectedMark:   day(8),
			expectedValues: map[string]string{"a": "6", "b": "7", "c": "9", "late": "1"},
		},
	}

	for _, step := range steps {
		lab.Results = append(step.appears, lab.Results...)
		lab.BreaksAfter = step.breaksAfter
		output, err := clinic.ImportResults(t.Context(), step.now)
		if step.expectedError != "" {
			require.EqualError(t, err, step.expectedError, step.name)
		} else {
			require.NoError(t, err, step.name)
		}
		assert.Equal(t, step.expectedMark, output.Mark, step.name)
		assert.Equal(t, step.expectedValues, values(t, clinic), step.name)
	}
}

func TestClinic_OlderVersionComesLast(t *testing.T) {
	clinic := openNew(t, &Lab{Results: []Result{{"a", "new", day(3)}, {"a", "old", day(2)}}})
	_, err := clinic.ImportResults(t.Context(), day(4))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"a": "new"}, values(t, clinic))
}

func TestClinic_SameTimeTwice(t *testing.T) {
	clinic := openNew(t, &Lab{Results: []Result{{"a", "first", day(3)}, {"a", "second", day(3)}}})
	_, err := clinic.ImportResults(t.Context(), day(4))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"a": "second"}, values(t, clinic))
}

func TestClinic_CorrectedAfterAWrongDate(t *testing.T) {
	for _, year := range []int{2096, 9999} {
		clinic := openNew(t, &Lab{})
		wrong := time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
		require.NoError(t, clinic.store(t.Context(), []Result{{"a", "first", day(3)}}, day(4)))
		require.NoError(t, clinic.store(t.Context(), []Result{{"a", "wrong date", wrong}}, day(4)))
		assert.Equal(t, map[string]string{"a": "wrong date"}, values(t, clinic), year)
		require.NoError(t, clinic.store(t.Context(), []Result{{"a", "right", day(5)}}, day(6)))
		assert.Equal(t, map[string]string{"a": "right"}, values(t, clinic), year)
	}
}

func TestClinic_Save_SlowerRunEndsLast(t *testing.T) {
	clinic := openNew(t, &Lab{})
	require.NoError(t, clinic.Save(t.Context(), day(5)))
	require.NoError(t, clinic.Save(t.Context(), day(3)))
	output, err := clinic.Load(t.Context())
	require.NoError(t, err)
	assert.Equal(t, day(5), output)
}

func TestClinic_ManyResults(t *testing.T) {
	lab := &Lab{}
	for i := range 250 {
		lab.Results = append(lab.Results, Result{ID: fmt.Sprint(i), Value: "5", Changed: day(3)})
	}
	clinic := openNew(t, lab)
	output, err := clinic.ImportResults(t.Context(), day(4))
	require.NoError(t, err)
	assert.Equal(t, since.Report{Stored: 250, Mark: day(3)}, output)
	assert.Len(t, values(t, clinic), 250)
}

func TestClinic_StoreDown(t *testing.T) {
	clinic := openNew(t, &Lab{})
	require.NoError(t, clinic.db.Close())
	_, err := clinic.ImportResults(t.Context(), day(4))
	require.EqualError(t, err, "load mark: sql: database is closed")
	require.EqualError(t, clinic.store(t.Context(), []Result{{ID: "a"}}, day(4)), "sql: database is closed")
}

func day(d int) time.Time {
	return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC)
}

func values(t *testing.T, clinic Clinic) map[string]string {
	t.Helper()
	rows, err := clinic.db.Query(`SELECT id, value FROM results`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, value string
		require.NoError(t, rows.Scan(&id, &value))
		out[id] = value
	}
	require.NoError(t, rows.Err())
	return out
}

func openNew(t *testing.T, lab *Lab) Clinic {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "clinic.db")+"?_pragma=busy_timeout(10000)")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(schema)
	require.NoError(t, err)
	return Clinic{db: db, lab: lab.Read}
}

// Lab gives what changed in the window in no particular order.
type Lab struct {
	Results     []Result
	BreaksAfter int
}

func (l *Lab) Read(_ context.Context, w since.Window) iter.Seq2[Result, error] {
	return func(yield func(Result, error) bool) {
		sent := 0
		for _, r := range l.Results {
			if r.Changed.Before(w.From) || r.Changed.After(w.To) {
				continue
			}
			if sent++; l.BreaksAfter > 0 && sent > l.BreaksAfter {
				yield(Result{}, errors.New("connection reset"))
				return
			}
			if !yield(r, nil) {
				return
			}
		}
	}
}
