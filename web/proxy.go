//go:build !js

package web

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// TrustProxies names the proxies in front of the server, each by its address or
// a range of them, "127.0.0.1" or "10.0.0.0/8", and believes what they say of
// the visitor's scheme: the X-Forwarded-Proto of a request that comes from one
// of them. Without it the header is not read, since anyone can send it.
//
//	web.Configure(web.TrustProxies("127.0.0.1", "::1"))
//
// With it, the URL.Scheme of a request ([Request], and those of [Handle] and
// [Render]) is "https" or "http" as the visitor asked, and so are the addresses
// that the [Pages] say of themselves. Cookies are never less strict for it.
//
// Name the hop that connects to this server, and have it set the header rather
// than pass on what the client sent; of a list, the last word counts. Name no
// range that visitors can connect from.
func TrustProxies(addrs ...string) HandlerOption {
	if len(addrs) == 0 {
		panic("web.TrustProxies(): name the address of each proxy, such as \"127.0.0.1\" or \"10.0.0.0/8\"")
	}
	prefixes := make([]netip.Prefix, len(addrs))
	for i, a := range addrs {
		p, err := netip.ParsePrefix(a)
		if err != nil {
			var ip netip.Addr
			if ip, err = netip.ParseAddr(a); err == nil {
				ip = ip.Unmap()
				p = netip.PrefixFrom(ip, ip.BitLen())
			}
		}
		if err != nil {
			panic(fmt.Sprintf("web.TrustProxies(%q): write an address such as \"127.0.0.1\" or a range such as \"10.0.0.0/8\"", a))
		}
		prefixes[i] = p
	}
	return func(h *handler) { h.proxies = append(h.proxies, prefixes...) }
}

// forwardedProto returns the scheme that a trusted proxy says the visitor used,
// "" when the request is not from one or it says none.
func (h *handler) forwardedProto(r *http.Request) string {
	if len(h.proxies) == 0 {
		return ""
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}
	ip = ip.Unmap()
	for _, p := range h.proxies {
		if !p.Contains(ip) {
			continue
		}
		v := r.Header.Values("X-Forwarded-Proto")
		if len(v) == 0 {
			return ""
		}
		last := v[len(v)-1]
		last = strings.ToLower(strings.TrimSpace(last[strings.LastIndexByte(last, ',')+1:]))
		if last == "http" || last == "https" {
			return last
		}
		return ""
	}
	return ""
}

// withScheme returns r with the visitor's scheme in its URL, when there are
// proxies to say it. The host goes with it: a URL with a scheme alone is
// written "https:///path", which a browser reads as the host "path".
func (h *handler) withScheme(r *http.Request) *http.Request {
	if len(h.proxies) == 0 {
		return r
	}
	u := *r.URL
	u.Host = r.Host
	u.Scheme = h.forwardedProto(r)
	if u.Scheme == "" {
		u.Scheme = "http"
		if r.TLS != nil {
			u.Scheme = "https"
		}
	}
	r = r.WithContext(r.Context())
	r.URL = &u
	return r
}
