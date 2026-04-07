package cli

import "testing"

func TestFetchPrefixLocalPath(t *testing.T) {
	tests := []struct {
		name    string
		prefix  string
		want    string
		wantErr bool
	}{
		{name: "standard task prefix", prefix: "tasks/tsk-123/", want: "tasks/tsk-123"},
		{name: "backslashes", prefix: `tasks\tsk-123\`, want: "tasks/tsk-123"},
		{name: "empty", prefix: "", want: ""},
		{name: "dot", prefix: ".", want: ""},
		{name: "path traversal", prefix: "../secrets", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := fetchPrefixLocalPath(tc.prefix)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for prefix %q", tc.prefix)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for prefix %q: %v", tc.prefix, err)
			}
			if got != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, got)
			}
		})
	}
}
