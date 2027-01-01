package remoteapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gugabfigueiredo/gg-stack/go/httpclient/apierror"
	"github.com/gugabfigueiredo/gg-stack/go/patterns/pages"
)

const (
	RequestsPerSecondForAllCallers = 10

	defaultBaseURL = "https://api.remote.test"
	defaultTimeout = 30 * time.Second
	defaultWait    = time.Second
	maxResponse    = 1 << 20
)

// ErrGrantRefused means the refresh token is dead: no exchange will work with it again.
var ErrGrantRefused = fmt.Errorf("refresh token refused: %w", apierror.ErrUnauthorized)

// Token is one exchange's result. RefreshToken is empty when the API sent none.
type Token struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Options tunes a Client. Transport is where the application adds sessions, pacing and retries.
type Options struct {
	BaseURL   string
	Timeout   time.Duration
	Transport http.RoundTripper
	Now       func() time.Time
}

type Client struct {
	http    *http.Client
	baseURL string
	now     func() time.Time
}

func NewClient(opts Options) *Client {
	if opts.BaseURL == "" {
		opts.BaseURL = defaultBaseURL
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Client{
		http: &http.Client{
			Timeout:   opts.Timeout,
			Transport: opts.Transport,
			// WHY: a session transport authorizes every hop, so following a redirect could hand the token to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		baseURL: strings.TrimRight(opts.BaseURL, "/"),
		now:     opts.Now,
	}
}

// Items yields every item, whatever number of pages they come in. An error is always the last value.
func (c *Client) Items(ctx context.Context) iter.Seq2[Item, error] {
	return c.items(ctx, "/items")
}

// Exchange trades a refresh token for a new access token; a new refresh token in the answer retires the old one.
func (c *Client) Exchange(ctx context.Context, refreshToken string) (Token, error) {
	resp, err := c.send(ctx, http.MethodPost, "/token", map[string]string{"refreshToken": refreshToken})
	if err != nil {
		return Token{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		refusal := c.refusal(resp)
		if !aboutTheSession(refusal) {
			refusal.Kind = apierror.ErrUnknown
		}
		// WHY: token endpoints can echo the credentials they were sent, and errors end up in logs.
		refusal.Code, refusal.Message = "", ""
		return Token{}, fmt.Errorf("remoteapi: exchange token: %w", refusal)
	}
	var token Token
	if err := decode(resp, &token); err != nil {
		return Token{}, err
	}
	return token, nil
}

// WHY: an exchange happens in the middle of another call, which hands its error on as its own;
// "not found" or "rejected" would then speak of what that call asked for.
func aboutTheSession(refusal *apierror.Error) bool {
	for _, kind := range []error{apierror.ErrForbidden, apierror.ErrNotFound, apierror.ErrRejected} {
		if errors.Is(refusal, kind) {
			return false
		}
	}
	return true
}

// Refused reports whether the API turned down the session, rather than what the session may do.
func Refused(resp *http.Response) bool {
	return kindOf(resp.StatusCode, resp.Header, "") == apierror.ErrUnauthorized
}

// Throttled reports whether the API asked for fewer requests, and for how long.
// A spent allowance isn't that: pausing everyone for a moment won't bring it back.
func Throttled(resp *http.Response) (time.Duration, bool) {
	if kindOf(resp.StatusCode, resp.Header, "") != apierror.ErrThrottled {
		return 0, false
	}
	wait := apierror.RetryAfter(resp.Header, time.Now())
	if wait <= 0 {
		return defaultWait, true
	}
	return wait, true
}

func kindOf(status int, header http.Header, code string) error {
	switch {
	case code == "invalid_grant":
		return ErrGrantRefused
	case code == "result_too_large":
		return ErrTooLarge
	case status == http.StatusForbidden && header.Get("X-Auth-Error") == "token_expired":
		return apierror.ErrUnauthorized
	case status == http.StatusTooManyRequests && header.Get("X-Limit") == "daily":
		return apierror.ErrSpent
	}
	return apierror.KindOf(status)
}

func (c *Client) items(ctx context.Context, path string) iter.Seq2[Item, error] {
	all := pages.All(ctx, func(ctx context.Context, cursor string) (pages.Page[Item], error) {
		var page struct {
			Items []Item `json:"items"`
			Next  string `json:"next"`
		}
		err := c.call(ctx, http.MethodGet, path+"?cursor="+url.QueryEscape(cursor), nil, &page)
		return pages.Page[Item]{Items: page.Items, Next: page.Next}, err
	})
	return func(yield func(Item, error) bool) {
		for item, err := range all {
			if errors.Is(err, pages.ErrStalled) {
				err = unexpected(0, err)
			}
			if !yield(item, err) {
				return
			}
		}
	}
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	resp, err := c.send(ctx, method, path, in)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("remoteapi: %w", c.refusal(resp))
	}
	return decode(resp, out)
}

func (c *Client) refusal(resp *http.Response) *apierror.Error {
	refusal := apierror.Read(resp, parseRefusal, c.now())
	refusal.Kind = kindOf(resp.StatusCode, resp.Header, refusal.Code)
	return refusal
}

func parseRefusal(body []byte) (code, message string) {
	var refusal struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &refusal); err != nil {
		return "", ""
	}
	return refusal.Code, refusal.Message
}

func (c *Client) send(ctx context.Context, method, path string, in any) (*http.Response, error) {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return nil, fmt.Errorf("remoteapi: encode request: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("remoteapi: build request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("remoteapi: send request: %w", apierror.NoAnswer(err))
	}
	return resp, nil
}

func decode(resp *http.Response, out any) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("remoteapi: read response: %w", apierror.NoAnswer(err))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return unexpected(resp.StatusCode, fmt.Errorf("decode response: %w", err))
	}
	return nil
}

func unexpected(status int, cause error) error {
	return fmt.Errorf("remoteapi: %w", &apierror.Error{Kind: apierror.ErrUnknown, Status: status, Cause: cause})
}
