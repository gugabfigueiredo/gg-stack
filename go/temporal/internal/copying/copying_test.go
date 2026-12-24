package copying

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/turns"
)

var startTime = time.Date(2026, time.March, 2, 8, 0, 0, 0, time.UTC)

func TestActivities_CopyFiles(t *testing.T) {
	tt := []struct {
		name                   string
		storage                *StorageStub
		turnTime               time.Duration
		expectedOutput         turns.Turn[string]
		expectedError          string
		expectedCopyCalledWith []string
	}{
		{
			name:                   "folder ends - should be done after the last file",
			storage:                &StorageStub{CopyNextOutput: map[string]string{"": "a.txt", "a.txt": "b.txt"}},
			expectedOutput:         turns.Turn[string]{Progress: "b.txt", Done: true},
			expectedCopyCalledWith: []string{"", "a.txt", "b.txt"},
		},
		{
			name: "storage busy - should keep what was copied and ask to come back",
			storage: &StorageStub{
				CopyNextOutput: map[string]string{"": "a.txt"},
				CopyNextError:  map[string]error{"a.txt": &BusyError{Wait: time.Hour}},
			},
			expectedOutput:         turns.Turn[string]{Progress: "a.txt", ResumeAt: startTime.Add(time.Hour)},
			expectedCopyCalledWith: []string{"", "a.txt"},
		},
		{
			name:                   "turn is over - should leave the rest for the next one",
			storage:                &StorageStub{CopyNextOutput: map[string]string{"": "a.txt", "a.txt": "b.txt"}},
			turnTime:               time.Nanosecond,
			expectedOutput:         turns.Turn[string]{Progress: "a.txt"},
			expectedCopyCalledWith: []string{""},
		},
		{
			name:                   "copy fails - should return the error",
			storage:                &StorageStub{CopyNextError: map[string]error{"": errors.New("unreadable")}},
			expectedError:          `copy photos after "": unreadable`,
			expectedCopyCalledWith: []string{""},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			now := startTime
			activities := NewActivities(Deps{Storage: tc.storage, TurnTime: tc.turnTime, Now: func() time.Time {
				defer func() { now = now.Add(min(tc.turnTime, time.Nanosecond)) }()
				return now
			}})
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestActivityEnvironment()
			env.RegisterActivity(activities)

			var output turns.Turn[string]
			encoded, err := env.ExecuteActivity(activities.CopyFiles, CopyFilesInput{Folder: "photos"})
			if tc.expectedError != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tc.expectedError)
			} else {
				require.NoError(t, err)
				require.NoError(t, encoded.Get(&output))
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedCopyCalledWith, tc.storage.CopyNextCalledWith)
		})
	}
}

func TestCopyWorkflow(t *testing.T) {
	tt := []struct {
		name                  string
		storage               *StorageStub
		expectedOutput        CopyOutput
		cancelAfter           time.Duration
		expectedContinueAsNew bool
		expectedCancelled     bool
	}{
		{
			name:           "folder ends - should return it done",
			storage:        &StorageStub{CopyNextOutput: map[string]string{"": "a.txt"}},
			expectedOutput: CopyOutput{Folders: []Folder{{Name: "photos", Progress: "a.txt", Done: true}}},
		},
		{
			name:                  "busy past the checkpoint - should continue as new",
			storage:               &StorageStub{CopyNextError: map[string]error{"": &BusyError{Wait: 24 * time.Hour}}},
			expectedContinueAsNew: true,
		},
		{
			name:           "copy keeps failing - should say so in the output",
			storage:        &StorageStub{CopyNextError: map[string]error{"": errors.New("unreadable")}},
			expectedOutput: CopyOutput{Folders: []Folder{{Name: "photos", Failed: `copy photos after "": unreadable`}}},
		},
		{
			name:              "cancelled while busy - should end cancelled, not as new",
			storage:           &StorageStub{CopyNextError: map[string]error{"": &BusyError{Wait: 24 * time.Hour}}},
			cancelAfter:       time.Hour,
			expectedCancelled: true,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetStartTime(startTime)
			env.RegisterActivity(NewActivities(Deps{Storage: tc.storage, Now: env.Now}))
			if tc.cancelAfter > 0 {
				env.RegisterDelayedCallback(env.CancelWorkflow, tc.cancelAfter)
			}
			env.ExecuteWorkflow(CopyWorkflow, CopyInput{Folders: []Folder{{Name: "photos"}}})

			var output CopyOutput
			err := env.GetWorkflowError()
			switch {
			case tc.expectedContinueAsNew:
				assert.True(t, workflow.IsContinueAsNewError(err))
			case tc.expectedCancelled:
				assert.True(t, temporal.IsCanceledError(err))
			default:
				require.NoError(t, err)
				require.NoError(t, env.GetWorkflowResult(&output))
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestNewActivities_Defaults(t *testing.T) {
	storage := &StorageStub{CopyNextError: map[string]error{"": &BusyError{}}}
	activities := NewActivities(Deps{Storage: storage})
	before := time.Now()

	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()
	env.RegisterActivity(activities)
	var output turns.Turn[string]
	encoded, err := env.ExecuteActivity(activities.CopyFiles, CopyFilesInput{Folder: "photos"})
	require.NoError(t, err)
	require.NoError(t, encoded.Get(&output))

	assert.WithinRange(t, output.ResumeAt, before.Add(defaultMinWait), time.Now().Add(defaultMinWait))
}

func TestBusyError(t *testing.T) {
	assert.EqualError(t, &BusyError{Wait: time.Minute}, "storage busy, wait 1m0s")
}

type StorageStub struct {
	Storage

	CopyNextOutput     map[string]string
	CopyNextError      map[string]error
	CopyNextCalledWith []string
}

func (s *StorageStub) CopyNext(_ context.Context, _, after string) (string, error) {
	s.CopyNextCalledWith = append(s.CopyNextCalledWith, after)
	return s.CopyNextOutput[after], s.CopyNextError[after]
}
