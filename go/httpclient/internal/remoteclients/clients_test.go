package remoteclients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remoteapi"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/retrypolicy"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/sessionresolver"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
)

func TestClients_ForUser(t *testing.T) {
	items := []remoteapi.Item{{ID: "1", Name: "first"}}
	fresh, stale := fixedNow.Add(time.Hour), fixedNow.Add(time.Minute)

	tt := []struct {
		name              string
		stored            Credentials
		remote            *RemoteFake
		callers           int
		expectedOutput    []remoteapi.Item
		expectedStored    Credentials
		expectedExchanged []string
		expectedError     error
	}{
		{
			name:           "stored token works - should use it",
			stored:         Credentials{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: fresh},
			remote:         &RemoteFake{Access: "a1", Refresh: "r1"},
			callers:        1,
			expectedOutput: items,
			expectedStored: Credentials{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: fresh},
		},
		{
			name:              "stored token about to expire - should exchange it first and save the pair",
			stored:            Credentials{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: stale},
			remote:            &RemoteFake{Access: "a1", Refresh: "r1"},
			callers:           1,
			expectedOutput:    items,
			expectedStored:    Credentials{AccessToken: "a2", RefreshToken: "r2", ExpiresAt: fresh},
			expectedExchanged: []string{"r1"},
		},
		{
			name:              "stored token refused for several callers at once - should exchange it once",
			stored:            Credentials{AccessToken: "revoked", RefreshToken: "r1", ExpiresAt: fresh},
			remote:            &RemoteFake{Access: "a1", Refresh: "r1"},
			callers:           5,
			expectedOutput:    items,
			expectedStored:    Credentials{AccessToken: "a2", RefreshToken: "r2", ExpiresAt: fresh},
			expectedExchanged: []string{"r1"},
		},
		{
			name:              "refresh token dead - should return ErrGrantRefused and keep what is stored",
			stored:            Credentials{AccessToken: "revoked", RefreshToken: "dead", ExpiresAt: fresh},
			remote:            &RemoteFake{Access: "a1", Refresh: "r1"},
			callers:           1,
			expectedStored:    Credentials{AccessToken: "revoked", RefreshToken: "dead", ExpiresAt: fresh},
			expectedExchanged: []string{"dead"},
			expectedError:     remoteapi.ErrGrantRefused,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.remote)
			defer srv.Close()
			store := &StoreFake{stored: map[string]Credentials{"alice": tc.stored}}
			client := newClients(store, srv.URL).ForUser("alice")

			var wg sync.WaitGroup
			for range tc.callers {
				wg.Go(func() {
					output, err := collect(client.Items(context.Background()))
					assert.ErrorIs(t, err, tc.expectedError)
					assert.NotErrorIs(t, err, apierror.ErrNoAnswer)
					assert.Equal(t, tc.expectedOutput, output)
				})
			}
			wg.Wait()
			assert.Equal(t, tc.expectedStored, store.stored["alice"])
			assert.Equal(t, tc.expectedExchanged, tc.remote.Exchanged)
		})
	}
}

func TestClients_ForUser_AnotherProcessRefreshedFirst(t *testing.T) {
	fresh := fixedNow.Add(time.Hour)
	remote := &RemoteFake{Access: "a1", Refresh: "r1"}
	srv := httptest.NewServer(remote)
	defer srv.Close()
	store := &StoreFake{stored: map[string]Credentials{
		"alice": {AccessToken: "revoked", RefreshToken: "r1", ExpiresAt: fresh},
	}}
	ours, theirs := newClients(store, srv.URL).ForUser("alice"), newClients(store, srv.URL).ForUser("alice")

	var wg sync.WaitGroup
	for _, client := range []*remoteapi.Client{ours, theirs} {
		wg.Go(func() {
			_, err := collect(client.Items(context.Background()))
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	assert.Equal(t, []string{"r1"}, remote.Exchanged)
}

func TestClients_ForUser_ThrottledTogether(t *testing.T) {
	remote := &RemoteFake{Access: "a1", Refresh: "r1", Throttle: 1}
	srv := httptest.NewServer(remote)
	defer srv.Close()
	credentials := Credentials{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: fixedNow.Add(time.Hour)}
	store := &StoreFake{stored: map[string]Credentials{"alice": credentials, "bob": credentials}}
	clients := newClients(store, srv.URL)

	_, err := collect(clients.ForUser("alice").Items(context.Background()))
	require.EqualError(t, err, "remoteapi: throttled: status 429")

	start := time.Now()
	_, err = collect(clients.ForUser("bob").Items(context.Background()))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(start), 900*time.Millisecond)
}

func TestClients_ForUser_Refused(t *testing.T) {
	remote := &RemoteFake{Access: "a1", Refusal: "access_withdrawn"}
	srv := httptest.NewServer(remote)
	defer srv.Close()

	output, err := collect(newClients(storeFor("alice"), srv.URL).ForUser("alice").Items(context.Background()))
	refusal, _ := errors.AsType[*apierror.Error](err)
	expected := &apierror.Error{Kind: apierror.ErrForbidden, Status: http.StatusForbidden, Code: "access_withdrawn"}
	assert.Equal(t, expected, refusal)
	assert.Empty(t, output)
	assert.Empty(t, remote.Exchanged)
}

func TestClients_ForUser_ExchangeFails(t *testing.T) {
	tt := []struct {
		name         string
		status       int
		expectedKind error
	}{
		{name: "token endpoint says conflict - should not pass for a taken export", status: 409, expectedKind: apierror.ErrUnknown},
		{name: "token endpoint not found - should not pass for a missing export", status: 404, expectedKind: apierror.ErrUnknown},
		{name: "token endpoint forbids - should not pass for a forbidden export", status: 403, expectedKind: apierror.ErrUnknown},
		{name: "token endpoint in trouble - should be unavailable", status: 503, expectedKind: apierror.ErrUnavailable},
		{name: "no tokens in the answer - should be unknown", status: 200, expectedKind: apierror.ErrUnknown},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var asked []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked = append(asked, r.URL.Path)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{}`)
			}))
			defer srv.Close()
			stale := Credentials{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: fixedNow}
			store := &StoreFake{stored: map[string]Credentials{"alice": stale}}

			err := newClients(store, srv.URL).ForUser("alice").StartExport(context.Background(), "x", timewindow.Window{})
			failure, _ := errors.AsType[*apierror.Error](err)
			require.NotNil(t, failure)
			assert.Equal(t, tc.expectedKind, failure.Kind)
			assert.NotErrorIs(t, err, remotejob.ErrExists)
			assert.Equal(t, []string{"/token"}, asked)
		})
	}
}

func TestClients_ForUser_Retry(t *testing.T) {
	tt := []struct {
		name           string
		retry          retrypolicy.Policy
		expectedOutput []remoteapi.Item
		expectedDown   int
		expectedError  error
	}{
		{
			name:          "no policy - should leave the failure to the caller",
			expectedDown:  1,
			expectedError: errors.New("remoteapi: unavailable: status 503"),
		},
		{
			name:           "policy for reads - should ride out the failures",
			retry:          retryReads,
			expectedOutput: []remoteapi.Item{{ID: "1", Name: "first"}},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			remote := &RemoteFake{Access: "a1", Down: 2}
			srv := httptest.NewServer(remote)
			defer srv.Close()
			clients := NewClients(storeFor("alice"), Options{BaseURL: srv.URL, Retry: tc.retry, Now: now})

			output, err := collect(clients.ForUser("alice").Items(context.Background()))
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
			assert.Equal(t, tc.expectedDown, remote.Down)
		})
	}
}

func retryReads(a retrypolicy.Attempt) (time.Duration, bool) {
	if a.Request.Method != http.MethodGet || a.Number == 3 {
		return 0, false
	}
	passing := a.Err != nil || a.Response.StatusCode == http.StatusServiceUnavailable
	return rand.N(time.Duration(a.Number) * 10 * time.Millisecond), passing
}

var fixedNow = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func newClients(store CredentialsStore, baseURL string) *Clients {
	return NewClients(store, Options{BaseURL: baseURL, Now: now})
}

func now() time.Time { return fixedNow }

func storeFor(userID string) *StoreFake {
	return &StoreFake{stored: map[string]Credentials{
		userID: {AccessToken: "a1", RefreshToken: "r1", ExpiresAt: fixedNow.Add(time.Hour)},
	}}
}

func collect(items iter.Seq2[remoteapi.Item, error]) ([]remoteapi.Item, error) {
	var out []remoteapi.Item
	for item, err := range items {
		if err != nil {
			return out, err
		}
		out = append(out, item)
	}
	return out, nil
}

type StoreFake struct {
	CredentialsStore

	mu     sync.Mutex
	stored map[string]Credentials

	UpdateError error
}

func (s *StoreFake) Update(
	ctx context.Context,
	userID string,
	change func(context.Context, Credentials) (Credentials, error),
) (Credentials, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.UpdateError != nil {
		return Credentials{}, s.UpdateError
	}
	changed, err := change(ctx, s.stored[userID])
	if err != nil {
		return Credentials{}, err
	}
	s.stored[userID] = changed
	return changed, nil
}

type RemoteFake struct {
	Access    string
	Refresh   string
	Throttle  int
	Down      int
	Refusal   string
	Exchanged []string

	mu sync.Mutex
}

func (p *RemoteFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case p.Throttle > 0:
		p.Throttle--
		w.WriteHeader(http.StatusTooManyRequests)
	case r.URL.Path == "/token":
		p.exchange(w, r)
	case p.Down > 0:
		p.Down--
		w.WriteHeader(http.StatusServiceUnavailable)
	case r.Header.Get("Authorization") != "Bearer "+p.Access:
		w.WriteHeader(http.StatusUnauthorized)
	case p.Refusal != "":
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, `{"code":%q}`, p.Refusal)
	default:
		fmt.Fprint(w, `{"items":[{"id":"1","name":"first"}]}`)
	}
}

func (p *RemoteFake) exchange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refreshToken"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	p.Exchanged = append(p.Exchanged, req.RefreshToken)
	if req.RefreshToken != p.Refresh {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"code":"invalid_grant"}`)
		return
	}
	p.Access, p.Refresh = "a2", "r2"
	fmt.Fprint(w, `{"accessToken":"a2","refreshToken":"r2","expiresIn":3600}`)
}

func TestUserSession_Resolve_NoNewRefreshToken(t *testing.T) {
	store := storeFor("alice")
	before := store.stored["alice"]
	remote := &ExchangerStub{ExchangeOutput: remoteapi.Token{AccessToken: "a2", ExpiresIn: 3600}}
	user := &userSession{userID: "alice", store: store, remote: remote, now: now}

	output, err := user.Resolve(context.Background(), before.AccessToken)
	require.NoError(t, err)
	expires := now().UTC().Add(time.Hour)
	assert.Equal(t, sessionresolver.Session{Token: "a2", ExpiresAt: expires}, output)
	assert.Equal(t, Credentials{AccessToken: "a2", RefreshToken: before.RefreshToken, ExpiresAt: expires}, store.stored["alice"])
}

func TestUserSession_Resolve_Failures(t *testing.T) {
	tt := []struct {
		name          string
		token         remoteapi.Token
		updateError   error
		expectedError error
	}{
		{
			name:          "no access token in the answer - should keep what is stored",
			token:         remoteapi.Token{RefreshToken: "r2"},
			expectedError: fmt.Errorf("session of user alice: %w", errNoAccessToken),
		},
		{
			name:          "store down - should return the error and no session",
			updateError:   assert.AnError,
			expectedError: fmt.Errorf("session of user alice: %w", assert.AnError),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			store := storeFor("alice")
			store.UpdateError = tc.updateError
			before := store.stored["alice"]
			user := &userSession{userID: "alice", store: store, remote: &ExchangerStub{ExchangeOutput: tc.token}, now: now}

			output, err := user.Resolve(context.Background(), "a1")
			assert.EqualError(t, err, tc.expectedError.Error())
			assert.Empty(t, output)
			assert.Equal(t, before, store.stored["alice"])
		})
	}
}

func TestNewClients_Defaults(t *testing.T) {
	c := NewClients(nil, Options{})
	assert.Equal(t, defaultReplicas, c.opts.Replicas)
	assert.WithinDuration(t, time.Now(), c.opts.Now(), time.Minute)
}

type ExchangerStub struct {
	Exchanger

	ExchangeOutput remoteapi.Token
}

func (s *ExchangerStub) Exchange(context.Context, string) (remoteapi.Token, error) {
	return s.ExchangeOutput, nil
}
