package judge

import (
	"reflect"
	"testing"
)

func TestParsePlanAfter(t *testing.T) {
	text := "## T1: first\nRepo: api\nFiles: a.go\n\n" +
		"## T2: second\nRepo: api\nFiles: b.go\nAfter: t1, T3\n\n" +
		"## T3: third\nRepo: api\nFiles: c.go\nAfter: none\n\n" +
		"## T4: fourth\nRepo: api\nFiles: d.go\nAfter:\n"
	plan, problems := ParsePlan(text)
	if len(problems) != 0 {
		t.Fatalf("problems = %q, want none", problems)
	}
	want := map[string][]string{"T1": nil, "T2": {"T1", "T3"}, "T3": nil, "T4": nil}
	for _, task := range plan.Tasks {
		if !reflect.DeepEqual(task.After, want[task.ID]) {
			t.Errorf("%s After = %q, want %q", task.ID, task.After, want[task.ID])
		}
	}
}

func TestPlanOrderProblems(t *testing.T) {
	tests := []struct {
		name     string
		plan     Plan
		wantProb string
	}{
		{
			name: "valid order",
			plan: Plan{Tasks: []Task{
				{ID: "T1", Repo: "api", Files: []string{"a.go"}},
				{ID: "T2", Repo: "api", Files: []string{"b.go"}, After: []string{"T1"}},
			}},
		},
		{
			name: "unknown id",
			plan: Plan{Tasks: []Task{
				{ID: "T1", Repo: "api", Files: []string{"a.go"}, After: []string{"T9"}},
			}},
			wantProb: "task T1 has After: T9, which is not a task of the plan",
		},
		{
			name: "names itself",
			plan: Plan{Tasks: []Task{
				{ID: "T1", Repo: "api", Files: []string{"a.go"}, After: []string{"T1"}},
			}},
			wantProb: "task T1 names itself in After:",
		},
		{
			name: "circle through After",
			plan: Plan{Tasks: []Task{
				{ID: "T1", Repo: "api", Files: []string{"a.go"}, After: []string{"T2"}},
				{ID: "T2", Repo: "web", Files: []string{"b.go"}, After: []string{"T1"}},
			}},
			wantProb: "circle",
		},
		{
			name: "circle through a shared file and After",
			plan: Plan{Tasks: []Task{
				{ID: "T1", Repo: "api", Files: []string{"a.go"}, After: []string{"T3"}},
				{ID: "T2", Repo: "web", Files: []string{"b.go"}},
				{ID: "T3", Repo: "api", Files: []string{"./a.go"}},
			}},
			wantProb: "circle",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := PlanOrderProblems(tt.plan)
			if tt.wantProb == "" && len(problems) != 0 {
				t.Errorf("problems = %q, want none", problems)
			}
			if tt.wantProb != "" && !containsProblem(problems, tt.wantProb) {
				t.Errorf("problems = %q, want one with %q", problems, tt.wantProb)
			}
		})
	}
}

func TestCodeDeps(t *testing.T) {
	plan := Plan{Tasks: []Task{
		{ID: "T1", Repo: "api", Files: []string{"a.go"}},
		{ID: "T2", Repo: "api", Files: []string{"./b.go", "shared.go"}},
		{ID: "T3", Repo: "api", Files: []string{"b.go"}},
		{ID: "T4", Repo: "web", Files: []string{"a.go"}},
		{ID: "T5", Repo: "api", Files: []string{"z.go"}, After: []string{"T4", "T2"}},
		{ID: "T6", Repo: "api", Files: []string{"shared.go", "a.go"}},
	}}
	got := CodeDeps(plan)
	want := map[string][]string{
		"T1": {},
		"T2": {},
		"T3": {"T2"},
		"T4": {},
		"T5": {"T2", "T4"},
		"T6": {"T1", "T2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CodeDeps = %v, want %v", got, want)
	}
}

func TestCodeDepsSkipsUnknownAfter(t *testing.T) {
	plan := Plan{Tasks: []Task{
		{ID: "T1", Repo: "api", Files: []string{"a.go"}, After: []string{"T9", "T1"}},
	}}
	if got := CodeDeps(plan)["T1"]; len(got) != 0 {
		t.Errorf("CodeDeps[T1] = %q, want none", got)
	}
}
