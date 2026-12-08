package main

import (
	"net"
	"testing"
)

func TestDevicesArgvIndex(t *testing.T) {
	cases := []struct {
		argv []string
		want int
	}{
		{[]string{"devices", "add", "phone"}, 0},
		{[]string{"-devices", "x.json", "devices", "add", "phone"}, 2},
		{[]string{"-addr", "0.0.0.0:8750", "-pair", "devices", "list"}, 3},
		{[]string{"-devices", "a.json"}, -1},       // flag value, not the subcommand
		{[]string{"-pair", "-pair-ttl", "5m"}, -1}, // plain daemon run
		{[]string{"-addr", "0.0.0.0:8750"}, -1},    // flag with value, no positional
	}
	for _, tc := range cases {
		if got := devicesArgvIndex(tc.argv); got != tc.want {
			t.Errorf("devicesArgvIndex(%q) = %d, want %d", tc.argv, got, tc.want)
		}
	}
}

func TestLocalCandidateAddrsNoLoopback(t *testing.T) {
	for _, ip := range localCandidateAddrs() {
		parsed := net.ParseIP(ip)
		if parsed == nil || parsed.IsLoopback() {
			t.Fatalf("loopback or invalid candidate: %q", ip)
		}
	}
}
