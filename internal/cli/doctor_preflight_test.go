package cli

import "testing"

func TestIsLikelyTailscaleHost(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{host: "100.101.102.103", want: true},
		{host: "node.demo.ts.net", want: true},
		{host: "fd7a:115c:a1e0::1234", want: true},
		{host: "172.31.229.165", want: false},
		{host: "10.0.0.1", want: false},
		{host: "", want: false},
	}

	for _, tt := range tests {
		if got := isLikelyTailscaleHost(tt.host); got != tt.want {
			t.Fatalf("host=%q: expected %v, got %v", tt.host, tt.want, got)
		}
	}
}
