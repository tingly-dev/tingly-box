package config

import "testing"

func TestLocalBaseURL(t *testing.T) {
	for _, tc := range []struct {
		host string
		port int
		want string
	}{
		{"", 0, "http://localhost:12580"},
		{"", 23111, "http://localhost:23111"},
		{"localhost", 23111, "http://localhost:23111"},
		{"0.0.0.0", 23111, "http://localhost:23111"},
		{"::", 23111, "http://localhost:23111"},
		{"127.0.0.1", 23111, "http://127.0.0.1:23111"},
		{"::1", 23111, "http://[::1]:23111"},
		{"192.168.1.20", 23111, "http://192.168.1.20:23111"},
		{"devbox", 23111, "http://devbox:23111"},
	} {
		c := &Config{ServerListenHost: tc.host, ServerPort: tc.port}
		if got := c.LocalBaseURL(); got != tc.want {
			t.Errorf("LocalBaseURL(host=%q, port=%d) = %q, want %q", tc.host, tc.port, got, tc.want)
		}
	}
}
