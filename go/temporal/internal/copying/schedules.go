package copying

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"

	"github.com/gugabfigueiredo/gg-stack/go/temporal/reconcile"
)

const (
	scheduleSuffix = ":copy-schedule"
	schedulePage   = 100
)

// Plan is everything we declare about a schedule: what isn't here isn't set, and isn't compared.
type Plan struct {
	TaskQueue string
	Folder    string
	Every     time.Duration
	Overlap   enums.ScheduleOverlapPolicy
}

// CopyEvery plans a regular copy of one folder, skipped while the last one still runs.
func CopyEvery(taskQueue, folder string, every time.Duration) Plan {
	return Plan{
		TaskQueue: taskQueue,
		Folder:    folder,
		Every:     every,
		Overlap:   enums.SCHEDULE_OVERLAP_POLICY_SKIP,
	}
}

var _ reconcile.Live[Plan] = (*Schedules)(nil)

// Schedules reads and writes Plans as Temporal schedules, named by library.
type Schedules struct {
	client client.ScheduleClient
}

func NewSchedules(c client.ScheduleClient) *Schedules {
	return &Schedules{client: c}
}

func (s *Schedules) Names(ctx context.Context) ([]string, error) {
	list, err := s.client.List(ctx, client.ScheduleListOptions{PageSize: schedulePage})
	if err != nil {
		return nil, err
	}
	var names []string
	for list.HasNext() {
		entry, err := list.Next()
		if err != nil {
			return nil, err
		}
		// WHY: other programs keep their schedules in the same namespace.
		if library, ok := libraryOf(entry.ID); ok {
			names = append(names, library)
		}
	}
	return names, nil
}

func (s *Schedules) Get(ctx context.Context, library string) (Plan, error) {
	desc, err := s.client.GetHandle(ctx, scheduleID(library)).Describe(ctx)
	if _, ok := errors.AsType[*serviceerror.NotFound](err); ok {
		return Plan{}, reconcile.ErrMissing
	}
	if err != nil {
		return Plan{}, err
	}
	return planOrZero(desc.Schedule), nil
}

func (s *Schedules) Create(ctx context.Context, library string, plan Plan) error {
	_, err := s.client.Create(ctx, client.ScheduleOptions{
		ID:      scheduleID(library),
		Spec:    plan.spec(),
		Action:  plan.action(library),
		Overlap: plan.Overlap,
	})
	if errors.Is(err, temporal.ErrScheduleAlreadyRunning) {
		// WHY: several workers start at once, and another one got here first.
		return s.Update(ctx, library, plan)
	}
	return err
}

func (s *Schedules) Update(ctx context.Context, library string, plan Plan) error {
	return s.client.GetHandle(ctx, scheduleID(library)).Update(ctx, client.ScheduleUpdateOptions{
		DoUpdate: func(live client.ScheduleUpdateInput) (*client.ScheduleUpdate, error) {
			// WHY: State stays as it is, or a deploy would resume a schedule that somebody paused.
			schedule := live.Description.Schedule
			spec := plan.spec()
			schedule.Spec = &spec
			schedule.Action = plan.action(library)
			schedule.Policy = &client.SchedulePolicies{Overlap: plan.Overlap}
			return &client.ScheduleUpdate{Schedule: &schedule}, nil
		},
	})
}

func (p Plan) spec() client.ScheduleSpec {
	return client.ScheduleSpec{Intervals: []client.ScheduleIntervalSpec{{Every: p.Every}}}
}

func (p Plan) action(library string) *client.ScheduleWorkflowAction {
	return &client.ScheduleWorkflowAction{
		ID:        WorkflowID(library),
		Workflow:  CopyWorkflow,
		TaskQueue: p.TaskQueue,
		Args:      []any{CopyInput{Folders: []Folder{{Name: p.Folder}}}},
	}
}

func planOrZero(live client.Schedule) Plan {
	action, ok := live.Action.(*client.ScheduleWorkflowAction)
	if !ok || len(action.Args) != 1 || live.Policy == nil || !onlyInterval(live.Spec) {
		return Plan{}
	}
	if action.Workflow != registeredName(CopyWorkflow) {
		return Plan{}
	}
	arg, ok := action.Args[0].(*commonpb.Payload)
	if !ok {
		return Plan{}
	}
	var input CopyInput
	if err := converter.GetDefaultDataConverter().FromPayload(arg, &input); err != nil || !onlyFolder(input) {
		return Plan{}
	}
	return Plan{
		TaskQueue: action.TaskQueue,
		Folder:    input.Folders[0].Name,
		Every:     live.Spec.Intervals[0].Every,
		Overlap:   live.Policy.Overlap,
	}
}

func onlyInterval(spec *client.ScheduleSpec) bool {
	return spec != nil && len(spec.Intervals) == 1 && spec.Intervals[0].Offset == 0 &&
		len(spec.Calendars) == 0 && len(spec.CronExpressions) == 0 && len(spec.Skip) == 0 &&
		spec.StartAt.IsZero() && spec.EndAt.IsZero() && spec.Jitter == 0
}

func onlyFolder(input CopyInput) bool {
	return input.CheckpointEvery == 0 && len(input.Folders) == 1 && input.Folders[0] == (Folder{Name: input.Folders[0].Name})
}

func registeredName(workflow any) string {
	// WHY: the server answers with the name the SDK took from the function, and the SDK doesn't export how it does that.
	name := runtime.FuncForPC(reflect.ValueOf(workflow).Pointer()).Name()
	return name[strings.LastIndex(name, ".")+1:]
}

func scheduleID(library string) string {
	return fmt.Sprintf("library:%s%s", library, scheduleSuffix)
}

func libraryOf(scheduleID string) (string, bool) {
	rest, isLibrary := strings.CutPrefix(scheduleID, "library:")
	library, isCopy := strings.CutSuffix(rest, scheduleSuffix)
	return library, isLibrary && isCopy
}
