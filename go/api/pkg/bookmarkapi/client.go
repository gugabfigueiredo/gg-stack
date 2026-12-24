package bookmarkapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"time"
)

const (
	defaultBaseURL = "http://localhost:8080"
	defaultTimeout = 10 * time.Second
	maxResponse    = 16 << 20
	allPageSize    = 100
)

// Options tunes a Client; zero fields take their defaults.
type Options struct {
	BaseURL string
	Timeout time.Duration
}

type Client struct {
	http    *http.Client
	baseURL string
}

func NewClient(opts Options) *Client {
	if opts.BaseURL == "" {
		opts.BaseURL = defaultBaseURL
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	return &Client{
		http:    &http.Client{Timeout: opts.Timeout},
		baseURL: strings.TrimRight(opts.BaseURL, "/"),
	}
}

func (c *Client) Add(ctx context.Context, pageURL string) (Bookmark, error) {
	return answer[Bookmark](ctx, c, http.MethodPost, "/bookmarks", AddRequest{URL: pageURL})
}

func (c *Client) Get(ctx context.Context, id int64) (Bookmark, error) {
	return answer[Bookmark](ctx, c, http.MethodGet, fmt.Sprintf("/bookmarks/%d", id), nil)
}

// List returns the newest bookmarks; the API picks the limit when it is zero.
func (c *Client) List(ctx context.Context, limit int) ([]Bookmark, error) {
	return answer[[]Bookmark](ctx, c, http.MethodGet, fmt.Sprintf("/bookmarks?limit=%d", limit), nil)
}

// All returns every bookmark, newest first, asking for a page at a time.
// An error is always the last value.
func (c *Client) All(ctx context.Context) iter.Seq2[Bookmark, error] {
	return func(yield func(Bookmark, error) bool) {
		path := fmt.Sprintf("/bookmarks?limit=%d", allPageSize)
		var last int64
		for {
			page, err := answer[[]Bookmark](ctx, c, http.MethodGet, path, nil)
			if err != nil {
				yield(Bookmark{}, err)
				return
			}
			if len(page) == 0 {
				return
			}
			for _, b := range page {
				if last != 0 && b.ID >= last {
					yield(Bookmark{}, fmt.Errorf("%w: bookmark %d came after %d", ErrStalled, b.ID, last))
					return
				}
				last = b.ID
				if !yield(b, nil) {
					return
				}
			}
			path = fmt.Sprintf("/bookmarks?limit=%d&before=%d", allPageSize, last)
		}
	}
}

// ListUntitled returns bookmarks whose page title is due to be fetched, the longest due first.
func (c *Client) ListUntitled(ctx context.Context, limit int) ([]Bookmark, error) {
	return answer[[]Bookmark](ctx, c, http.MethodGet, fmt.Sprintf("/bookmarks/untitled?limit=%d", limit), nil)
}

// SetTitle saves a title and marks it as fetched.
func (c *Client) SetTitle(ctx context.Context, id int64, title string) error {
	return c.do(ctx, http.MethodPut, fmt.Sprintf("/bookmarks/%d/title", id), SetTitleRequest{Title: title}, nil)
}

// DeferTitle counts a failed try and keeps the bookmark out of ListUntitled until nextTry.
func (c *Client) DeferTitle(ctx context.Context, id int64, nextTry time.Time) error {
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/bookmarks/%d/title/defer", id), DeferTitleRequest{NextTry: nextTry}, nil)
}

func answer[T any](ctx context.Context, c *Client, method, path string, in any) (T, error) {
	var out, none T
	if err := c.do(ctx, method, path, in, &out); err != nil {
		// WHY: json fills in what it read before it failed, and half an answer looks like a whole one.
		return none, err
	}
	return out, nil
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		return failure(resp.StatusCode, reason(resp.Body))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func reason(body io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(body, 4096))
	var resp ErrorResponse
	if err := json.Unmarshal(raw, &resp); err != nil || resp.Error == "" {
		return string(bytes.TrimSpace(raw))
	}
	return resp.Error
}
