package copying

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/reconcile"
)

func TestSchedules_Reconcile(t *testing.T) {
	errDown := errors.New("server down")
	daily := CopyEvery("copies", "photos", 24*time.Hour)
	declared := map[string]Plan{"home": daily}
	withArgs := func(args ...any) client.Schedule {
		schedule := scheduleFor("home", daily)
		schedule.Action.(*client.ScheduleWorkflowAction).Args = args
		return schedule
	}
	withSpec := func(spec client.ScheduleSpec) client.Schedule {
		schedule := scheduleFor("home", daily)
		schedule.Spec = &spec
		return schedule
	}
	withWorkflow := func(name any) client.Schedule {
		schedule := scheduleFor("home", daily)
		schedule.Action.(*client.ScheduleWorkflowAction).Workflow = name
		return schedule
	}
	withPolicy := func(policy *client.SchedulePolicies) client.Schedule {
		schedule := scheduleFor("home", daily)
		schedule.Policy = policy
		return schedule
	}
	paused := scheduleFor("home", CopyEvery("copies", "photos", time.Hour))
	paused.State = &client.ScheduleState{Paused: true, Note: "disk is full"}
	pausedDaily := scheduleFor("home", daily)
	pausedDaily.State = paused.State

	tt := []struct {
		name           string
		server         *ScheduleClientFake
		expectedOutput reconcile.Report
		expectedLive   map[string]client.Schedule
		expectedError  error
	}{
		{
			name:           "no schedule yet - should create it",
			server:         &ScheduleClientFake{},
			expectedOutput: reconcile.Report{Created: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "same schedule - should leave it",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)}},
			expectedOutput: reconcile.Report{Unchanged: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name: "another folder in the arguments - should update it",
			server: &ScheduleClientFake{Live: map[string]client.Schedule{
				"library:home:copy-schedule": withArgs(CopyInput{Folders: []Folder{{Name: "music"}}}),
			}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name: "arguments we never set - should replace them",
			server: &ScheduleClientFake{Live: map[string]client.Schedule{
				"library:home:copy-schedule": withArgs(CopyInput{Folders: []Folder{{Name: "photos", Progress: "a.txt"}}}),
			}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name: "a cron expression next to the interval - should replace both",
			server: &ScheduleClientFake{Live: map[string]client.Schedule{
				"library:home:copy-schedule": withSpec(client.ScheduleSpec{
					Intervals:       []client.ScheduleIntervalSpec{{Every: 24 * time.Hour}},
					CronExpressions: []string{"0 3 * * *"},
				}),
			}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "another workflow - should update it",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": withWorkflow("MoveWorkflow")}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "no arguments - should set them",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": withArgs()}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "an argument that isn't an input - should replace it",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": withArgs("photos")}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "an argument the server answers without encoding - should replace it",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": withArgs(unencoded{"photos"})}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "no policy - should set it",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": withPolicy(nil)}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "another overlap - should update it",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": withPolicy(&client.SchedulePolicies{Overlap: enums.SCHEDULE_OVERLAP_POLICY_ALLOW_ALL})}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name:           "paused by a person - should update it and leave it paused",
			server:         &ScheduleClientFake{Live: map[string]client.Schedule{"library:home:copy-schedule": paused}},
			expectedOutput: reconcile.Report{Updated: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": pausedDaily},
		},
		{
			name: "created by another worker in the meantime - should update that one",
			server: &ScheduleClientFake{
				Live:         map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", CopyEvery("copies", "photos", time.Hour))},
				MissingFirst: true,
			},
			expectedOutput: reconcile.Report{Created: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
		},
		{
			name: "schedules nobody declares - should report only ours and leave them all",
			server: &ScheduleClientFake{Live: map[string]client.Schedule{
				"library:home:copy-schedule": scheduleFor("home", daily),
				"library:old:copy-schedule":  scheduleFor("old", daily),
				"nightly-report":             {},
			}},
			expectedOutput: reconcile.Report{Unchanged: []string{"home"}, Undeclared: []string{"old"}},
			expectedLive: map[string]client.Schedule{
				"library:home:copy-schedule": scheduleFor("home", daily),
				"library:old:copy-schedule":  scheduleFor("old", daily),
				"nightly-report":             {},
			},
		},
		{
			name:          "server down - should return the errors instead of taking the schedule for missing",
			server:        &ScheduleClientFake{Error: errDown},
			expectedError: errors.New("reconcile home: read: server down\nlist what is live: server down"),
		},
		{
			name: "list breaks off - should return the error next to what was done",
			server: &ScheduleClientFake{
				Live:      map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
				NextError: errDown,
			},
			expectedOutput: reconcile.Report{Unchanged: []string{"home"}},
			expectedLive:   map[string]client.Schedule{"library:home:copy-schedule": scheduleFor("home", daily)},
			expectedError:  errors.New("list what is live: server down"),
		},
		{
			name:          "create refused - should return the error",
			server:        &ScheduleClientFake{WriteError: errDown},
			expectedError: errors.New("reconcile home: create: server down"),
		},
		{
			name: "update refused - should return the error and leave the schedule",
			server: &ScheduleClientFake{
				Live:       map[string]client.Schedule{"library:home:copy-schedule": withWorkflow("MoveWorkflow")},
				WriteError: errDown,
			},
			expectedLive:  map[string]client.Schedule{"library:home:copy-schedule": withWorkflow("MoveWorkflow")},
			expectedError: errors.New("reconcile home: update: server down"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := reconcile.Run(context.Background(), NewSchedules(tc.server), declared)
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedLive, tc.server.Live)
		})
	}
}

func TestRegisteredName_MatchesTheSDK(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(CopyWorkflow)
	var started string
	env.SetOnChildWorkflowStartedListener(func(info *workflow.Info, _ workflow.Context, _ converter.EncodedValues) {
		started = info.WorkflowType.Name
	})

	env.ExecuteWorkflow(func(ctx workflow.Context) error {
		return workflow.ExecuteChildWorkflow(ctx, CopyWorkflow, CopyInput{}).Get(ctx, nil)
	})

	assert.NoError(t, env.GetWorkflowError())
	assert.Equal(t, started, registeredName(CopyWorkflow))
}

func scheduleFor(library string, plan Plan) client.Schedule {
	spec := plan.spec()
	return client.Schedule{
		Action: asStored(plan.action(library)),
		Spec:   &spec,
		Policy: &client.SchedulePolicies{Overlap: enums.SCHEDULE_OVERLAP_POLICY_SKIP},
	}
}

type ScheduleClientFake struct {
	client.ScheduleClient
	Live         map[string]client.Schedule
	MissingFirst bool
	Error        error
	NextError    error
	WriteError   error
}

func (f *ScheduleClientFake) Create(ctx context.Context, opts client.ScheduleOptions) (client.ScheduleHandle, error) {
	if _, ok := f.Live[opts.ID]; ok {
		return nil, temporal.ErrScheduleAlreadyRunning
	}
	if f.WriteError != nil {
		return nil, f.WriteError
	}
	if f.Live == nil {
		f.Live = map[string]client.Schedule{}
	}
	f.Live[opts.ID] = client.Schedule{
		Action: asStored(opts.Action),
		Spec:   &opts.Spec,
		Policy: &client.SchedulePolicies{Overlap: opts.Overlap},
	}
	return nil, nil
}

func (f *ScheduleClientFake) GetHandle(ctx context.Context, id string) client.ScheduleHandle {
	return &ScheduleHandleFake{server: f, id: id}
}

func (f *ScheduleClientFake) List(ctx context.Context, opts client.ScheduleListOptions) (client.ScheduleListIterator, error) {
	if f.Error != nil {
		return nil, f.Error
	}
	return &ScheduleListFake{ids: slices.Sorted(maps.Keys(f.Live)), nextError: f.NextError}, nil
}

type ScheduleHandleFake struct {
	client.ScheduleHandle
	server *ScheduleClientFake
	id     string
}

func (h *ScheduleHandleFake) Describe(ctx context.Context) (*client.ScheduleDescription, error) {
	if h.server.Error != nil {
		return nil, h.server.Error
	}
	schedule, ok := h.server.Live[h.id]
	if !ok || h.server.MissingFirst {
		h.server.MissingFirst = false
		return nil, serviceerror.NewNotFound("no such schedule")
	}
	encoded, err := encodeArgs(schedule)
	return &client.ScheduleDescription{Schedule: encoded}, err
}

func (h *ScheduleHandleFake) Update(ctx context.Context, opts client.ScheduleUpdateOptions) error {
	desc, err := h.Describe(ctx)
	if err != nil {
		return err
	}
	update, err := opts.DoUpdate(client.ScheduleUpdateInput{Description: *desc})
	if err != nil {
		return err
	}
	if h.server.WriteError != nil {
		return h.server.WriteError
	}
	update.Schedule.Action = asStored(update.Schedule.Action)
	h.server.Live[h.id] = *update.Schedule
	return nil
}

type unencoded struct{ value any }

func asStored(action client.ScheduleAction) client.ScheduleAction {
	stored := *action.(*client.ScheduleWorkflowAction)
	if _, isName := stored.Workflow.(string); !isName {
		stored.Workflow = registeredName(stored.Workflow)
	}
	return &stored
}

func encodeArgs(schedule client.Schedule) (client.Schedule, error) {
	action, ok := schedule.Action.(*client.ScheduleWorkflowAction)
	if !ok {
		return schedule, nil
	}
	described := *action
	described.Args = nil
	for _, arg := range action.Args {
		if raw, ok := arg.(unencoded); ok {
			described.Args = append(described.Args, raw.value)
			continue
		}
		payload, err := converter.GetDefaultDataConverter().ToPayload(arg)
		if err != nil {
			return client.Schedule{}, err
		}
		described.Args = append(described.Args, payload)
	}
	schedule.Action = &described
	return schedule, nil
}

type ScheduleListFake struct {
	ids       []string
	nextError error
}

func (l *ScheduleListFake) HasNext() bool { return len(l.ids) > 0 }

func (l *ScheduleListFake) Next() (*client.ScheduleListEntry, error) {
	if l.nextError != nil {
		return nil, l.nextError
	}
	id := l.ids[0]
	l.ids = l.ids[1:]
	return &client.ScheduleListEntry{ID: id}, nil
}
