package coord

import "testing"

// TestParseStopDecision checks each answer of a question about a result stop, and the fallbacks.
func TestParseStopDecision(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		kind     string
		hint     string
		reason   string
		fallback bool
	}{
		{
			name: "retry with a hint",
			raw:  "DECISION: retry\nREASON: the review read another commit\nHINT: ignore the commit of another session\n",
			kind: "retry", reason: "the review read another commit", hint: "ignore the commit of another session",
		},
		{
			name: "change turns its task text into the hint of a retry",
			raw:  "DECISION: change\nREASON: wrong check\nTASK-BEGIN\nread the diff again\nTASK-END\n",
			kind: "retry", reason: "wrong check", hint: "read the diff again",
		},
		{
			name: "stop with a reason",
			raw:  "DECISION: stop\nREASON: the spec and the code conflict\n",
			kind: "stop", reason: "the spec and the code conflict",
		},
		{
			name: "retry with no hint falls back to stop",
			raw:  "DECISION: retry\nREASON: no hint given\n",
			kind: "stop", reason: "retry with no HINT line", fallback: true,
		},
		{
			name: "no decision line falls back to stop",
			raw:  "I think the review is wrong.",
			kind: "stop", reason: "no DECISION line", fallback: true,
		},
		{
			name: "unknown decision falls back to stop",
			raw:  "DECISION: maybe\nREASON: unsure\n",
			kind: "stop", reason: "unknown DECISION value: maybe", fallback: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseStopDecision(tc.raw)
			if got.Kind != tc.kind || got.Hint != tc.hint || got.Fallback != tc.fallback {
				t.Fatalf("got %+v, want kind %q hint %q fallback %v", got, tc.kind, tc.hint, tc.fallback)
			}
			if tc.reason != "" && got.Reason != tc.reason {
				t.Fatalf("reason = %q, want %q", got.Reason, tc.reason)
			}
		})
	}
}
