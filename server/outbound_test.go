package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"testing"
	"time"
)

func TestOutboundPublicAddresses(t *testing.T) {
	for _, raw := range []string{
		"0.1.2.3", "10.0.0.1", "100.64.1.2", "100.127.255.255", "127.0.0.1", "169.254.169.254", "172.31.255.255",
		"192.0.0.8", "192.0.2.1", "192.88.99.2", "192.168.1.1", "198.18.0.1", "198.19.255.255", "198.51.100.7",
		"203.0.113.42", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:127.0.0.1", "::ffff:198.19.9.1", "::127.0.0.1", "64:ff9b::a00:1", "64:ff9b:1::1",
		"100::1", "100:0:0:1::1", "2001::1", "2001:1ff::1", "2001:db8::1", "2002:7f00:1::1", "3ffe::1",
		"3fff:fff::1", "5f00::1", "fd00::1", "fe80::1", "ff02::1", "2606:4700::1%eth0",
	} {
		if publicIP(netip.MustParseAddr(raw)) {
			t.Errorf("accepted special address %s", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "100.128.0.1", "198.20.0.1", "::ffff:8.8.4.4", "2001:4860:4860::8888", "2606:4700:4700::1111", "240e::1"} {
		if !publicIP(netip.MustParseAddr(raw)) {
			t.Errorf("rejected public address %s", raw)
		}
	}
}

func TestOutboundPinnedAddresses(t *testing.T) {
	var called []string
	dial := func(_ context.Context, network, addr string) (net.Conn, error) {
		called = append(called, network+" "+addr)
		return nil, errors.New("offline")
	}
	ips := []netip.Addr{
		netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::ffff:8.8.8.8"),
		netip.MustParseAddr("100::1"), netip.MustParseAddr("2606:4700::1111"),
	}
	_, err := dialPublicIPs(t.Context(), "tcp", "443", ips, dial)
	if err == nil || !slices.Equal(called, []string{"tcp 8.8.8.8:443", "tcp [2606:4700::1111]:443"}) {
		t.Fatal("unexpected dial targets", called)
	}
}

func TestOutboundMediaUsesSafeTransport(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9999")
	a := testApp(t)
	if a.media.Timeout != 20*time.Second {
		t.Fatal("changed collection timeout")
	}
	for _, client := range []*http.Client{a.media, a.client, a.pushClient} {
		tr, ok := client.Transport.(*http.Transport)
		if !ok || tr.Proxy != nil || tr.DialContext == nil || client.CheckRedirect == nil || client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
			t.Fatal("missing outbound protection")
		}
		if conn, err := tr.DialContext(t.Context(), "tcp", "127.0.0.1:443"); err == nil || err.Error() != "unreachable public endpoint" {
			if conn != nil {
				conn.Close()
			}
			t.Fatal("transport did not block loopback before dialing", err)
		}
	}
}
