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
var ErrGrantRefused = errors.New("remoteapi: refresh token refused")

// Token is one exchange's result. The refresh token that bought it no longer works.
type Token struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Options tunes a Client. Transport is where the application adds sessions, pacing and retries;
// Classify is where it says what a refusal means to it, returning nil for one it has no opinion on.
type Options struct {
	BaseURL   string
	Timeout   time.Duration
	Transport http.RoundTripper
	Classify  func(*apierror.Error) error
	Now       func() time.Time
}

type Client struct {
	http     *http.Client
	baseURL  string
	classify func(*apierror.Error) error
	now      func() time.Time
}

func NewClient(opts Options) *Client {
	if opts.BaseURL == "" {
		opts.BaseURL = defaultBaseURL
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.Classify == nil {
		opts.Classify = func(*apierror.Error) error { return nil }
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
		baseURL:  strings.TrimRight(opts.BaseURL, "/"),
		classify: opts.Classify,
		now:      opts.Now,
	}
}

// Items yields every item, whatever number of pages they come in. An error is always the last value.
func (c *Client) Items(ctx context.Context) iter.Seq2[Item, error] {
	return c.items(ctx, "/items")
}

// Exchange trades a refresh token for a new pair and retires the old one.
func (c *Client) Exchange(ctx context.Context, refreshToken string) (Token, error) {
	resp, err := c.send(ctx, http.MethodPost, "/token", map[string]string{"refreshToken": refreshToken})
	if err != nil {
		return Token{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		if apierror.Read(resp, parseRefusal, c.now()).Code == "invalid_grant" {
			return Token{}, ErrGrantRefused
		}
		// WHY: token endpoints can echo the credentials they were sent, and errors end up in logs.
		return Token{}, fmt.Errorf("remoteapi: exchange token: status %d", resp.StatusCode)
	}
	var token Token
	if err := decode(resp.Body, &token); err != nil {
		return Token{}, err
	}
	return token, nil
}

// Refused reports whether the API turned down the session, rather than what the session may do.
func Refused(resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return true
	case http.StatusForbidden:
		return resp.Header.Get("X-Auth-Error") == "token_expired"
	}
	return false
}

// Throttled reports whether the API asked for fewer requests, and for how long.
// A spent allowance isn't that: pausing everyone for a moment won't bring it back.
func Throttled(resp *http.Response) (time.Duration, bool) {
	if limitOf(resp) != apierror.ErrThrottled {
		return 0, false
	}
	wait := apierror.RetryAfter(resp.Header, time.Now())
	if wait <= 0 {
		return defaultWait, true
	}
	return wait, true
}

func limitOf(resp *http.Response) error {
	switch {
	case resp.StatusCode != http.StatusTooManyRequests:
		return nil
	case resp.Header.Get("X-Limit") == "daily":
		return apierror.ErrSpent
	}
	return apierror.ErrThrottled
}

func (c *Client) items(ctx context.Context, path string) iter.Seq2[Item, error] {
	return pages.All(ctx, func(ctx context.Context, cursor string) (pages.Page[Item], error) {
		var page struct {
			Items []Item `json:"items"`
			Next  string `json:"next"`
		}
		err := c.call(ctx, http.MethodGet, path+"?cursor="+url.QueryEscape(cursor), nil, &page)
		return pages.Page[Item]{Items: page.Items, Next: page.Next}, err
	})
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
	return decode(resp.Body, out)
}

func (c *Client) refusal(resp *http.Response) error {
	refusal := apierror.Read(resp, parseRefusal, c.now())
	refusal.Kind = limitOf(resp)
	if refusal.Code == "result_too_large" {
		refusal.Kind = ErrTooLarge
	}
	if meaning := c.classify(refusal); meaning != nil {
		refusal.Kind = meaning
	}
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
		return nil, fmt.Errorf("remoteapi: send request: %w", err)
	}
	return resp, nil
}

func decode(body io.Reader, out any) error {
	if err := json.NewDecoder(io.LimitReader(body, maxResponse)).Decode(out); err != nil {
		return fmt.Errorf("remoteapi: decode response: %w", err)
	}
	return nil
}
