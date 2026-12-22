package institution

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func response(r *http.Request, status int, data string) *http.Response {
	return &http.Response{Request: r, Header: make(http.Header), StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}
}

func fixturePNG(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestSiteDirectory(t *testing.T) {
	if sites["chase"] != "www.chase.com" || sites["wells-fargo"] != "www.wellsfargo.com" || sites["us-1stbankofseaislecity"] != "www.1stbankseaisle.com" {
		t.Fatal("missing bank sites")
	}
	if sites["us-citizensbank"] != "" || sites["us-fidelitybank"] != "" {
		t.Fatal("ambiguous name resolved to a bank")
	}
	idPattern := regexp.MustCompile(`^[a-z0-9-]+$`)
	hostPattern := regexp.MustCompile(`^([a-z0-9-]+\.)+[a-z]{2,}$`)
	if len(sites) != strings.Count(brands+registry, "\n") {
		t.Fatal("duplicate institution IDs")
	}
	for id, host := range sites {
		if !idPattern.MatchString(id) || !hostPattern.MatchString(host) {
			t.Fatalf("invalid directory entry %q %q", id, host)
		}
	}
}

func TestWebsiteIconDiscoveryAndNoRetention(t *testing.T) {
	img := fixturePNG(t)
	client := NewClient()
	var requests []string
	client.transport = testTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("bad outbound request")
		}
		for _, name := range []string{"Cookie", "Authorization", "Origin", "Referer"} {
			if r.Header.Get(name) != "" {
				t.Fatalf("outbound %s", name)
			}
		}
		requests = append(requests, r.URL.String())
		switch r.URL.Host + r.URL.Path {
		case "www.wellsfargo.com/":
			return response(r, 200, `<head><link rel="icon" href="small.png">
				<link rel="apple-touch-icon" href="//unlisted.example/icon.png">
				<link href="//www17.wellsfargomedia.com/large.png" REL="Apple-Touch-Icon"></head>`), nil
		case "www17.wellsfargomedia.com/large.png":
			return response(r, 200, img), nil
		}
		t.Fatalf("unexpected destination %s", r.URL)
		return nil, nil
	})
	for range 2 {
		got, err := client.Fetch(t.Context(), "wells-fargo")
		if err != nil || got.Type != "image/png" || string(got.Data) != img {
			t.Fatal("website icon unavailable", err)
		}
	}
	if len(requests) != 4 {
		t.Fatalf("a completed request should not retain the image: %v", requests)
	}
}

func TestWebsiteIconFallbackAndContentChecks(t *testing.T) {
	img := fixturePNG(t)
	for _, bad := range []string{"<svg onload='alert(1)'/>", "<html>login</html>", img + strings.Repeat("x", maxBytes)} {
		client := NewClient()
		var paths []string
		client.transport = testTransport(func(r *http.Request) (*http.Response, error) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/":
				return response(r, 200, `<link rel="shortcut icon" href="/bad.png">`), nil
			case "/bad.png":
				resp := response(r, 200, bad)
				resp.Header.Set("Content-Type", "image/png")
				return resp, nil
			}
			return response(r, 200, img), nil
		})
		got, err := client.Fetch(t.Context(), "chase")
		if err != nil || !slices.Equal(paths, []string{"/", "/bad.png", "/favicon.ico"}) || string(got.Data) != img {
			t.Fatal("unsafe icon accepted or missing fallback", paths)
		}
	}
}

func TestUnknownUnavailableAndRedirectedSites(t *testing.T) {
	client := NewClient()
	count := 0
	client.transport = testTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.URL.Host != "www.chase.com" {
			t.Fatalf("followed an untrusted redirect to %s", r.URL)
		}
		resp := response(r, 302, "")
		resp.Header.Set("Location", "https://outside.example/test")
		return resp, nil
	})
	for _, id := range []string{"https://localhost", "example.com", "new-bank", "chase"} {
		if _, err := client.Fetch(t.Context(), id); !errors.Is(err, errUnavailable) {
			t.Fatalf("expected no icon for %q: %v", id, err)
		}
	}
	if count != 2 {
		t.Fatalf("only the listed site should have been queried: %d requests", count)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client.transport = testTransport(func(r *http.Request) (*http.Response, error) {
		return nil, r.Context().Err()
	})
	if _, err := client.Fetch(ctx, "chase"); err == nil {
		t.Fatal("canceled lookup succeeded")
	}
}

func TestOnlyPublicWebsiteDestinations(t *testing.T) {
	for _, src := range []string{"http://www.chase.com/icon", "https://www.chase.com:8080/", "https://user@www.chase.com/",
		"https://www.chase.com.example/", "https://attacker.chase.com/", "https://www17.wellsfargomedia.com/", "data:image/png;base64,AA"} {
		target, err := url.Parse(src)
		if err != nil || allowedURL("www.chase.com", target) {
			t.Fatalf("unsafe target %s", src)
		}
	}
	for _, address := range []string{"127.0.0.1", "::1", "0.0.0.0", "::ffff:10.1.2.3", "224.0.0.1", "198.18.0.12",
		"100.64.0.1", "169.254.169.254", "192.168.1.1", "fd00::1", "64:ff9b::a00:1", "2002:7f00:1::", "fe80::1", "192.0.2.1"} {
		if publicIP(netip.MustParseAddr(address)) {
			t.Errorf("allowed %s", address)
		}
	}
	if publicSocket("tcp", "1.1.1.1:443", nil) != nil || publicSocket("tcp", "[2606:4700::1111]:443", nil) != nil ||
		publicSocket("tcp", "1.1.1.1:8080", nil) == nil || publicSocket("tcp", "10.0.0.1:443", nil) == nil {
		t.Fatal("unexpected socket policy")
	}
}
