package once_test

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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/gugabfigueiredo/gg-stack/go/patterns/once"
)

func TestWarehouse_Killed(t *testing.T) {
	tt := []struct {
		name           string
		killAt         string
		expectedRepeat bool
	}{
		{name: "killed after the id is noted - should do the work when it comes again", killAt: "claimed"},
		{name: "killed after the work - should do it when it comes again", killAt: "counted"},
		{name: "killed after the answer is kept - should do the work when it comes again", killAt: "kept"},
		{name: "killed before it answers - should give the same answer when it comes again", killAt: "committed", expectedRepeat: true},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "warehouse.db")
			warehouse := open(t, path)
			_, err := warehouse.db.Exec(schema)
			require.NoError(t, err)

			program := exec.CommandContext(t.Context(), os.Args[0])
			program.Env = append(os.Environ(), "WAREHOUSE_DB="+path, "WAREHOUSE_KILL_AT="+tc.killAt)
			output, err := program.CombinedOutput()
			_, killed := errors.AsType[*exec.ExitError](err)
			require.True(t, killed, "%v", err)
			require.Empty(t, string(output))

			result, err := warehouse.Receive(t.Context(), "a", Delivery{Item: "tea", Boxes: 5})
			require.NoError(t, err)
			assert.Equal(t, once.Result{Answer: []byte(`{"status":200,"text":"15 boxes"}`), Repeat: tc.expectedRepeat}, result)
			assert.Equal(t, 15, stock(t, warehouse))
		})
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("WAREHOUSE_DB") == "" {
		os.Exit(m.Run())
	}
	if err := receiveAndDie(os.Getenv("WAREHOUSE_DB"), os.Getenv("WAREHOUSE_KILL_AT")); err != nil {
		fmt.Println(err)
	}
	fmt.Println("wasn't killed")
	os.Exit(1)
}

func receiveAndDie(path, killAt string) error {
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
		CREATE TEMP TRIGGER claimed AFTER INSERT ON main.taken BEGIN SELECT reached('claimed'); END;
		CREATE TEMP TRIGGER counted AFTER UPDATE ON main.stock BEGIN SELECT reached('counted'); END;
		CREATE TEMP TRIGGER kept AFTER UPDATE ON main.taken BEGIN SELECT reached('kept'); END;`)
	if err != nil {
		return err
	}
	if _, err := (Warehouse{db: db}).Receive(context.Background(), "a", Delivery{Item: "tea", Boxes: 5}); err != nil {
		return err
	}
	reached("committed")
	return nil
}

func TestWarehouse_ManyAtOnce(t *testing.T) {
	const copies, messages = 8, 25
	warehouse := openNew(t)
	for i := range messages {
		var firsts atomic.Int32
		var wg sync.WaitGroup
		start, expected := make(chan struct{}), fmt.Sprintf(`{"status":200,"text":"%d boxes"}`, 15+5*i)
		for range copies {
			wg.Go(func() {
				<-start
				output, err := warehouse.Receive(t.Context(), fmt.Sprint(i), Delivery{Item: "tea", Boxes: 5})
				assert.NoError(t, err)
				assert.Equal(t, expected, string(output.Answer))
				if !output.Repeat {
					firsts.Add(1)
				}
			})
		}
		close(start)
		wg.Wait()
		require.Equal(t, int32(1), firsts.Load())
	}
	assert.Equal(t, 10+5*messages, stock(t, warehouse))
}

func TestWarehouse_ServeHTTP(t *testing.T) {
	const five, nine = `{"item":"tea","boxes":5}`, `{"item":"tea","boxes":9}`
	type sending struct{ id, body string }
	tt := []struct {
		name           string
		before         []sending
		sent           sending
		expectedStatus int
		expectedOutput string
		expectedStock  int
	}{
		{
			name:           "first time - should add the boxes",
			sent:           sending{"a", five},
			expectedStatus: http.StatusOK,
			expectedOutput: "15 boxes\n",
			expectedStock:  15,
		},
		{
			name:           "comes again after others - should give the first answer and add nothing",
			before:         []sending{{"a", five}, {"b", nine}},
			sent:           sending{"a", five},
			expectedStatus: http.StatusOK,
			expectedOutput: "15 boxes\n",
			expectedStock:  24,
		},
		{
			name:           "comes again written differently - should know it by what it means",
			before:         []sending{{"a", five}},
			sent:           sending{"a", `{ "boxes": 5, "item": "tea" }`},
			expectedStatus: http.StatusOK,
			expectedOutput: "15 boxes\n",
			expectedStock:  15,
		},
		{
			name:           "same content under another id - should add the boxes again",
			before:         []sending{{"a", five}},
			sent:           sending{"b", five},
			expectedStatus: http.StatusOK,
			expectedOutput: "20 boxes\n",
			expectedStock:  20,
		},
		{
			name:           "same id with other content - should refuse it for good",
			before:         []sending{{"a", five}},
			sent:           sending{"a", nine},
			expectedStatus: http.StatusUnprocessableEntity,
			expectedOutput: "message a: id was taken with other content\n",
			expectedStock:  15,
		},
		{
			name:           "no id - should refuse it",
			sent:           sending{"", five},
			expectedStatus: http.StatusUnprocessableEntity,
			expectedOutput: "message has no id\n",
			expectedStock:  10,
		},
		{
			name:           "unreadable - should refuse it",
			sent:           sending{"a", `{"item":`},
			expectedStatus: http.StatusUnprocessableEntity,
			expectedOutput: "unreadable delivery\n",
			expectedStock:  10,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			warehouse := openNew(t)
			for _, s := range tc.before {
				send(warehouse, s.id, s.body)
			}
			output := send(warehouse, tc.sent.id, tc.sent.body)
			assert.Equal(t, tc.expectedStatus, output.Code)
			assert.Equal(t, tc.expectedOutput, output.Body.String())
			assert.Equal(t, tc.expectedStock, stock(t, warehouse))
		})
	}
}

func TestWarehouse_ServeHTTP_CutOff(t *testing.T) {
	warehouse, output := openNew(t), httptest.NewRecorder()
	body := io.MultiReader(strings.NewReader(`{"item":`), iotest.ErrReader(io.ErrUnexpectedEOF))
	req := httptest.NewRequest(http.MethodPost, "/deliveries", body)
	req.Header.Set("Idempotency-Key", "a")
	warehouse.ServeHTTP(output, req)
	assert.Equal(t, http.StatusServiceUnavailable, output.Code)
}

func TestWarehouse_ServeHTTP_RefusedStaysRefused(t *testing.T) {
	const coffee = `{"item":"coffee","boxes":5}`
	warehouse := openNew(t)
	first := send(warehouse, "a", coffee)
	assert.Equal(t, http.StatusUnprocessableEntity, first.Code)
	assert.Equal(t, "no such item: coffee\n", first.Body.String())

	_, err := warehouse.db.Exec(`INSERT INTO stock (item, boxes) VALUES ('coffee', 0)`)
	require.NoError(t, err)
	output := send(warehouse, "a", coffee)
	assert.Equal(t, first.Code, output.Code)
	assert.Equal(t, first.Body.String(), output.Body.String())
}

func TestWarehouse_ServeHTTP_CommitFails(t *testing.T) {
	const five = `{"item":"tea","boxes":5}`
	warehouse := openNew(t)
	_, err := warehouse.db.Exec(`
		CREATE TABLE shelves (id INTEGER PRIMARY KEY);
		CREATE TABLE used (shelf INTEGER REFERENCES shelves (id) DEFERRABLE INITIALLY DEFERRED);
		CREATE TRIGGER fails_at_commit AFTER UPDATE ON stock BEGIN INSERT INTO used VALUES (1); END;`)
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, send(warehouse, "a", five).Code)
	assert.Equal(t, 10, stock(t, warehouse))

	_, err = warehouse.db.Exec(`INSERT INTO shelves VALUES (1)`)
	require.NoError(t, err)
	assert.Equal(t, "15 boxes\n", send(warehouse, "a", five).Body.String())
}

func TestWarehouse_WorkLosesItsTransaction(t *testing.T) {
	warehouse := openNew(t)
	tx, err := warehouse.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer tx.Rollback()

	_, err = once.Take(t.Context(), ledger{tx}, "a", nil, func(ctx context.Context) ([]byte, error) {
		_, err := tx.ExecContext(ctx, `ROLLBACK`)
		return []byte("done"), err
	})
	require.EqualError(t, err, "keep answer to message a: its id is no longer noted")
}

func send(warehouse Warehouse, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/deliveries", strings.NewReader(body))
	req.Header.Set("Idempotency-Key", id)
	rec := httptest.NewRecorder()
	warehouse.ServeHTTP(rec, req)
	return rec
}

func stock(t *testing.T, warehouse Warehouse) int {
	t.Helper()
	var boxes int
	require.NoError(t, warehouse.db.QueryRow(`SELECT boxes FROM stock WHERE item = 'tea'`).Scan(&boxes))
	return boxes
}

func openNew(t *testing.T) Warehouse {
	t.Helper()
	warehouse := open(t, filepath.Join(t.TempDir(), "warehouse.db"))
	_, err := warehouse.db.Exec(schema)
	require.NoError(t, err)
	return warehouse
}

func open(t *testing.T, path string) Warehouse {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)")
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return Warehouse{db: db}
}
