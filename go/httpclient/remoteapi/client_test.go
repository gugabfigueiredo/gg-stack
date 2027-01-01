package remoteapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/remotejob"
	"github.com/gugabfigueiredo/gg-stack/go/httpclient/timewindow"
	"github.com/gugabfigueiredo/gg-stack/go/patterns/pages"
)

func TestClient_Exchange(t *testing.T) {
	tt := []struct {
		name           string
		status         int
		body           string
		expectedOutput Token
		expectedError  error
	}{
		{
			name:           "grant accepted - should return the new pair",
			status:         http.StatusOK,
			body:           `{"accessToken":"a2","refreshToken":"r2","expiresIn":3600}`,
			expectedOutput: Token{AccessToken: "a2", RefreshToken: "r2", ExpiresIn: 3600},
		},
		{
			name:          "grant refused - should return ErrGrantRefused",
			status:        http.StatusBadRequest,
			body:          `{"code":"invalid_grant","message":"unknown token r1"}`,
			expectedError: errors.New("remoteapi: exchange token: refresh token refused: unauthorized: status 400"),
		},
		{
			name:          "refused for another reason - should not say the grant was refused",
			status:        http.StatusBadRequest,
			body:          `{"code":"malformed_request","message":"bad body"}`,
			expectedError: errors.New("remoteapi: exchange token: unknown failure: status 400"),
		},
		{
			name:          "too many exchanges - should not say the grant was refused",
			status:        http.StatusTooManyRequests,
			expectedError: errors.New("remoteapi: exchange token: throttled: status 429"),
		},
		{
			name:          "token endpoint down - should not say the grant was refused",
			status:        http.StatusServiceUnavailable,
			expectedError: errors.New("remoteapi: exchange token: unavailable: status 503"),
		},
		{
			name:          "server echoes the credentials - should leave them out of the error",
			status:        http.StatusInternalServerError,
			body:          `{"code":"r1","message":"cannot process r1"}`,
			expectedError: errors.New("remoteapi: exchange token: unavailable: status 500"),
		},
		{
			name:          "answer isn't the expected shape - should return the error and no half pair",
			status:        http.StatusOK,
			body:          `{"accessToken":"a2","refreshToken":2}`,
			expectedError: errors.New("remoteapi: unknown failure: status 200: decode response: json: cannot unmarshal number into Go struct field Token.refreshToken of type string"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(serve(map[string]response{"/token": {status: tc.status, body: tc.body}}))
			defer srv.Close()

			output, err := NewClient(Options{BaseURL: srv.URL}).Exchange(context.Background(), "r1")
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestClient_Items(t *testing.T) {
	tt := []struct {
		name           string
		responses      map[string]response
		expectedOutput []Item
		expectedError  error
	}{
		{
			name: "two pages - should return the items of both",
			responses: map[string]response{
				"/items?cursor=":    {body: `{"items":[{"id":"1","name":"first"}],"next":"a b"}`},
				"/items?cursor=a+b": {body: `{"items":[{"id":"2","name":"second"}]}`},
			},
			expectedOutput: []Item{{ID: "1", Name: "first"}, {ID: "2", Name: "second"}},
		},
		{
			name: "second page fails - should return the first and the error",
			responses: map[string]response{
				"/items?cursor=":  {body: `{"items":[{"id":"1","name":"first"}],"next":"b"}`},
				"/items?cursor=b": {status: http.StatusBadGateway, body: "upstream down\n"},
			},
			expectedOutput: []Item{{ID: "1", Name: "first"}},
			expectedError:  errors.New("remoteapi: unavailable: status 502: upstream down"),
		},
		{
			name: "redirected - should refuse to follow",
			responses: map[string]response{
				"/items?cursor=": {status: http.StatusFound, header: map[string]string{"Location": "http://elsewhere.test"}},
			},
			expectedError: errors.New("remoteapi: unknown failure: status 302"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(serve(tc.responses))
			defer srv.Close()

			output, err := collect(NewClient(Options{BaseURL: srv.URL}).Items(context.Background()))
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestClient_Items_Refused(t *testing.T) {
	tt := []struct {
		name          string
		response      response
		expectedError *apierror.Error
	}{
		{
			name:          "session refused - should be unauthorized",
			response:      response{status: http.StatusUnauthorized},
			expectedError: &apierror.Error{Kind: apierror.ErrUnauthorized, Status: http.StatusUnauthorized},
		},
		{
			name:          "session refused in this API's own way - should be unauthorized, not forbidden",
			response:      response{status: http.StatusForbidden, header: map[string]string{"X-Auth-Error": "token_expired"}},
			expectedError: &apierror.Error{Kind: apierror.ErrUnauthorized, Status: http.StatusForbidden},
		},
		{
			name:     "not allowed - should be forbidden, in the API's own words",
			response: response{status: http.StatusForbidden, body: `{"code":"missing_scope","message":"needs read"}`},
			expectedError: &apierror.Error{
				Kind: apierror.ErrForbidden, Status: http.StatusForbidden, Code: "missing_scope", Message: "needs read",
			},
		},
		{
			name:          "code more exact than its status - should be of the kind the code says",
			response:      response{status: http.StatusBadRequest, body: `{"code":"result_too_large"}`},
			expectedError: &apierror.Error{Kind: ErrTooLarge, Status: http.StatusBadRequest, Code: "result_too_large"},
		},
		{
			name:          "code nobody knows - should be of the kind its status has",
			response:      response{status: http.StatusBadRequest, body: `{"code":"moon_phase"}`},
			expectedError: &apierror.Error{Kind: apierror.ErrRejected, Status: http.StatusBadRequest, Code: "moon_phase"},
		},
		{
			name:          "redirected instead of answered - should be unknown",
			response:      response{status: http.StatusFound, body: "over there"},
			expectedError: &apierror.Error{Kind: apierror.ErrUnknown, Status: http.StatusFound, Message: "over there"},
		},
		{
			name:     "API in trouble - should be unavailable with the wait",
			response: response{status: http.StatusServiceUnavailable, header: map[string]string{"Retry-After": "5"}, body: "try later"},
			expectedError: &apierror.Error{
				Kind: apierror.ErrUnavailable, Status: http.StatusServiceUnavailable, Message: "try later", Wait: 5 * time.Second,
			},
		},
		{
			name:          "too many requests at once - should be throttled with the wait",
			response:      response{status: http.StatusTooManyRequests, header: map[string]string{"Retry-After": "2"}},
			expectedError: &apierror.Error{Kind: apierror.ErrThrottled, Status: http.StatusTooManyRequests, Wait: 2 * time.Second},
		},
		{
			name:          "too many requests with a mark nobody knows - should be throttled",
			response:      response{status: http.StatusTooManyRequests, header: map[string]string{"X-Limit": "weekly"}},
			expectedError: &apierror.Error{Kind: apierror.ErrThrottled, Status: http.StatusTooManyRequests},
		},
		{
			name: "day's requests used up - should be spent with the wait",
			response: response{
				status: http.StatusTooManyRequests,
				header: map[string]string{"X-Limit": "daily", "Retry-After": "3600"},
			},
			expectedError: &apierror.Error{Kind: apierror.ErrSpent, Status: http.StatusTooManyRequests, Wait: time.Hour},
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(serve(map[string]response{"/items?cursor=": tc.response}))
			defer srv.Close()

			output, err := collect(NewClient(Options{BaseURL: srv.URL}).Items(context.Background()))
			refusal, _ := errors.AsType[*apierror.Error](err)
			assert.Equal(t, tc.expectedError, refusal)
			assert.Empty(t, output)
		})
	}
}

func TestClient_NoAnswer(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	malformed := httptest.NewServer(serve(map[string]response{"/items?cursor=": {body: `{"items":[{"id":1}]}`}}))
	defer malformed.Close()
	cutShort := httptest.NewServer(serve(map[string]response{"/items?cursor=": {body: `{"items":[{"id":"1"}`}}))
	defer cutShort.Close()
	brokenOff := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		fmt.Fprint(w, `{"items":[`)
	}))
	defer brokenOff.Close()
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer silent.Close()
	// WHY: closed last, or the next server may be given its port and answer.
	down.Close()

	tt := []struct {
		name          string
		baseURL       string
		expectedKind  error
		expectedError string
	}{
		{
			name:          "base URL isn't one - should fail before sending",
			baseURL:       "://",
			expectedError: "remoteapi: build request: ",
		},
		{
			name:          "API down - should be no answer",
			baseURL:       down.URL,
			expectedKind:  apierror.ErrNoAnswer,
			expectedError: "remoteapi: send request: ",
		},
		{
			name:          "API never answers - should be no answer after the timeout",
			baseURL:       silent.URL,
			expectedKind:  apierror.ErrNoAnswer,
			expectedError: "Client.Timeout exceeded",
		},
		{
			name:          "answer of another shape - should be unknown",
			baseURL:       malformed.URL,
			expectedKind:  apierror.ErrUnknown,
			expectedError: "unknown failure: status 200: decode response: json: cannot unmarshal number",
		},
		{
			name:          "answer cut short - should be unknown, without its items",
			baseURL:       cutShort.URL,
			expectedKind:  apierror.ErrUnknown,
			expectedError: "decode response: unexpected end of JSON input",
		},
		{
			name:          "connection breaks during the answer - should be no answer",
			baseURL:       brokenOff.URL,
			expectedKind:  apierror.ErrNoAnswer,
			expectedError: "read response: no answer: unexpected EOF",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			output, err := collect(NewClient(Options{BaseURL: tc.baseURL, Timeout: 100 * time.Millisecond}).Items(context.Background()))
			refusal, _ := errors.AsType[*apierror.Error](err)
			if tc.expectedKind != nil {
				assert.ErrorIs(t, refusal, tc.expectedKind)
			}
			assert.ErrorContains(t, err, tc.expectedError)
			assert.Empty(t, output)
		})
	}
}

func TestClient_Exchange_NoAnswer(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	output, err := NewClient(Options{BaseURL: down.URL}).Exchange(context.Background(), "r1")
	assert.ErrorContains(t, err, "remoteapi: send request: ")
	assert.ErrorIs(t, err, apierror.ErrNoAnswer)
	assert.NotErrorIs(t, err, ErrGrantRefused)
	assert.Empty(t, output)
}

func TestClient_StartExport_UnsendableTime(t *testing.T) {
	far := timewindow.Window{To: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	err := NewClient(Options{}).StartExport(context.Background(), "a", far)
	assert.ErrorContains(t, err, "remoteapi: encode request: ")
}

func TestClient_ExportItems(t *testing.T) {
	srv := httptest.NewServer(serve(map[string]response{
		"/exports/a%2Fb/items?cursor=":  {body: `{"items":[{"id":"1"}],"next":"2"}`},
		"/exports/a%2Fb/items?cursor=2": {body: `{"items":[{"id":"2"}]}`},
	}))
	defer srv.Close()

	output, err := collect(NewClient(Options{BaseURL: srv.URL}).ExportItems(context.Background(), "a/b"))
	assert.NoError(t, err)
	assert.Equal(t, []Item{{ID: "1"}, {ID: "2"}}, output)
}

func TestClient_Items_Stalled(t *testing.T) {
	srv := httptest.NewServer(serve(map[string]response{
		"/items?cursor=":  {body: `{"items":[{"id":"1"}],"next":"a"}`},
		"/items?cursor=a": {body: `{"items":[{"id":"2"}],"next":"a"}`},
	}))
	defer srv.Close()

	_, err := collect(NewClient(Options{BaseURL: srv.URL}).Items(context.Background()))
	assert.ErrorIs(t, err, apierror.ErrUnknown)
	assert.ErrorIs(t, err, pages.ErrStalled)
}

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient(Options{})
	assert.Equal(t, defaultBaseURL, c.baseURL)
	assert.Equal(t, defaultTimeout, c.http.Timeout)
}

func TestClient_StartExport(t *testing.T) {
	ahead := time.FixedZone("ahead", 2*60*60)
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const expectedRequest = `PUT /exports/a%2Fb {"from":"2026-12-01T00:00:00Z","to":"2026-12-02T00:00:00Z"}`

	tt := []struct {
		name          string
		status        int
		expectedError error
	}{
		{
			name:   "new id - should start the export",
			status: http.StatusAccepted,
		},
		{
			name:          "id the API knows - should return ErrExists",
			status:        http.StatusConflict,
			expectedError: fmt.Errorf("remoteapi: export a/b: %w: rejected: status 409: {}", remotejob.ErrExists),
		},
		{
			name:          "any other refusal - should return what the API said",
			status:        http.StatusServiceUnavailable,
			expectedError: errors.New("remoteapi: unavailable: status 503: {}"),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				sent = r.Method + " " + r.URL.EscapedPath() + " " + string(body)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, `{}`)
			}))
			defer srv.Close()

			err := NewClient(Options{BaseURL: srv.URL}).
				StartExport(context.Background(), "a/b", timewindow.Window{From: from.In(ahead), To: from.AddDate(0, 0, 1).In(ahead)})
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, expectedRequest, sent)
		})
	}
}

func TestClient_ExportStatus(t *testing.T) {
	tt := []struct {
		name           string
		status         int
		body           string
		expectedOutput remotejob.Status
		expectedError  error
	}{
		{
			name:           "still queued - should be running",
			body:           `{"state":"queued"}`,
			expectedOutput: remotejob.Status{State: remotejob.Running},
		},
		{
			name:           "started - should be running",
			body:           `{"state":"running"}`,
			expectedOutput: remotejob.Status{State: remotejob.Running},
		},
		{
			name:           "gone before anyone read it - should be failed",
			body:           `{"state":"expired","reason":"kept for a day"}`,
			expectedOutput: remotejob.Status{State: remotejob.Failed, Reason: "kept for a day"},
		},
		{
			name:          "check refused - should return the refusal, not a failed export",
			status:        http.StatusServiceUnavailable,
			expectedError: errors.New("remoteapi: unavailable: status 503"),
		},
		{
			name:           "ready - should be done",
			body:           `{"state":"done"}`,
			expectedOutput: remotejob.Status{State: remotejob.Done},
		},
		{
			name:           "failed - should carry the reason",
			body:           `{"state":"failed","reason":"too big"}`,
			expectedOutput: remotejob.Status{State: remotejob.Failed, Reason: "too big"},
		},
		{
			name:          "state never seen before - should return an error instead of waiting on it",
			body:          `{"state":"paused"}`,
			expectedError: errors.New(`remoteapi: unknown failure: export state "paused"`),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(serve(map[string]response{"/exports/a%2Fb": {status: tc.status, body: tc.body}}))
			defer srv.Close()

			output, err := NewClient(Options{BaseURL: srv.URL}).ExportStatus(context.Background(), "a/b")
			if tc.expectedError != nil {
				assert.EqualError(t, err, tc.expectedError.Error())
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

func TestRefused(t *testing.T) {
	tt := []struct {
		name           string
		status         int
		header         http.Header
		expectedOutput bool
	}{
		{
			name:           "401 - should be a refused session",
			status:         http.StatusUnauthorized,
			expectedOutput: true,
		},
		{
			name:           "403 naming an expired token - should be a refused session",
			status:         http.StatusForbidden,
			header:         http.Header{"X-Auth-Error": {"token_expired"}},
			expectedOutput: true,
		},
		{
			name:   "any other status - should not be a refused session",
			status: http.StatusInternalServerError,
		},
		{
			name:   "403 for a missing permission - should not be a refused session",
			status: http.StatusForbidden,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedOutput, Refused(&http.Response{StatusCode: tc.status, Header: tc.header}))
		})
	}
}

func TestThrottled(t *testing.T) {
	tt := []struct {
		name           string
		status         int
		header         http.Header
		expectedWait   time.Duration
		expectedOutput bool
	}{
		{
			name:           "429 with a wait - should return it",
			status:         http.StatusTooManyRequests,
			header:         http.Header{"Retry-After": {"30"}},
			expectedWait:   30 * time.Second,
			expectedOutput: true,
		},
		{
			name:           "429 without a wait - should return the default",
			status:         http.StatusTooManyRequests,
			expectedWait:   defaultWait,
			expectedOutput: true,
		},
		{
			name:           "429 with a mark nobody knows - should be throttled",
			status:         http.StatusTooManyRequests,
			header:         http.Header{"X-Limit": {"weekly"}},
			expectedWait:   defaultWait,
			expectedOutput: true,
		},
		{
			name:   "429 for the whole day - should not be throttled",
			status: http.StatusTooManyRequests,
			header: http.Header{"X-Limit": {"daily"}, "Retry-After": {"3600"}},
		},
		{
			name:   "any other status - should not be throttled",
			status: http.StatusServiceUnavailable,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			wait, output := Throttled(&http.Response{StatusCode: tc.status, Header: tc.header})
			assert.Equal(t, tc.expectedWait, wait)
			assert.Equal(t, tc.expectedOutput, output)
		})
	}
}

type response struct {
	status int
	header map[string]string
	body   string
}

func serve(responses map[string]response) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		resp, ok := responses[r.URL.RequestURI()]
		if !ok {
			resp = response{status: http.StatusNotFound, body: r.URL.RequestURI()}
		}
		for k, v := range resp.header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(max(resp.status, http.StatusOK))
		fmt.Fprint(w, resp.body)
	}
}

func collect(items iter.Seq2[Item, error]) ([]Item, error) {
	var out []Item
	for item, err := range items {
		if err != nil {
			return out, err
		}
		out = append(out, item)
	}
	return out, nil
}
