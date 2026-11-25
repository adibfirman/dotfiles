package judge

import (
	"strings"
	"testing"
)

// TestLawCountProblem checks the limit of 3 laws for a new run, and the number of laws before the try for an old run.
func TestLawCountProblem(t *testing.T) {
	tests := []struct {
		name   string
		count  int
		before int
		want   string
	}{
		{name: "three new laws pass", count: 3, before: 0, want: ""},
		{name: "four new laws fail", count: 4, before: 0, want: "the spec has 4 laws, the limit is 3"},
		{name: "old run keeps its five laws", count: 5, before: 5, want: ""},
		{name: "old run cannot add a sixth law", count: 6, before: 5, want: "the spec has 6 laws, the limit is 5"},
		{name: "old run with two laws gets the floor of 3", count: 3, before: 2, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LawCountProblem(tt.count, tt.before)
			if tt.want == "" && got != "" {
				t.Fatalf("problem = %q, want none", got)
			}
			if tt.want != "" && !strings.Contains(got, tt.want) {
				t.Fatalf("problem = %q, want it to contain %q", got, tt.want)
			}
		})
	}
}

// TestMeasureModel checks the event count and the line count: events are the lines under type Ev is Data:,
// and blank and comment lines are not counted as lines.
func TestMeasureModel(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		wantEvents int
		wantLines  int
	}{
		{
			name:       "two events and six lines",
			text:       "import Base\n\ntype Ev is Data:\n  OpenWin{}\n  CloseWin{}\n\ndef x() -> Bool:\n  True{}\n",
			wantEvents: 2,
			wantLines:  6,
		},
		{
			name:       "a comment is no line and no event",
			text:       "# top comment\ntype Ev is Data:\n  # inside\n  OpenWin{}\n",
			wantEvents: 1,
			wantLines:  2,
		},
		{
			name:       "a constructor after a blank line is not an event",
			text:       "type Ev is Data:\n  A{}\n\n  B{}\n",
			wantEvents: 1,
			wantLines:  3,
		},
		{name: "empty model", text: "", wantEvents: 0, wantLines: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MeasureModel(tt.text)
			if got.Events != tt.wantEvents || got.Lines != tt.wantLines {
				t.Fatalf("size = %+v, want events %d and lines %d", got, tt.wantEvents, tt.wantLines)
			}
		})
	}
}

// TestModelProblem checks the limits of 12 events and 250 lines, and that a model over a limit before the try
// may stay at its size but may not grow.
func TestModelProblem(t *testing.T) {
	tests := []struct {
		name   string
		now    ModelSize
		before ModelSize
		want   string
	}{
		{name: "at the limits passes", now: ModelSize{Events: 12, Lines: 250}, want: ""},
		{name: "13 events fail", now: ModelSize{Events: 13, Lines: 20}, want: "the model is too big: 13 events (limit 12), 20 lines (limit 250)"},
		{name: "251 lines fail", now: ModelSize{Events: 1, Lines: 251}, want: "the model is too big: 1 events (limit 12), 251 lines (limit 250)"},
		{name: "old model of 300 lines stays at 300", now: ModelSize{Events: 2, Lines: 300}, before: ModelSize{Events: 2, Lines: 300}, want: ""},
		{name: "old model of 300 lines cannot grow to 320", now: ModelSize{Events: 2, Lines: 320}, before: ModelSize{Events: 2, Lines: 300}, want: "320 lines (limit 300)"},
		{name: "old 13 events cannot grow to 14", now: ModelSize{Events: 14, Lines: 20}, before: ModelSize{Events: 13, Lines: 20}, want: "14 events (limit 13)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ModelProblem(tt.now, tt.before)
			if tt.want == "" && got != "" {
				t.Fatalf("problem = %q, want none", got)
			}
			if tt.want != "" && !strings.Contains(got, tt.want) {
				t.Fatalf("problem = %q, want it to contain %q", got, tt.want)
			}
		})
	}
}
