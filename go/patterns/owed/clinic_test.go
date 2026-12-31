package owed_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/owed"
)

func TestClinic_Killed(t *testing.T) {
	tt := []struct {
		name             string
		killAt           string
		expectedDay      string
		expectedReceived int
	}{
		{name: "killed before the reminder is saved - should neither move nor remind", killAt: "moved", expectedDay: "monday"},
		{name: "killed while saving the reminder - should neither move nor remind", killAt: "saved", expectedDay: "monday"},
		{name: "killed after the commit - should still remind", killAt: "committed", expectedDay: "friday", expectedReceived: 1},
		{name: "killed after sending - should send it again under the same id", killAt: "sent", expectedDay: "friday", expectedReceived: 2},
		{name: "killed while marking it - should send it again under the same id", killAt: "marking", expectedDay: "friday", expectedReceived: 2},
		{name: "killed after marking it - should not send it again", killAt: "marked", expectedDay: "friday", expectedReceived: 1},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			receiver := &Receiver{}
			srv := httptest.NewServer(receiver)
			defer srv.Close()
			path := filepath.Join(t.TempDir(), "clinic.db")
			clinic := open(t, path)
			_, err := clinic.db.Exec(schema)
			require.NoError(t, err)

			program := exec.CommandContext(t.Context(), os.Args[0])
			program.Env = append(os.Environ(), "CLINIC_DB="+path, "CLINIC_RECEIVER="+srv.URL, "CLINIC_KILL_AT="+tc.killAt)
			output, err := program.CombinedOutput()
			_, killed := errors.AsType[*exec.ExitError](err)
			require.True(t, killed, "%v", err)
			require.Empty(t, string(output))

			_, err = clinic.Remind(t.Context(), srv.URL)
			require.NoError(t, err)
			var day string
			require.NoError(t, clinic.db.QueryRow(`SELECT day FROM appointments`).Scan(&day))
			assert.Equal(t, tc.expectedDay, day)
			assert.Len(t, receiver.IDs, tc.expectedReceived)
			for i, id := range receiver.IDs {
				assert.Equal(t, receiver.IDs[0], id)
				assert.Equal(t, "appointment 1 is on friday", receiver.Bodies[i])
			}
		})
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("CLINIC_DB") == "" {
		os.Exit(m.Run())
	}
	if err := moveAndRemind(os.Getenv("CLINIC_DB"), os.Getenv("CLINIC_RECEIVER"), os.Getenv("CLINIC_KILL_AT")); err != nil {
		fmt.Println(err)
	}
	fmt.Println("wasn't killed")
	os.Exit(1)
}

func moveAndRemind(path, receiver, killAt string) error {
	reached := func(step string) {
		if step == killAt {
			self, _ := os.FindProcess(os.Getpid())
			_ = self.Kill()
			select {}
		}
	}
	err := sqlite.RegisterScalarFunction("reached", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		reached(args[0].(string))
		return nil, nil
	})
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TEMP TRIGGER moved AFTER UPDATE ON main.appointments BEGIN SELECT reached('moved'); END;
		CREATE TEMP TRIGGER saved AFTER INSERT ON main.owed BEGIN SELECT reached('saved'); END;
		CREATE TEMP TRIGGER marking AFTER UPDATE ON main.owed BEGIN SELECT reached('marking'); END;`)
	if err != nil {
		return err
	}

	ctx, clinic := context.Background(), Clinic{db: db}
	if err := clinic.Move(ctx, 1, "friday"); err != nil {
		return err
	}
	reached("committed")
	sender := owed.Sender{Store: clinic, Send: func(ctx context.Context, m owed.Message) error {
		err := post(ctx, receiver, m)
		reached("sent")
		return err
	}}
	if _, err := sender.Run(ctx); err != nil {
		return err
	}
	reached("marked")
	return nil
}

func TestClinic_Move_NoAppointment(t *testing.T) {
	clinic := openWith(t)
	require.EqualError(t, clinic.Move(t.Context(), 99, "friday"), "move appointment 99: no such appointment")
	output, err := clinic.Unsent(t.Context(), 10)
	require.NoError(t, err)
	assert.Empty(t, output)
}

func TestClinic_EarlierOneCommitsLater(t *testing.T) {
	receiver := &Receiver{}
	srv := httptest.NewServer(receiver)
	defer srv.Close()
	clinic := openWith(t, "second")
	_, err := clinic.Remind(t.Context(), srv.URL)
	require.NoError(t, err)

	// WHY: SQLite has one writer at a time, so a turn taken early and committed late is written by hand.
	require.NoError(t, clinic.exec(t.Context(), `INSERT INTO owed (id, body, saved, turn) VALUES ('first', '', 0, 0)`))
	output, err := clinic.Remind(t.Context(), srv.URL)
	require.NoError(t, err)
	assert.Equal(t, owed.Report{Sent: 1}, output)
	assert.Equal(t, []string{"second", "first"}, receiver.IDs)
}

func TestClinic_StuckMessage(t *testing.T) {
	receiver := &Receiver{Answers: map[string]int{
		"stuck": http.StatusServiceUnavailable, "wrong": http.StatusUnprocessableEntity, "moved": http.StatusFound,
	}}
	srv := httptest.NewServer(receiver)
	defer srv.Close()
	clinic := openWith(t, "stuck", "wrong", "moved")
	sender := owed.Sender{Store: clinic, Batch: 1, Send: func(ctx context.Context, m owed.Message) error {
		return post(ctx, srv.URL, m)
	}}

	for i := range 7 {
		_, err := sender.Run(t.Context())
		require.NoError(t, err)
		save(t, clinic, fmt.Sprintf("new %d", i))
	}
	assert.Equal(t, []string{"stuck", "wrong", "moved", "stuck", "new 0", "new 1", "moved"}, receiver.IDs)
}

func TestClinic_TryLater_ClockBehind(t *testing.T) {
	clinic := openWith(t, "stuck")
	ahead := time.Now().Add(time.Minute).UnixNano()
	require.NoError(t, clinic.exec(t.Context(), `INSERT INTO owed (id, body, saved, turn) VALUES ('good', '', ?, ?)`, ahead, ahead))
	require.NoError(t, clinic.TryLater(t.Context(), "stuck", errors.New("timeout")))
	output, err := clinic.Unsent(t.Context(), 1)
	require.NoError(t, err)
	assert.Equal(t, []owed.Message{{ID: "good", Body: []byte{}}}, output)
}

func TestClinic_SentStaysSent(t *testing.T) {
	clinic := openWith(t, "a")
	require.NoError(t, clinic.MarkSent(t.Context(), "a"))
	require.NoError(t, clinic.TryLater(t.Context(), "a", errors.New("timeout")))
	require.NoError(t, clinic.SetAside(t.Context(), "a", owed.ErrRefused))

	var state, reason string
	require.NoError(t, clinic.db.QueryRow(`SELECT state, reason FROM owed`).Scan(&state, &reason))
	assert.Equal(t, []string{"sent", ""}, []string{state, reason})
}

func openWith(t *testing.T, ids ...string) Clinic {
	t.Helper()
	clinic := open(t, filepath.Join(t.TempDir(), "clinic.db"))
	require.NoError(t, clinic.exec(t.Context(), schema))
	for _, id := range ids {
		save(t, clinic, id)
	}
	return clinic
}

func save(t *testing.T, clinic Clinic, id string) {
	t.Helper()
	now := time.Now().UnixNano()
	require.NoError(t, clinic.exec(t.Context(), `INSERT INTO owed (id, body, saved, turn) VALUES (?, '', ?, ?)`, id, now, now))
}

func open(t *testing.T, path string) Clinic {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return Clinic{db: db}
}

type Receiver struct {
	Answers map[string]int

	mu     sync.Mutex
	IDs    []string
	Bodies []string
}

func (r *Receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path == "/login" {
		return
	}
	id := req.Header.Get("Idempotency-Key")
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.IDs = append(r.IDs, id)
	r.Bodies = append(r.Bodies, string(body))
	if status, ok := r.Answers[id]; ok {
		w.Header().Set("Location", "/login")
		w.WriteHeader(status)
	}
}
