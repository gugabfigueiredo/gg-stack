# Reference: the table test

The default shape for any unit test. Copy it verbatim and substitute the types.
Everything below is self-contained — the code under test is declared so the
example reads on its own; in a real file only the `_test.go` half exists.

## Code under test

```go
package seats

import "context"

type Plan string

const (
	PlanEnterprise Plan = "enterprise"
	PlanTeam       Plan = "team"
	PlanFree       Plan = "free"
)

type Account struct {
	ID      string
	Plan    Plan
	SeatCap int
}

type Seat struct {
	AccountID string
	Email     string
	Active    bool
}

type ISeatRepository interface {
	GetAll(ctx context.Context) ([]Seat, error)
	Revoke(ctx context.Context, email string) error
}

type IAccountService interface {
	AllByPlans(ctx context.Context, plans []Plan) ([]Account, error)
}

type SeatService struct {
	seats    ISeatRepository
	accounts IAccountService
}

func NewSeatService(seats ISeatRepository, accounts IAccountService) SeatService {
	return SeatService{seats: seats, accounts: accounts}
}

// ActiveSeats returns the active seats of accounts on the given plans, each
// account truncated to its seat cap, ordered by plan rank then email.
func (s SeatService) ActiveSeats(ctx context.Context, plans []Plan) ([]Seat, error) {
	// …
}
```

## The test

```go
package seats

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeatService_ActiveSeats(t *testing.T) {
	tt := []struct {
		name                 string
		plans                []Plan
		seatRepository       ISeatRepository
		accountService       IAccountService
		expectedOutput       []Seat
		expectedPlansQueried []Plan
		expectedError        error
	}{
		{
			name:  "accounts across plans, one over its seat cap - should return the active seats within cap, ordered by plan",
			plans: []Plan{PlanEnterprise, PlanTeam},
			seatRepository: SeatRepositoryStub{
				GetAllOutput: []Seat{
					{AccountID: "account-team", Email: "a@team.test", Active: true},
					{AccountID: "account-enterprise", Email: "c@ent.test", Active: true},
					{AccountID: "account-enterprise", Email: "a@ent.test", Active: true},
					{AccountID: "account-enterprise", Email: "b@ent.test", Active: true},
				},
			},
			accountService: &AccountServiceStub{
				AllByPlansOutput: []Account{
					{ID: "account-enterprise", Plan: PlanEnterprise, SeatCap: 2},
					{ID: "account-team", Plan: PlanTeam, SeatCap: 5},
				},
			},
			expectedOutput: []Seat{
				{AccountID: "account-enterprise", Email: "a@ent.test", Active: true},
				{AccountID: "account-enterprise", Email: "b@ent.test", Active: true},
				{AccountID: "account-team", Email: "a@team.test", Active: true},
			},
			expectedPlansQueried: []Plan{PlanEnterprise, PlanTeam},
		},
		{
			name: "inactive seats only - should return nothing",
			seatRepository: SeatRepositoryStub{
				GetAllOutput: []Seat{
					{AccountID: "account-free", Email: "a@free.test"},
				},
			},
			accountService: &AccountServiceStub{
				AllByPlansOutput: []Account{
					{ID: "account-free", Plan: PlanFree, SeatCap: 1},
				},
			},
		},
		{
			name: "seat belongs to an account outside the queried plans - should skip it",
			seatRepository: SeatRepositoryStub{
				GetAllOutput: []Seat{
					{AccountID: "account-unknown", Email: "a@unknown.test", Active: true},
				},
			},
			accountService: &AccountServiceStub{},
		},
		{
			name:           "seat repository fails - should return the error",
			seatRepository: SeatRepositoryStub{GetAllError: assert.AnError},
			expectedError:  assert.AnError,
		},
		{
			name: "account service fails - should return the error",
			seatRepository: SeatRepositoryStub{
				GetAllOutput: []Seat{
					{AccountID: "account-team", Email: "a@team.test", Active: true},
				},
			},
			accountService: &AccountServiceStub{AllByPlansError: assert.AnError},
			expectedError:  assert.AnError,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSeatService(tc.seatRepository, tc.accountService)
			output, err := s.ActiveSeats(context.Background(), tc.plans)
			if tc.expectedError != nil {
				require.EqualError(t, err, tc.expectedError.Error())
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			if tc.expectedPlansQueried != nil {
				assert.Equal(t, tc.expectedPlansQueried, tc.accountService.(*AccountServiceStub).AllByPlansCalledWith)
			}
		})
	}
}

type SeatRepositoryStub struct {
	ISeatRepository

	GetAllOutput []Seat
	GetAllError  error
}

func (s SeatRepositoryStub) GetAll(ctx context.Context) ([]Seat, error) {
	return s.GetAllOutput, s.GetAllError
}

type AccountServiceStub struct {
	IAccountService

	AllByPlansCalledWith []Plan
	AllByPlansOutput     []Account
	AllByPlansError      error
}

func (a *AccountServiceStub) AllByPlans(ctx context.Context, plans []Plan) ([]Account, error) {
	a.AllByPlansCalledWith = plans
	return a.AllByPlansOutput, a.AllByPlansError
}
```

## What each part is doing

**The table struct groups fields in one order: name, inputs, collaborators,
expectations.** Reading a row top to bottom tells you the whole scenario. Nothing
a case needs lives outside its row.

**Stubs embed the interface they satisfy** (`ISeatRepository`, `IAccountService`).
That is what makes a case cost two fields instead of every method on the
interface, and it makes an unexercised method panic loudly rather than silently
return a zero value. They are declared at the bottom of the file, package-level,
and shared by every test in the package — that is the only DRY this style wants.

**A stub is a value receiver unless it records.** `SeatRepositoryStub` is used as
`SeatRepositoryStub{…}`; `AccountServiceStub` records `AllByPlansCalledWith`, so
it needs a pointer receiver and is used as `&AccountServiceStub{…}`.

**`CalledWith` is paired with an `expected…CalledWith` table field**, so the
expectation about a forwarded argument lives where every other expectation lives.
A `CalledWith` field that no case reads is dead code — delete it or assert it.

**The loop body is trivial**: construct, call, branch on the error, assert. No
per-case setup, no conditionals on `tc` beyond the error branch and the optional
recorder check.

**Shared, immutable setup is hoisted above the loop**, never rebuilt per case:

```go
func TestSyncService_SyncSpecs(t *testing.T) {
	tt := []struct {
		name             string
		checkpoint       time.Time
		configRepository domain.ISyncConfigRepository
		accountService   domain.IAccountService
		expectedOutput   []domain.SyncSpec
	}{
		// cases
	}

	log := slog.New(slog.DiscardHandler)
	specService := cron.NewScheduleSpecService()

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSyncService(log, tc.configRepository, specService, nil, tc.accountService)
			output, err := s.SyncSpecs(context.Background(), tc.checkpoint)
			require.NoError(t, err)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}
```

**Errors are compared by printed text.** `require.EqualError` leaves wrapping,
joining and order free to change without touching tests. `require.Error` before
it is redundant — `EqualError` already fails on nil.

**`assert.Equal` on the whole output runs in the error path too, deliberately.**
With `expectedOutput` unset it pins "no partial output on error". Do not add an
early `return` to the error branch.

**Helpers are for inputs, never for expectations.** A `newScheduleSpec("0 2 * * *")`
that hides a constructor the test doesn't care about is right. An `acct(id, plan)`
helper on the `expectedOutput` side is wrong — it hides the fields whose drift
this whole style exists to catch.

**Duplication between cases is the price of isolation and is worth paying.** Do
not refactor cases into shared fixtures or a base case with overrides.
