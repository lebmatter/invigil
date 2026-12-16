package web_test

import (
	"net"
	"net/http"
	"testing"

	"github.com/lebmatter/invigil/internal/web"
)

// A visitor must not be able to choose the address the rate limits see.
func TestIPExtractor(t *testing.T) {
	_, docker, _ := net.ParseCIDR("172.18.0.0/16")
	cases := []struct {
		name    string
		trusted []*net.IPNet
		remote  string
		xff     string
		want    string
	}{
		{"direct visitor faking the header", nil, "203.0.113.9:4000", "1.2.3.4", "203.0.113.9"},
		{"no header", nil, "203.0.113.9:4000", "", "203.0.113.9"},
		{"proxy on this machine", nil, "127.0.0.1:4000", "198.51.100.7", "198.51.100.7"},
		{"private network is not trusted by default", nil, "172.18.0.2:4000", "1.2.3.4", "172.18.0.2"},
		{"configured proxy", []*net.IPNet{docker}, "172.18.0.2:4000", "198.51.100.7", "198.51.100.7"},
		{"visitor's own entry is ignored behind a proxy", []*net.IPNet{docker}, "172.18.0.2:4000", "1.2.3.4, 198.51.100.7", "198.51.100.7"},
		{"another private network stays untrusted", []*net.IPNet{docker}, "10.0.0.5:4000", "1.2.3.4", "10.0.0.5"},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest("GET", "http://exams.test/", nil)
		req.RemoteAddr = tc.remote
		if tc.xff != "" {
			req.Header.Set("X-Forwarded-For", tc.xff)
		}
		if got := web.IPExtractor(tc.trusted)(req); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}
