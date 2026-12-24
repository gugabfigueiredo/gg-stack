package titlefetch

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	defaultTimeout   = 5 * time.Second
	defaultMaxBytes  = 1 << 20
	defaultUserAgent = "gg-stack/1.0"
)

var titleTag = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

type Options struct {
	Timeout   time.Duration
	MaxBytes  int64
	UserAgent string
	Now       func() time.Time
}

type Client struct {
	http *http.Client
	opts Options
}

func NewClient(opts Options) *Client {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultMaxBytes
	}
	if opts.UserAgent == "" {
		opts.UserAgent = defaultUserAgent
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Client{http: &http.Client{Timeout: opts.Timeout}, opts: opts}
}

// Title returns the page's title, empty when the page has none.
func (c *Client) Title(ctx context.Context, pageURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", fmt.Errorf("titlefetch: build request: %w", err)
	}
	req.Header.Set("User-Agent", c.opts.UserAgent)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("titlefetch: send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", &StatusError{
			Code:   resp.StatusCode,
			Reason: string(bytes.TrimSpace(body)),
			Wait:   retryAfter(resp.Header, c.opts.Now()),
		}
	}

	page, err := io.ReadAll(io.LimitReader(resp.Body, c.opts.MaxBytes))
	if err != nil {
		return "", fmt.Errorf("titlefetch: read body: %w", err)
	}

	m := titleTag.FindSubmatch(page)
	if m == nil {
		return "", nil
	}
	return strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " "), nil
}
