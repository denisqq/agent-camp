package workspace

import "testing"

func TestReviewRefusalRequiresDefinitiveReceipt(t *testing.T) {
	for _, test := range []struct {
		status, reason string
		want           bool
	}{
		{"failed", "execution failed", true},
		{"failed", "invalid request", true},
		{"failed", "access denied", true},
		{"failed", "not found", true},
		{"failed", "object not found", true},
		{"timeout", "", false},
		{"conflict", "", true},
		{"pending", "", false},
		{"failed", "execution interrupted; use a new operation id after checking state", false},
		{"failed", "commit not accepted", false},
		{"completed", "", false},
	} {
		got := reviewRefused(map[string]any{"status": test.status, "error": test.reason})
		if got != test.want {
			t.Errorf("%s %q: refused = %t", test.status, test.reason, got)
		}
	}
}
