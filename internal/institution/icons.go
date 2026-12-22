package institution

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/sync/singleflight"
)

const maxBytes = 256 << 10

var errUnavailable = errors.New("institution icon unavailable")

type Icon struct {
	Type string
	Data []byte
}

type Client struct {
	transport http.RoundTripper
	slots     chan struct{}
	inflight  singleflight.Group
}

func NewClient() *Client {
	return &Client{transport: websiteTransport(), slots: make(chan struct{}, 12)}
}

// Fetch combines simultaneous requests for the same bank. The result is
// discarded as soon as those requests complete. There is no image cache.
func (c *Client) Fetch(ctx context.Context, id string) (Icon, error) {
	host, ok := sites[id]
	if !ok {
		return Icon{}, errUnavailable
	}
	value, err, _ := c.inflight.Do(host, func() (any, error) {
		select {
		case c.slots <- struct{}{}:
			defer func() { <-c.slots }()
		default:
			return nil, errUnavailable
		}
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		return c.fetch(ctx, host)
	})
	if err != nil {
		return Icon{}, err
	}
	return value.(Icon), nil
}

func (c *Client) fetch(ctx context.Context, host string) (Icon, error) {
	client := &http.Client{
		Transport: c.transport,
		Timeout:   3 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			req.Header.Del("Referer")
			if len(via) > 3 || !allowedURL(host, req.URL) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	home := "https://" + host + "/"
	fallback := home + "favicon.ico"
	icons := []string{fallback}
	if resp, err := get(ctx, client, home); err == nil {
		if link := declaredIcon(host, resp.Request.URL, resp.Body); link != "" && link != fallback {
			icons = []string{link, fallback}
		}
		_ = resp.Body.Close()
	}
	for _, src := range icons {
		resp, err := get(ctx, client, src)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		_ = resp.Body.Close()
		if err != nil || len(data) > maxBytes {
			continue
		}
		// Do not trust the server's media type or forward any HTML or SVG
		// to the authenticated app origin.
		switch typ := http.DetectContentType(data); typ {
		case "image/png", "image/jpeg", "image/gif", "image/webp", "image/x-icon":
			return Icon{Type: typ, Data: data}, nil
		}
	}
	return Icon{}, errUnavailable
}

func get(ctx context.Context, client *http.Client, src string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PennyOS/1.0 (website icon)")
	req.Header.Set("Cache-Control", "no-store")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, errUnavailable
	}
	return resp, nil
}

// Prefer a high resolution touch icon to a small favicon. Only inspect the
// start of the public page. No scripts, styles, tracking pixels or embeds run.
func declaredIcon(host string, base *url.URL, body io.Reader) string {
	z := html.NewTokenizer(io.LimitReader(body, maxBytes))
	var icon string
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return icon
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken && kind != html.EndTagToken {
			continue
		}
		tag := z.Token()
		if tag.Data == "body" || (kind == html.EndTagToken && tag.Data == "head") {
			return icon
		}
		if tag.Data != "link" {
			continue
		}
		var rel, href string
		for _, attr := range tag.Attr {
			switch attr.Key {
			case "rel":
				rel = strings.ToLower(strings.TrimSpace(attr.Val))
			case "href":
				href = strings.TrimSpace(attr.Val)
			}
		}
		target, err := base.Parse(href)
		if err != nil || href == "" || !allowedURL(host, target) || strings.HasSuffix(strings.ToLower(target.Path), ".svg") {
			continue
		}
		switch rel {
		case "apple-touch-icon", "apple-touch-icon-precomposed":
			return target.String()
		case "icon", "shortcut icon":
			if icon == "" {
				icon = target.String()
			}
		}
	}
}
