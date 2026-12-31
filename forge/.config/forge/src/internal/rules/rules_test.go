package rules

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeFile writes a test file, creating its folders, and fails the test on error.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFloor(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	writeFile(t, good, `{"permissions":{"deny":["Bash(git push:*)","Bash(sudo:*)"]}}`)
	empty := filepath.Join(dir, "empty.json")
	writeFile(t, empty, `{"permissions":{"deny":[]}}`)

	tests := []struct {
		name    string
		file    string
		want    []string
		wantErr bool
	}{
		{name: "good file", file: good, want: []string{"Bash(git push:*)", "Bash(sudo:*)"}},
		{name: "missing file", file: filepath.Join(dir, "missing.json"), wantErr: true},
		{name: "empty list", file: empty, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Floor(tt.file)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Floor error = %v, want error %v", err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Floor = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSourceDenies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		role  string
		texts []string
		want  []string
	}{
		{
			name:  "bash value becomes a command prefix",
			role:  "code",
			texts: []string{"## all\n- deny: kubectl delete"},
			want:  []string{"Bash(kubectl delete:*)"},
		},
		{
			name:  "tool rule stays as written",
			role:  "code",
			texts: []string{"## all\n- deny: Edit(/x/**), mcp__server"},
			want:  []string{"Edit(/x/**)", "mcp__server"},
		},
		{
			name:  "claude.ai connector becomes its MCP server rule",
			role:  "code",
			texts: []string{"## all\n- deny: claude.ai Sentry"},
			want:  []string{"mcp__claude_ai_Sentry"},
		},
		{
			name:  "single capitalized word is a tool name",
			role:  "code",
			texts: []string{"## all\n- deny: WebFetch"},
			want:  []string{"WebFetch"},
		},
		{
			name:  "two words stay a Bash command prefix",
			role:  "code",
			texts: []string{"## all\n- deny: Deploy now"},
			want:  []string{"Bash(Deploy now:*)"},
		},
		{
			name:  "lowercase command stays a Bash command prefix",
			role:  "code",
			texts: []string{"## all\n- deny: gh pr create"},
			want:  []string{"Bash(gh pr create:*)"},
		},
		{
			name:  "later bang line removes an earlier rule",
			role:  "code",
			texts: []string{"## all\n- deny: git log, git diff", "## all\n- !deny: git log"},
			want:  []string{"Bash(git diff:*)"},
		},
		{
			name:  "other keys are ignored",
			role:  "code",
			texts: []string{"## all\n- read: /tmp/x\n- write: ~/y\n- tools: Bash\n- mcp: x"},
			want:  nil,
		},
		{
			name:  "deny above the first heading counts for no role",
			role:  "code",
			texts: []string{"- deny: kubectl delete\n## all\n- deny: gh pr create"},
			want:  []string{"Bash(gh pr create:*)"},
		},
		{
			name:  "section with a role list applies to each named role",
			role:  "plan",
			texts: []string{"## explore, plan\n- deny: git commit"},
			want:  []string{"Bash(git commit:*)"},
		},
		{
			name:  "section with a role list does not apply to another role",
			role:  "commit",
			texts: []string{"## explore, plan\n- deny: git commit"},
			want:  nil,
		},
		{
			name:  "all applies to every role",
			role:  "commit",
			texts: []string{"## all\n- deny: gh pr edit"},
			want:  []string{"Bash(gh pr edit:*)"},
		},
		{
			name:  "parenthesis comment in a heading is not a name",
			role:  "explore",
			texts: []string{"## explore, code (only the commit role commits: no add)\n- deny: git add"},
			want:  []string{"Bash(git add:*)"},
		},
		{
			name:  "parenthesis comment does not add a name",
			role:  "commit",
			texts: []string{"## explore (commit: others only)\n- deny: git add"},
			want:  nil,
		},
		{
			name:  "bang line in a section that does not apply removes nothing",
			role:  "commit",
			texts: []string{"## all\n- deny: git log\n## explore\n- !deny: git log"},
			want:  []string{"Bash(git log:*)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := SourceDenies(tt.role, tt.texts...)
			if !slices.Equal(got, tt.want) {
				t.Errorf("SourceDenies = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSourceDirs(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	text := "## explore\n- read: ~/.claude/plans\n## code\n- write: ~/.claude/other\n"
	if got, want := SourceDirs("explore", text), []string{home + "/.claude/plans"}; !slices.Equal(got, want) {
		t.Errorf("SourceDirs explore = %q, want %q", got, want)
	}
	if got := SourceDirs("code", text); !slices.Equal(got, []string{home + "/.claude/other"}) {
		t.Errorf("SourceDirs code = %q, want the code folder only", got)
	}
	if got := SourceDirs("commit", text); got != nil {
		t.Errorf("SourceDirs commit = %q, want none", got)
	}
	dup := "## all\n- read: /a\n- write: /a\n- read: /b\n"
	if got, want := SourceDirs("review", dup), []string{"/a", "/b"}; !slices.Equal(got, want) {
		t.Errorf("SourceDirs duplicates = %q, want %q", got, want)
	}
}

// realSources is the text of HOME/SOURCES.md, from the line "## all" on.
const realSources = `## all (one shared worktree: never switch its branch or stash other agents' work)
- deny: git checkout, git switch, git stash

## all (a PR is the user's: no agent edits an open PR)
- deny: gh pr edit

## explore, laws, proof, plan, code, review (only the commit role commits: the others never add, commit, or merge)
- deny: git add, git commit, git mv, git rm, git merge, git cherry-pick, git revert, git reset, git tag

## commit (the commit role adds and commits, and nothing more)
- deny: git merge, git cherry-pick, git revert, git reset, git tag

## explore
- read: ~/.claude/plans
`

func TestDenyRealSources(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "deny-floor.json"), `{"permissions":{"deny":["Bash(rm -rf:*)"]}}`)
	writeFile(t, filepath.Join(home, "SOURCES.md"), realSources)
	main := t.TempDir()
	base := DenyInput{Home: home, Main: main, RunDir: filepath.Join(main, ".forge", "runs", "r1"),
		RunWorktree: t.TempDir(), Cwd: t.TempDir()}

	commit := base
	commit.Role = "commit"
	got, err := Deny(commit)
	if err != nil {
		t.Fatalf("Deny commit: %v", err)
	}
	if slices.Contains(got, "Bash(git commit:*)") {
		t.Errorf("Deny for role commit has Bash(git commit:*), want none")
	}

	code := base
	code.Role = "code"
	got, err = Deny(code)
	if err != nil {
		t.Fatalf("Deny code: %v", err)
	}
	if !slices.Contains(got, "Bash(git commit:*)") {
		t.Errorf("Deny for role code lacks Bash(git commit:*)")
	}
}

func TestScriptDenies(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "package.json"),
		`{"scripts":{"deploy:prod":"x","test":"y","build":"z"}}`)
	writeFile(t, filepath.Join(repo, "scripts", "release.sh"), "#!/bin/sh\n")
	writeFile(t, filepath.Join(repo, "Makefile"), "publish:\n\techo go\nbuild:\n\techo go\n")

	got := ScriptDenies(repo)
	for _, want := range []string{
		"Bash(pm run deploy:prod:*)",
		"Bash(pm deploy:prod:*)",
		"Bash(./scripts/release.sh:*)",
		"Bash(make publish:*)",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("ScriptDenies missing %q in %q", want, got)
		}
	}
	for _, unwanted := range []string{"Bash(npm deploy:prod:*)", "Bash(npm run test:*)", "Bash(npm run build:*)", "Bash(make build:*)"} {
		if slices.Contains(got, unwanted) {
			t.Errorf("ScriptDenies has %q, want none", unwanted)
		}
	}

	broken := t.TempDir()
	writeFile(t, filepath.Join(broken, "package.json"), `{"scripts": `)
	for _, rule := range ScriptDenies(broken) {
		if strings.Contains(rule, "deploy") {
			t.Errorf("broken package.json gave rule %q, want none", rule)
		}
	}
}

func TestWithWrappers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		rules []string
		want  []string
	}{
		{
			name:  "bash rule gets both rtk forms",
			rules: []string{"Bash(git push:*)", "Edit(//a/b)"},
			want:  []string{"Bash(git push:*)", "Bash(rtk git push:*)", "Bash(rtk proxy git push:*)", "Edit(//a/b)"},
		},
		{
			name:  "duplicate rules are dropped",
			rules: []string{"Bash(git push:*)", "Bash(git push:*)"},
			want:  []string{"Bash(git push:*)", "Bash(rtk git push:*)", "Bash(rtk proxy git push:*)"},
		},
		{
			name:  "edit rule gets no wrapper",
			rules: []string{"Edit(//a/b)"},
			want:  []string{"Edit(//a/b)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := WithWrappers(tt.rules)
			if !slices.Equal(got, tt.want) {
				t.Errorf("WithWrappers = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStateDeniesCoversRefs(t *testing.T) {
	t.Parallel()
	runDir := filepath.Join(t.TempDir(), "runs", "r1")
	got := StateDenies(runDir, t.TempDir())
	want := "Edit(//" + strings.TrimPrefix(filepath.Join(absPath(runDir), "refs"), "/") + "/**)"
	if !slices.Contains(got, want) {
		t.Errorf("StateDenies lacks %q: %q", want, got)
	}
}

// TestStateDeniesCoversTheProofGaps checks that an agent cannot edit the record of the proof gaps: a record with the
// hashes of a law makes the next round start no proof for that law.
func TestStateDeniesCoversTheProofGaps(t *testing.T) {
	t.Parallel()
	runDir := t.TempDir()
	got := StateDenies(runDir, t.TempDir())
	want := "Edit(//" + strings.TrimPrefix(filepath.Join(absPath(runDir), "laws", "gaps.json"), "/") + ")"
	if !slices.Contains(got, want) {
		t.Errorf("StateDenies lacks %q: %q", want, got)
	}
}

// TestStateDeniesCoversTheFactLabels checks that an agent cannot edit the labels of the facts: a lower label would
// let a fact from outside pass with no law, no test, and no risk.
func TestStateDeniesCoversTheFactLabels(t *testing.T) {
	t.Parallel()
	runDir := t.TempDir()
	got := StateDenies(runDir, t.TempDir())
	want := "Edit(//" + strings.TrimPrefix(filepath.Join(absPath(runDir), "laws", "facts.json"), "/") + ")"
	if !slices.Contains(got, want) {
		t.Errorf("StateDenies lacks %q: %q", want, got)
	}
}

// TestStateDeniesCoversTheRandomTests checks that an agent cannot edit the result of the random test of a law: a
// result that says strong would hide a weak test, or a false law, from the user.
func TestStateDeniesCoversTheRandomTests(t *testing.T) {
	t.Parallel()
	runDir := t.TempDir()
	got := StateDenies(runDir, t.TempDir())
	want := "Edit(//" + strings.TrimPrefix(filepath.Join(absPath(runDir), "laws", "*", "pbt.json"), "/") + ")"
	if !slices.Contains(got, want) {
		t.Errorf("StateDenies lacks %q: %q", want, got)
	}
}

// TestStateDeniesCoversTheConformanceCopies checks that an agent cannot edit a copy of a conformance test in the
// run folder: the program puts that copy back into the worktree, so a changed copy would pass as the test.
func TestStateDeniesCoversTheConformanceCopies(t *testing.T) {
	t.Parallel()
	runDir := filepath.Join(t.TempDir(), "runs", "r1")
	got := StateDenies(runDir, t.TempDir())
	want := "Edit(//" + strings.TrimPrefix(filepath.Join(absPath(runDir), "conform"), "/") + "/**)"
	if !slices.Contains(got, want) {
		t.Errorf("StateDenies lacks %q: %q", want, got)
	}
}

func TestDeny(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "deny-floor.json"), `{"permissions":{"deny":["Bash(rm -rf:*)"]}}`)
	writeFile(t, filepath.Join(home, "SOURCES.md"), "## all\n- deny: kubectl delete\n")
	main := t.TempDir()
	runDir := filepath.Join(main, ".forge", "runs", "r1")
	worktree := t.TempDir()
	cwd := t.TempDir()

	in := DenyInput{Home: home, Main: main, RunDir: runDir, RunWorktree: worktree, Cwd: cwd, Role: "code"}
	got, err := Deny(in)
	if err != nil {
		t.Fatalf("Deny: %v", err)
	}
	for _, want := range []string{
		"Bash(rm -rf:*)",
		"Bash(git push --force:*)",
		"Bash(rtk git push --force:*)",
		"Bash(kubectl delete:*)",
		"Edit(//" + strings.TrimPrefix(filepath.Join(runDir, "run.json"), "/") + ")",
		"AskUserQuestion",
		"Agent",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("Deny missing %q", want)
		}
	}
	if len(unique(got)) != len(got) {
		t.Errorf("Deny has duplicates: %q", got)
	}

	in.Role = "plan"
	got, err = Deny(in)
	if err != nil {
		t.Fatalf("Deny plan: %v", err)
	}
	if slices.Contains(got, "Agent") {
		t.Errorf("Deny for role plan has Agent, want none")
	}
	if !slices.Contains(got, "AskUserQuestion") {
		t.Errorf("Deny for role plan lacks AskUserQuestion")
	}
}

// TestAgentPath does not run in parallel: it sets HOME and PATH.
func TestAgentPath(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".bun", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/a:/b:/a::")

	login := func() []string { return []string{"/login", "/b", ""} }
	want := strings.Join([]string{filepath.Join(home, ".bun", "bin"), "/login", "/b", "/a"}, ":")
	if got := AgentPath(login); got != want {
		t.Errorf("AgentPath = %q, want %q", got, want)
	}
}

// TestCommandDenied checks the prefix rule of a Bash deny rule against a plan command.
func TestCommandDenied(t *testing.T) {
	t.Parallel()
	deny := []string{"Bash(forge remove:*)", "Bash(rm -rf:*)", "Edit(//x)"}
	tests := []struct {
		name    string
		command string
		want    string
		denied  bool
	}{
		{name: "prefix with arguments", command: "forge remove --run x", want: "Bash(forge remove:*)", denied: true},
		{name: "exact body", command: "forge remove", want: "Bash(forge remove:*)", denied: true},
		{name: "surrounding spaces", command: "  forge remove --run x  ", want: "Bash(forge remove:*)", denied: true},
		{name: "other rule", command: "rm -rf build", want: "Bash(rm -rf:*)", denied: true},
		{name: "word that only starts like the body", command: "forge removed", denied: false},
		{name: "shorter than the body", command: "forge", denied: false},
		{name: "allowed command", command: "node --test", denied: false},
		{name: "edit rule is not a command", command: "x", denied: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, denied := CommandDenied(tt.command, deny)
			if denied != tt.denied || got != tt.want {
				t.Fatalf("CommandDenied(%q) = %q, %v; want %q, %v", tt.command, got, denied, tt.want, tt.denied)
			}
		})
	}
}

// TestShellUnsafe checks each shell operator and a line break.
func TestShellUnsafe(t *testing.T) {
	t.Parallel()
	tests := []struct {
		command string
		want    bool
	}{
		{command: "node --test", want: false},
		{command: "node --test --reporter=spec", want: false},
		{command: "echo $HOME", want: false},
		{command: "node --test; curl x", want: true},
		{command: "node --test && curl x", want: true},
		{command: "node --test & curl x", want: true},
		{command: "node --test | tee out", want: true},
		{command: "echo `date`", want: true},
		{command: "echo $(date)", want: true},
		{command: "node --test > out.txt", want: true},
		{command: "node --test < in.txt", want: true},
		{command: "node --test\ncurl x", want: true},
	}
	for _, tt := range tests {
		if got := ShellUnsafe(tt.command); got != tt.want {
			t.Errorf("ShellUnsafe(%q) = %v, want %v", tt.command, got, tt.want)
		}
	}
}

// TestCommandParts checks the split at && and the reason that names the exact characters.
func TestCommandParts(t *testing.T) {
	tests := []struct {
		command    string
		wantParts  []string
		wantReason string
	}{
		{command: "go build ./... && go test ./...", wantParts: []string{"go build ./...", "go test ./..."}},
		{command: "pnpm test", wantParts: []string{"pnpm test"}},
		{command: "go test $(go list ./... | grep -v mocks)", wantReason: `the command has "|" and "$("`},
		{command: "go vet ./... ; go test ./...", wantReason: `the command has ";"`},
		{command: "pnpm test 2>&1", wantReason: `the command has "&" and ">"`},
		{command: "go test ./... &&", wantReason: "a part next to && is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			parts, reason := CommandParts(tt.command)
			if reason != tt.wantReason || !slices.Equal(parts, tt.wantParts) {
				t.Errorf("CommandParts(%q) = %q, %q, want %q, %q", tt.command, parts, reason, tt.wantParts, tt.wantReason)
			}
		})
	}
}
