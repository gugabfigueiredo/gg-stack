# Reference: the Temporal workflow test

The table model, extended for workflows. Same struct layout, same naming, same
assertions — three additions: a suite that owns the test environment, child
workflows faked through a generic future stub, and a per-case `mocker` closure
for the activity expectations that can't be expressed as plain data.

## The suite

One per package, in `suite_test.go`. `SetupMocks` re-creates the environment
before every case, so cases stay isolated even though the suite is shared.

```go
package testing

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/testsuite"
)

type UnitTestSuite struct {
	suite.Suite
	testsuite.WorkflowTestSuite

	workflowEnv *testsuite.TestWorkflowEnvironment
	activityEnv *testsuite.TestActivityEnvironment
}

func (s *UnitTestSuite) SetupTest() {
	s.SetLogger(log.NewStructuredLogger(slog.Default().With("context", "workflow-test")))
	s.workflowEnv = s.NewTestWorkflowEnvironment()
	s.activityEnv = s.NewTestActivityEnvironment()
}

func (s *UnitTestSuite) SetupMocks(mocker func(s *UnitTestSuite)) {
	s.SetupTest()
	if mocker != nil {
		mocker(s)
	}
}

func TestUnitTestSuite(t *testing.T) {
	suite.Run(t, new(UnitTestSuite))
}
```

## Child-workflow stubs

A workflow's collaborators return `workflow.ChildWorkflowFuture`. One generic
stub covers every one of them: `Result` and `Error` are the data a case sets,
`Workload` simulates elapsed workflow time so duration assertions are real, and
`NotReady` models a future that never resolves. Put these in `stubs.go` —
package-level, shared by every test in the package, exactly like table stubs.

```go
package testing

import (
	"errors"
	"time"

	"go.temporal.io/sdk/workflow"
)

type FutureStub[T any] struct {
	workflow.ChildWorkflowFuture

	Result   T
	Error    error
	NotReady bool

	Workload func(f FutureStub[T])
}

func (f FutureStub[T]) Get(_ workflow.Context, output any) error {
	if f.Workload != nil {
		f.Workload(f)
	}
	if f.Error != nil {
		return f.Error
	}
	switch p := output.(type) {
	case *T:
		*p = f.Result
	default:
		return errors.New("unsupported type or output is not a pointer")
	}
	return nil
}

func (f FutureStub[T]) IsReady() bool { return !f.NotReady }

type PaymentStub struct {
	ChargeResult   orders.ChargeOutput
	ChargeError    error
	ChargeWorkload time.Duration
	ChargeNotReady bool
}

func (s PaymentStub) ExecuteCharge(ctx workflow.Context, _ orders.ChargeInput) workflow.ChildWorkflowFuture {
	return FutureStub[orders.ChargeOutput]{
		Result: s.ChargeResult,
		Error:  s.ChargeError,
		Workload: func(f FutureStub[orders.ChargeOutput]) {
			if s.ChargeWorkload > 0 {
				_ = workflow.Sleep(ctx, s.ChargeWorkload)
			}
		},
		NotReady: s.ChargeNotReady,
	}
}
```

The `XResult` / `XError` / `XWorkload` / `XNotReady` field set per method is the
Temporal analogue of `XOutput` / `XError` on a plain stub.

## The test

```go
func (s *UnitTestSuite) TestFulfilOrderWorkflow() {
	notifyActivity := new(notify.NotifyActivity)
	inventoryActivity := new(orders.InventoryActivity)
	startTime := time.Date(2024, time.August, 16, 0, 0, 0, 0, time.UTC)

	tt := []struct {
		name           string
		input          orders.FulfilOrderInput
		payment        orders.PaymentService
		shipping       orders.ShippingService
		mocker         func(s *UnitTestSuite)
		expectedOutput orders.FulfilOrderOutput
		expectedError  error
	}{
		{
			name:     "every stage succeeds - should return each stage's result and the total duration",
			input:    orders.FulfilOrderInput{Customer: orders.Customer{ID: "customer-id", Name: "customer-name"}},
			payment:  PaymentStub{ChargeWorkload: time.Second * 3, ChargeResult: orders.ChargeOutput{ReceiptID: "receipt-id"}},
			shipping: ShippingStub{DispatchWorkload: time.Second * 5},
			mocker: func(s *UnitTestSuite) {
				s.workflowEnv.SetStartTime(startTime)
				s.workflowEnv.OnActivity(inventoryActivity.Reserve, mock.Anything, mock.Anything).
					Return(orders.ReserveOutput{Backorder: 0}, nil)
				s.workflowEnv.OnActivity(notifyActivity.Notify, mock.Anything, notify.NotifyInput{
					Channel:  "success",
					Customer: "customer-name",
					Icon:     ":white_check_mark:",
				}).Return(nil)
			},
			expectedOutput: orders.FulfilOrderOutput{
				CustomerID: "customer-id",
				Duration:   time.Second * 8,
				Start:      startTime,
				Stop:       startTime.Add(time.Second * 8),
			},
		},
		{
			name:    "payment stage fails - should return the error and notify the error channel",
			input:   orders.FulfilOrderInput{Customer: orders.Customer{ID: "customer-id", Name: "customer-name"}},
			payment: PaymentStub{ChargeWorkload: time.Second * 3, ChargeError: assert.AnError},
			mocker: func(s *UnitTestSuite) {
				s.workflowEnv.OnActivity(notifyActivity.Notify, mock.Anything, notify.NotifyInput{
					Channel:    "error",
					Customer:   "customer-name",
					Icon:       ":x:",
					ErrMessage: "assert.AnError general error for testing",
				}).Return(nil)
			},
			expectedError: fmt.Errorf("workflow execution error (type: FulfilOrder, workflowID: default-test-workflow-id, runID: default-test-run-id): assert.AnError general error for testing"),
		},
	}

	config := orders.Config{SuccessChannel: "success", ErrorChannel: "error"}

	for _, tc := range tt {
		s.Run(tc.name, func() {
			s.SetupMocks(tc.mocker)

			orderWorkflow := orders.NewFulfilOrderWorkflow(config, tc.payment, tc.shipping)
			s.workflowEnv.ExecuteWorkflow(orderWorkflow.FulfilOrder, tc.input)

			s.True(s.workflowEnv.IsWorkflowCompleted())
			s.True(s.workflowEnv.AssertExpectations(s.T()))

			var output orders.FulfilOrderOutput
			err := s.workflowEnv.GetWorkflowResult(&output)
			if tc.expectedError != nil {
				s.Require().Error(err)
				s.EqualError(err, tc.expectedError.Error())
			} else {
				s.Require().NoError(err)
			}
			s.Equal(tc.expectedOutput, output)
		})
	}
}
```

## What differs from a plain table test

**`s.Run` and suite assertions, not `t.Run` and package-level testify.** Inside a
suite the receiver carries the assertions: `s.Equal`, `s.True`, `s.Require().NoError`.
Same semantics, same error-by-text rule.

**`SetupMocks(tc.mocker)` is the first line of every case**, and it rebuilds the
environment. A case that sets no activity expectations passes `nil`.

**The `mocker` field is the escape hatch, and only for activity expectations.**
Anything expressible as data belongs in a stub field on the table row. Reach for
`mocker` when the case needs `SetStartTime`, `OnActivity`, signals, or timers —
things the env owns rather than the workflow's collaborators.

**Activity expectations pin whole input structs**, the same rule as
`expectedOutput`: `OnActivity(activity.Method, mock.Anything, <the entire input>)`.
`mock.Anything` is for the context argument, not for payload fields you didn't
feel like writing out.

**`s.workflowEnv.AssertExpectations(s.T())` is asserted, not just called** — it
returns a bool, and wrapping it in `s.True` is what makes an unmet activity
expectation fail the case.

**Simulated durations are load-bearing.** `XWorkload` advances the test clock, so
`Duration`, `Start` and `Stop` in `expectedOutput` are real assertions about
stage ordering and overlap, not padding. Set `SetStartTime` in the mocker for any
case that asserts them.
