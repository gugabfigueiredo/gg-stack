package decide_test

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/decide"
)

var evening = time.Date(2026, 5, 4, 23, 0, 0, 0, time.UTC)

func TestTheatre_SellStanding(t *testing.T) {
	tt := []struct {
		name             string
		show             string
		places           int
		expectedStanding int
		expectedError    string
	}{
		{name: "enough left - should sell them", show: "hamlet", places: 3, expectedStanding: 2},
		{name: "exactly that many left - should sell the last ones", show: "hamlet", places: 5, expectedStanding: 0},
		{name: "too few left - should say so and sell none", show: "hamlet", places: 6, expectedStanding: 5, expectedError: "not enough places left"},
		{name: "no such show - should sell none", show: "macbeth", places: 1, expectedStanding: 5, expectedError: "not enough places left"},
		{name: "less than one - should refuse it", show: "hamlet", places: -2, expectedStanding: 5, expectedError: "-2 places can't be sold"},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			theatre := openNew(t)
			err := theatre.SellStanding(t.Context(), tc.show, tc.places)
			if tc.expectedError != "" {
				require.EqualError(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedStanding, count(t, theatre, `SELECT standing FROM shows WHERE id = 'hamlet'`))
		})
	}
}

func TestTheatre_StandingAtOnce(t *testing.T) {
	theatre := openNew(t)
	for range 20 {
		_, err := theatre.db.Exec(`UPDATE shows SET standing = 5`)
		require.NoError(t, err)
		sold := winners(t, errNoPlace, func(int) error { return theatre.SellStanding(t.Context(), "hamlet", 1) })
		require.Len(t, sold, 5)
		require.Equal(t, 0, count(t, theatre, `SELECT standing FROM shows`))
	}
}

func TestTheatre_SeatAtOnce(t *testing.T) {
	theatre := openNew(t)
	for i := range 20 {
		show, seat := fmt.Sprint(i%2), fmt.Sprint(i/2)
		sold := winners(t, errSeatTaken, func(guest int) error {
			return theatre.SellSeat(t.Context(), show, seat, fmt.Sprint(guest))
		})
		require.Len(t, sold, 1)
		var guest int
		const q = `SELECT guest FROM seats WHERE show_id = ? AND seat = ?`
		require.NoError(t, theatre.db.QueryRow(q, show, seat).Scan(&guest))
		require.Equal(t, sold[0], guest)
	}
}

func TestTheatre_CleaningAtOnce(t *testing.T) {
	theatre := openNew(t)
	for i := range 20 {
		now := evening.Add(time.Duration(i) * time.Hour)
		require.Len(t, winners(t, errHallTaken, func(usher int) error {
			_, err := theatre.StartCleaning(t.Context(), "main", fmt.Sprint(usher), now)
			return err
		}), 1)
	}
}

func TestTheatre_LateUsher(t *testing.T) {
	const taken, replaced = "main: somebody is cleaning it, or it is clean", "main: somebody else has it now"
	theatre := openNew(t)
	late, err := theatre.StartCleaning(t.Context(), "main", "ann", evening)
	require.NoError(t, err)
	_, err = theatre.StartCleaning(t.Context(), "main", "bob", evening.Add(claimed-time.Second))
	require.EqualError(t, err, taken)
	next, err := theatre.StartCleaning(t.Context(), "main", "bob", evening.Add(claimed))
	require.NoError(t, err)

	_, err = theatre.KeepCleaning(t.Context(), "main", late, evening.Add(claimed))
	require.EqualError(t, err, replaced)
	require.EqualError(t, theatre.FinishCleaning(t.Context(), "main", late), replaced)
	require.NoError(t, theatre.FinishCleaning(t.Context(), "main", next))
	assert.Equal(t, decide.Record[Cleaning]{
		Value: Cleaning{Usher: "bob", Until: evening.Add(2 * claimed), Clean: true}, Version: 4,
	}, read(t, theatre, "main"))
	assert.Equal(t, int64(1), read(t, theatre, "small").Version)
	_, err = theatre.StartCleaning(t.Context(), "main", "ann", evening.Add(time.Hour))
	require.EqualError(t, err, taken)
}

func TestTheatre_KeepCleaning(t *testing.T) {
	theatre := openNew(t)
	held, err := theatre.StartCleaning(t.Context(), "main", "ann", evening)
	require.NoError(t, err)
	held, err = theatre.KeepCleaning(t.Context(), "main", held, evening.Add(claimed/2))
	require.NoError(t, err)
	_, err = theatre.StartCleaning(t.Context(), "main", "bob", evening.Add(claimed))
	require.EqualError(t, err, "main: somebody is cleaning it, or it is clean")
	require.NoError(t, theatre.FinishCleaning(t.Context(), "main", held))
	assert.True(t, read(t, theatre, "main").Value.Clean)
}

func TestTheatre_KeepRolledBack(t *testing.T) {
	theatre := openNew(t)
	held, err := theatre.StartCleaning(t.Context(), "main", "ann", evening)
	require.NoError(t, err)
	tx, err := theatre.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	_, err = decide.Keep(t.Context(), halls{tx}, "main", held, Cleaning{Usher: "ann", Until: evening.Add(2 * claimed)})
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	assert.Equal(t, held.Version, read(t, theatre, "main").Version)

	next, err := theatre.StartCleaning(t.Context(), "main", "bob", evening.Add(claimed))
	require.NoError(t, err)
	require.ErrorIs(t, theatre.FinishCleaning(t.Context(), "main", held), decide.ErrReplaced)
	require.NoError(t, theatre.FinishCleaning(t.Context(), "main", next))
}

func TestTheatre_NeverClaimed(t *testing.T) {
	theatre := openNew(t)
	require.Error(t, theatre.FinishCleaning(t.Context(), "main", decide.Record[Cleaning]{}))
	_, err := theatre.StartCleaning(t.Context(), "attic", "ann", evening)
	require.EqualError(t, err, "read attic: sql: no rows in result set")
}

func TestTheatre_StoreDown(t *testing.T) {
	theatre := openNew(t)
	require.NoError(t, theatre.db.Close())
	const closed = "sql: database is closed"
	require.EqualError(t, theatre.SellStanding(t.Context(), "hamlet", 1), closed)
	require.EqualError(t, theatre.SellSeat(t.Context(), "hamlet", "1", "ann"), closed)
	require.EqualError(t, theatre.FinishCleaning(t.Context(), "main", decide.Record[Cleaning]{Version: 1}), "write main: "+closed)
}

func winners(t *testing.T, refusal error, try func(i int) error) []int {
	t.Helper()
	const triers = 8
	errs, start := make([]error, triers), make(chan struct{})
	var wg sync.WaitGroup
	for i := range triers {
		wg.Go(func() {
			<-start
			errs[i] = try(i)
		})
	}
	close(start)
	wg.Wait()

	var won []int
	for i, err := range errs {
		if err == nil {
			won = append(won, i)
			continue
		}
		require.True(t, errors.Is(err, refusal), "%v", err)
	}
	return won
}

func read(t *testing.T, theatre Theatre, hall string) decide.Record[Cleaning] {
	t.Helper()
	r, err := halls{theatre.db}.Read(t.Context(), hall)
	require.NoError(t, err)
	r.Value.Until = r.Value.Until.UTC()
	return r
}

func count(t *testing.T, theatre Theatre, q string) int {
	t.Helper()
	var n int
	require.NoError(t, theatre.db.QueryRow(q).Scan(&n))
	return n
}

func openNew(t *testing.T) Theatre {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "theatre.db")+"?_pragma=busy_timeout(10000)")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(schema + `
		INSERT INTO shows (id, standing) VALUES ('hamlet', 5);
		INSERT INTO halls (id, usher, until, clean, version) VALUES ('main', '', 0, FALSE, 1), ('small', '', 0, FALSE, 1);`)
	require.NoError(t, err)
	return Theatre{db: db}
}
