package copying

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
)

var record = flag.String("record", "", "record a new history under this name for each scenario, with a local temporal server")

func TestCopyWorkflow_Replay(t *testing.T) {
	histories, err := filepath.Glob("testdata/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, histories)

	for _, path := range histories {
		t.Run(filepath.Base(path)+" - should make the same decisions again", func(t *testing.T) {
			replayer := worker.NewWorkflowReplayer()
			replayer.RegisterWorkflow(CopyWorkflow)
			assert.NoError(t, replayer.ReplayWorkflowHistoryFromJSONFile(log.NewStructuredLogger(slog.New(slog.DiscardHandler)), path))
		})
	}
}

func TestRecordHistories(t *testing.T) {
	if *record == "" {
		t.Skip("records only with -record")
	}
	cli, err := exec.LookPath("temporal")
	require.NoError(t, err)

	// WHY: a sticky task queue is named after the host, which would end up in the history.
	worker.SetStickyWorkflowCacheSize(0)
	quiet := log.NewStructuredLogger(slog.New(slog.DiscardHandler))
	server, err := testsuite.StartDevServer(t.Context(), testsuite.DevServerOptions{
		ExistingPath:  cli,
		ClientOptions: &client.Options{Identity: "gg-stack", Logger: quiet},
	})
	require.NoError(t, err)
	defer func() { assert.NoError(t, server.Stop()) }()

	tt := []struct {
		history         string
		wait            time.Duration
		checkpointEvery time.Duration
	}{
		{history: "busy", wait: time.Second},
		{history: "checkpoint", wait: 5 * time.Second, checkpointEvery: 2 * time.Second},
	}

	for _, tc := range tt {
		t.Run(tc.history, func(t *testing.T) {
			w := worker.New(server.Client(), tc.history, worker.Options{Identity: "gg-stack"})
			w.RegisterWorkflow(CopyWorkflow)
			w.RegisterActivity(NewActivities(Deps{Storage: &BusyOnceStub{wait: tc.wait}, MinWait: time.Millisecond}))
			require.NoError(t, w.Start())
			defer w.Stop()

			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			run, err := server.Client().ExecuteWorkflow(ctx,
				client.StartWorkflowOptions{ID: WorkflowID(tc.history), TaskQueue: tc.history},
				CopyWorkflow, CopyInput{Folders: []Folder{{Name: "photos"}}, CheckpointEvery: tc.checkpointEvery})
			require.NoError(t, err)
			firstRun := run.GetRunID()
			require.NoError(t, run.Get(ctx, nil))

			history, err := exec.CommandContext(ctx, cli, "workflow", "show", "--address", server.FrontendHostPort(),
				"--workflow-id", run.GetID(), "--run-id", firstRun, "--output", "json").Output()
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll("testdata", 0o755))
			var compact bytes.Buffer
			require.NoError(t, json.Compact(&compact, history))
			require.NoError(t, os.WriteFile(filepath.Join("testdata", tc.history+"-"+*record+".json"), append(compact.Bytes(), '\n'), 0o644))
		})
	}
}

type BusyOnceStub struct {
	wait    time.Duration
	refused bool
}

func (s *BusyOnceStub) CopyNext(_ context.Context, _, after string) (string, error) {
	switch {
	case after == "":
		return "a.txt", nil
	case !s.refused:
		s.refused = true
		return "", &BusyError{Wait: s.wait}
	}
	return "", nil
}
