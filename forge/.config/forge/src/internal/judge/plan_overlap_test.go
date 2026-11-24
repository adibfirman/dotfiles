package judge

import (
	"strings"
	"testing"
)

// overlapPlan builds a plan of two tasks, T1 and T2, in the given repos and with the given Files lists.
func overlapPlan(repo1, repo2 string, files1, files2 []string) Plan {
	return Plan{Tasks: []Task{
		{ID: "T1", Repo: repo1, Files: files1},
		{ID: "T2", Repo: repo2, Files: files2},
	}}
}

// TestCodeDepsFolderHoldsFile checks that a folder entry, with or without a trailing slash, makes the task that
// names a file under it wait for the earlier task.
func TestCodeDepsFolderHoldsFile(t *testing.T) {
	for _, folder := range []string{"internal/x/", "internal/x"} {
		plan := overlapPlan("app", "app", []string{"internal/x/a.go"}, []string{folder})
		if got := strings.Join(CodeDeps(plan)["T2"], ","); got != "T1" {
			t.Errorf("folder %q: T2 deps = %q, want T1", folder, got)
		}
	}
}

// TestCodeDepsFolderNameIsNotPrefix checks that a folder entry does not hold a sibling whose name starts the same.
func TestCodeDepsFolderNameIsNotPrefix(t *testing.T) {
	plan := overlapPlan("app", "app", []string{"internal/xy/a.go"}, []string{"internal/x"})
	if got := CodeDeps(plan)["T2"]; len(got) != 0 {
		t.Errorf("T2 deps = %v, want none for a sibling folder", got)
	}
}

// TestCodeDepsGlobEntry checks that a glob entry is compared by the part before its first glob character.
func TestCodeDepsGlobEntry(t *testing.T) {
	cases := []struct {
		name  string
		other string
		want  string
	}{
		{"glob in a folder", "internal/x/*.go", "T1"},
		{"glob on a name", "internal/x*", "T1"},
		{"glob in another folder", "other/*.go", ""},
	}
	for _, c := range cases {
		plan := overlapPlan("app", "app", []string{"internal/x/a.go"}, []string{c.other})
		if got := strings.Join(CodeDeps(plan)["T2"], ","); got != c.want {
			t.Errorf("%s: T2 deps = %q, want %q", c.name, got, c.want)
		}
	}
	plan := overlapPlan("app", "app", []string{"internal/x/*.go"}, []string{"internal/x/b.go"})
	if got := strings.Join(CodeDeps(plan)["T2"], ","); got != "T1" {
		t.Errorf("glob on the first task: T2 deps = %q, want T1", got)
	}
}

// TestCodeDepsRepoNameNoCase checks that repo names are compared with no case, so a shared file in "App" and
// "app" makes the second task wait.
func TestCodeDepsRepoNameNoCase(t *testing.T) {
	plan := overlapPlan("App", "app", []string{"a.go"}, []string{"a.go"})
	if got := strings.Join(CodeDeps(plan)["T2"], ","); got != "T1" {
		t.Errorf("T2 deps = %q, want T1 for the same repo in another case", got)
	}
	plan = overlapPlan("app", "web", []string{"a.go"}, []string{"a.go"})
	if got := CodeDeps(plan)["T2"]; len(got) != 0 {
		t.Errorf("T2 deps = %v, want none for different repos", got)
	}
}
