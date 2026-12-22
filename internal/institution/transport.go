package institution

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// A listed website, its DNS records and its redirects can change after release.
// Check the actual resolved address of each new socket, including IPv4 in IPv6.
func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.Zone() != "" {
		return false
	}
	for _, prefix := range nonPublic {
		if prefix.Contains(ip) {
			return false
		}
	}
	return ip.Is4() || ipv6Unicast.Contains(ip)
}

var ipv6Unicast = netip.MustParsePrefix("2000::/3")

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicSocket(_, address string, _ syscall.RawConn) error {
	peer, err := netip.ParseAddrPort(address)
	if err != nil || peer.Port() != 443 || !publicIP(peer.Addr()) {
		return errUnavailable
	}
	return nil
}

func websiteTransport() *http.Transport {
	dial := net.Dialer{Timeout: 2 * time.Second, Control: publicSocket}
	// Do not inherit a proxy, a cookie jar or any client authentication.
	return &http.Transport{
		DialContext: dial.DialContext, TLSHandshakeTimeout: 2 * time.Second,
		MaxResponseHeaderBytes: 64 << 10, MaxConnsPerHost: 2,
		MaxIdleConns: 16, IdleConnTimeout: 20 * time.Second,
	}
}

func allowedURL(site string, target *url.URL) bool {
	if target.Scheme != "https" || target.User != nil || target.Port() != "" || target.Opaque != "" {
		return false
	}
	host := strings.ToLower(target.Hostname())
	if strings.TrimPrefix(host, "www.") == strings.TrimPrefix(site, "www.") {
		return true
	}
	// First-party asset hosts advertised by these banks.
	switch site {
	case "www.wellsfargo.com":
		return host == "www17.wellsfargomedia.com"
	case "www.chase.com":
		return host == "static.chasecdn.com"
	}
	return false
}
