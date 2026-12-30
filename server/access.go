package main

import (
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"strings"
)

type accessPolicy struct {
	proxies, admins []netip.Prefix
}

func networks(name string) ([]netip.Prefix, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil, nil
	}
	var out []netip.Prefix
	for _, item := range strings.Split(raw, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(item))
		if err != nil || p.Bits() == 0 || p.Addr().Is4In6() {
			return nil, fmt.Errorf("%s requires explicit IPv4/IPv6 CIDRs, no wildcard", name)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}
func readAccess() (accessPolicy, error) {
	var p accessPolicy
	var err error
	if p.proxies, err = networks("TRUSTED_PROXIES"); err != nil {
		return p, err
	}
	p.admins, err = networks("ADMIN_ALLOWED_CIDRS")
	return p, err
}

func includes(ranges []netip.Prefix, ip netip.Addr) bool {
	for _, p := range ranges {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// Ignore forwarding headers from direct clients. Only walk past hops that
// the operator explicitly trusts. Malformed chains cannot grant admin access.
func (p accessPolicy) client(r *http.Request) netip.Addr {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip := peer.Addr().Unmap()
	if !includes(p.proxies, ip) {
		return ip
	}
	// Read the trusted suffix only. A long, untrusted prefix must not
	// override the address appended by the nearest trusted proxy.
	const maxHops = 16
	lines := r.Header.Values("X-Forwarded-For")
	if len(lines) == 0 {
		return netip.Addr{}
	}
	hops := 0
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		for {
			if hops >= maxHops {
				return netip.Addr{}
			}
			hops++
			comma := strings.LastIndexByte(line, ',')
			ip, err = netip.ParseAddr(strings.TrimSpace(line[comma+1:]))
			if err != nil || ip.Zone() != "" {
				return netip.Addr{}
			}
			ip = ip.Unmap()
			if !includes(p.proxies, ip) {
				return ip
			}
			if comma < 0 {
				break
			}
			line = line[:comma]
		}
	}
	return ip
}

// Aggregate IPv6 only for throttling. ACLs always use the exact peer.
func (p accessPolicy) rateKey(r *http.Request) string {
	ip := p.client(r)
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

func (p accessPolicy) allowAdmin(r *http.Request) bool {
	return len(p.admins) == 0 || includes(p.admins, p.client(r))
}

func adminPath(path string) bool {
	return path == "/admin" || strings.HasPrefix(path, "/admin/") || strings.HasPrefix(path, "/api/v1/admin/")
}
