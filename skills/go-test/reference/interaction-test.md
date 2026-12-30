# Reference: the interaction test

For the minority of tests where the *calls* are the assertion, not the returned
value — an orchestrator that must hit three collaborators in the right shape, a
retry that must not re-issue a request, a revoke that must be skipped. When the
returned value is the assertion, use `table-test.md` instead.

Use `github.com/stretchr/testify/mock`: `On(...)` sets each expectation with
concrete arguments, and `AssertExpectations(t)` on every mock proves none was
skipped.

## The mock type

```go
type mockConfigService struct {
	mock.Mock
	domain.IConfigService
}

func (m *mockConfigService) GetConfig(ctx context.Context, accountID, integrationID string) (domain.Config, error) {
	args := m.Called(ctx, accountID, integrationID)
	return args.Get(0).(domain.Config), args.Error(1)
}
```

**Both embeds are doing work.** `mock.Mock` gives the recorder, `On` and
`AssertExpectations`. The nil-embedded `domain.IConfigService` gives the rest
of the interface for free — the same trick a table stub uses — so a method the
test never exercises panics loudly instead of needing a body. Add a
`var _ domain.IConfigService = (*mockConfigService)(nil)` if the mock is shared
outside the file and the compile-time check is worth having.

Methods are always pointer receivers: the embedded recorder is mutated.

## The test

```go
func TestGetCustomers_FiltersUnavailableCustomers(t *testing.T) {
	all := []Customer{
		{ID: "cust-enabled", Status: "ENABLED"},
		{ID: "cust-test", Status: "ENABLED", IsTestAccount: true},
		{ID: "cust-not-enabled", Status: "CUSTOMER_NOT_ENABLED"},
	}

	client := &mockClient{}
	creds := &mockCredentialsRepo{}
	cfg := &mockConfigService{}

	cfg.On("GetConfig", mock.Anything, testAccount.ID, IntegrationID).
		Return(configWithSelected("cust-enabled"), nil)
	creds.On("GetCredentials", mock.Anything, testAccount.ID, IntegrationID).
		Return(testCredentials(), nil)
	client.On("ListAccessibleCustomers", mock.Anything, mock.AnythingOfType("*oauth2.Token")).
		Return(all, nil)

	svc := testService(client, creds, cfg)
	out, err := svc.GetCustomers(context.Background(), GetCustomersInput{Account: testAccount})

	require.NoError(t, err)
	assert.Equal(t, []Customer{{ID: "cust-enabled", Status: "ENABLED"}}, out.Customers)

	client.AssertExpectations(t)
	creds.AssertExpectations(t)
	cfg.AssertExpectations(t)
}
```

## Optional: method values instead of method-name strings

testify matches on the method *name* as a string, so renaming `GetConfig`
leaves `cfg.On("GetConfig", …)` compiling while it quietly stops matching. If
the codebase already has a wrapper that takes the method value, use it
(`cfg.On(cfg.GetConfig, …)`) — a rename is then a compile error. If it doesn't
and the risk matters, this is the whole wrapper; put it in one shared test
helper module rather than re-implementing it per repo:

```go
package testmock

import (
	"reflect"
	"runtime"
	"strings"

	"github.com/stretchr/testify/mock"
)

type Mock struct {
	mock.Mock
}

func (m *Mock) On(method any, arguments ...any) *mock.Call {
	return m.Mock.On(getMethodName(method), arguments...)
}

func (m *Mock) AssertCalled(t mock.TestingT, method any, arguments ...any) bool {
	return m.Mock.AssertCalled(t, getMethodName(method), arguments...)
}

func (m *Mock) AssertNotCalled(t mock.TestingT, method any, arguments ...any) bool {
	return m.Mock.AssertNotCalled(t, getMethodName(method), arguments...)
}

func (m *Mock) AssertNumberOfCalls(t mock.TestingT, method any, expectedCalls int) bool {
	return m.Mock.AssertNumberOfCalls(t, getMethodName(method), expectedCalls)
}

// getMethodName resolves a method value to the bare method name testify expects.
// A method value's runtime name is package-qualified and carries a "-fm" suffix
// (e.g. "github.com/org/repo/pkg.(*Client).Fetch-fm"), so take the segment after
// the final dot and drop everything from the hyphen.
func getMethodName(m any) string {
	if methodName, ok := m.(string); ok {
		return methodName
	}

	v := reflect.ValueOf(m)
	if v.Kind() != reflect.Func {
		panic("method must be a string or a function")
	}

	f := runtime.FuncForPC(v.Pointer())
	if f == nil {
		panic("Could not retrieve function metadata")
	}

	fullName := f.Name()
	lastDot := strings.LastIndex(fullName, ".")
	if lastDot == -1 {
		return fullName
	}

	return strings.Split(fullName[lastDot+1:], "-")[0]
}
```

Embed this `Mock` in place of `mock.Mock`; everything else above is unchanged.

## Rules

**Arguments are concrete.** `mock.Anything` is for the context argument.
`mock.AnythingOfType` is for a value the test genuinely cannot construct, like an
`*oauth2.Token` minted inside the call. Everything else is spelled out, for the
same reason expectations are whole structs: a wildcard is an assertion you didn't
write.

**`AssertExpectations` on every mock, at the end.** Without it an expectation
that was set and never met passes silently. It is the half of the assertion that
says "and nothing was skipped".

**Case names follow the same rule as everywhere else** —
`<scenario> - should <expectation>`. These tests are often written one-per-func
rather than as a table; the function name then carries the scenario and the
expectation in the same order: `TestGetCustomers_FiltersUnavailableCustomers`.
Prefer a table with a `mocker func()` field (see `temporal-test.md`) once there
are more than about three variants of the same call.

**Still assert the returned value when there is one.** An interaction test is not
an excuse to skip `assert.Equal` on the output — it adds call assertions, it does
not replace output assertions.
