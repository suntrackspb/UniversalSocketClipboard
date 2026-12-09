package client

import "testing"

func TestServerAddressRoundTrip(t *testing.T) {
	for _, tc := range []struct{ input, url, display string }{
		{" 192.168.1.1:9090 ", DefaultServerURL, "192.168.1.1:9090"},
		{DefaultServerURL, DefaultServerURL, "192.168.1.1:9090"},
		{"router.lan:8080", "wss://router.lan:8080/ws", "router.lan:8080"},
		{"[::1]:9090", "wss://[::1]:9090/ws", "[::1]:9090"},
		{"ws://router:9090/ws", "wss://router:9090/ws", "router:9090"},
		{"wss://router:443/ws", "wss://router:443/ws", "router:443"},
		{"ws://router/ws", "wss://router/ws", "wss://router/ws"},
		{"ws://router:9090/custom/ws", "wss://router:9090/custom/ws", "wss://router:9090/custom/ws"},
		{"ws://router:9090/ws?tag=1", "wss://router:9090/ws?tag=1", "wss://router:9090/ws?tag=1"},
	} {
		got, err := ParseServerAddress(tc.input)
		if err != nil || got != tc.url {
			t.Errorf("parse %q: got %q, %v", tc.input, got, err)
		}
		if display := DisplayServerAddress(got); display != tc.display {
			t.Errorf("display %q: got %q", got, display)
		}
	}
}

func TestInvalidShortAddress(t *testing.T) {
	for _, input := range []string{"", ":9090", "router", "router:0", "router:abc", "router:65536", "router:9090/ws", "http://router:9090/ws", "a@b:80", "::1:9090"} {
		if _, err := ParseServerAddress(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
