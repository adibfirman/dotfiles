package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"forge/internal/drive"
	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/store"
	"forge/internal/view"
)

// recHC is an hc.Client that records each Run call. Its Run fails when err is set.
type recHC struct {
	runs []hc.RunOptions
	err  error
	// terms is what Terminals returns.
	terms []hc.Terminal
	// killed lists the addresses that Kill got, in order.
	killed []string
	// calls counts the Terminals calls. onTerms, when set, runs on each call with the new count.
	calls   int
	onTerms func(call int)
}

// Run records the options and returns the name as the terminal address.
func (r *recHC) Run(opts hc.RunOptions) (string, map[string]any, error) {
	r.runs = append(r.runs, opts)
	if r.err != nil {
		return "", nil, r.err
	}
	return opts.Name, nil, nil
}

// Read returns no screen. The commands under test do not read terminals.
func (r *recHC) Read(string, int) (string, error) { return "", nil }

// Keys does nothing.
func (r *recHC) Keys(string, ...string) error { return nil }

// Send does nothing.
func (r *recHC) Send(string, string) error { return nil }

// Get returns an empty state.
func (r *recHC) Get(string) (hc.Info, error) { return hc.Info{}, nil }

// Terminals returns the terminals that the test set. It counts the call and runs the hook.
func (r *recHC) Terminals() ([]hc.Terminal, error) {
	r.calls++
	if r.onTerms != nil {
		r.onTerms(r.calls)
	}
	return r.terms, nil
}

// Kill records the address.
func (r *recHC) Kill(address string) error {
	r.killed = append(r.killed, address)
	return nil
}

// Focus does nothing.
func (r *recHC) Focus(string) error { return nil }

// testEnv returns an Env that runs in cwd. It uses temp files for the registry and the forge home,
// and it never starts a real terminal, a shell, or a coordinator.
func testEnv(t *testing.T, cwd string, vars map[string]string) (Env, *recHC) {
	t.Helper()
	t.Setenv("FORGE_REGISTRY", filepath.Join(t.TempDir(), "runs.jsonl"))
	h := &recHC{}
	return Env{
		Cwd:        cwd,
		Getenv:     func(k string) string { return vars[k] },
		Executable: "/fake/forge",
		Home:       t.TempDir(),
		Hc:         h,
		NewDeps:    func(string) drive.Deps { return drive.Deps{} },
		LoginPath:  func() []string { return nil },
		Stdin:      strings.NewReader(""),
		IsTerminal: func() bool { return false },
	}, h
}

// runCmd runs one command and returns its exit code, stdout, and stderr.
func runCmd(e Env, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := e.Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// gitIn runs git in dir with a test identity and returns its trimmed output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newRepo makes a git repo on branch main with one commit. It returns the folder with its symlinks resolved.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "README.md")
	gitIn(t, dir, "commit", "-m", "init")
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

// writeFile writes a file and makes its folders.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// startNoDrive starts a repo run with --no-drive from a request file and returns its folder.
func startNoDrive(t *testing.T, e Env, reqText string) string {
	t.Helper()
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, reqText)
	code, out, errOut := runCmd(e, "start", req, "--here", "--no-drive")
	if code != 0 {
		t.Fatalf("start exit %d: %s", code, errOut)
	}
	return lastLine(out)
}

// lastLine returns the last line of text, without its newline.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	return lines[len(lines)-1]
}

// loadRunFile reads run.json of a run folder.
func loadRunFile(t *testing.T, dir string) store.Run {
	t.Helper()
	run, err := store.LoadRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// TestStartRepoRunWritesRecord checks the run folder, run.json, request, registry, and last stdout line of a repo start.
func TestStartRepoRunWritesRecord(t *testing.T) {
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	req := "# Show the notice\n\nBody text\n"
	dir := startNoDrive(t, e, req)

	wantDir := filepath.Join(repo, ".forge", "runs", "local-show-the-notice")
	if dir != wantDir {
		t.Fatalf("run folder = %q, want %q", dir, wantDir)
	}
	run := loadRunFile(t, dir)
	head := gitIn(t, repo, "rev-parse", "HEAD")
	if run.Mode != "repo" || run.Explore != "auto" || run.Title != "Show the notice" {
		t.Fatalf("run.json = %+v", run)
	}
	if len(run.Repos) != 1 || run.Repos[0].Name != filepath.Base(repo) || run.Repos[0].BaseCommit != head {
		t.Fatalf("repos = %+v, want one entry with base commit %s", run.Repos, head)
	}
	got, err := os.ReadFile(filepath.Join(dir, "request.md"))
	if err != nil || string(got) != req {
		t.Fatalf("request.md = %q, %v", got, err)
	}
	entries, err := store.Entries()
	if err != nil || len(entries) != 1 || entries[0].Dir != dir {
		t.Fatalf("registry entries = %+v, %v", entries, err)
	}
	if len(h.runs) != 0 {
		t.Fatalf("--no-drive started %d terminals", len(h.runs))
	}
}

// TestStartHidesForgeFolder checks that a repo start hides .forge/ from git, and that a second start adds no second line.
func TestStartHidesForgeFolder(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	startNoDrive(t, e, "# First hidden run\n")
	dirty, err := gitx.Dirty(repo)
	if err != nil || len(dirty) != 0 {
		t.Fatalf("after the first start, Dirty = %v, %v; want none", dirty, err)
	}
	startNoDrive(t, e, "# Second hidden run\n")
	exclude := filepath.Join(gitIn(t, repo, "rev-parse", "--path-format=absolute", "--git-common-dir"), "info", "exclude")
	data, err := os.ReadFile(exclude)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), ".forge/"); n != 1 {
		t.Fatalf("exclude file has %d .forge/ lines, want 1:\n%s", n, data)
	}
}

// isolateWorktrees points HERDR_APP_HOME to a temp settings.json so repo worktree tests never write into ~/.herdr/worktrees.
func isolateWorktrees(t *testing.T) string {
	t.Helper()
	appHome := t.TempDir()
	wtRoot := filepath.Join(t.TempDir(), "wts")
	writeFile(t, filepath.Join(appHome, "settings.json"), `{"worktrees":{"directory":"`+wtRoot+`"}}`)
	t.Setenv("HERDR_APP_HOME", appHome)
	return wtRoot
}

// TestStartFrontMatterSetsBranchTitleAndExplore checks that front matter fills the branch, title, explore, and until, and that the driver starts.
func TestStartFrontMatterSetsBranchTitleAndExplore(t *testing.T) {
	isolateWorktrees(t)
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	req := "---\nbranch: fix/TEST-9\ntitle: Show it once\nexplore: me\nuntil: plan\n---\nSome body\n"
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, req)
	code, out, errOut := runCmd(e, "start", file)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	dir := lastLine(out)
	run := loadRunFile(t, dir)
	if run.ID != "fix-test-9" || run.Branch != "fix/TEST-9" || run.Title != "Show it once" || run.Explore != "me" || run.Until != store.StepPlan {
		t.Fatalf("run = %+v", run)
	}
}

func TestStartExploreSkipCopiesPreformattedSpecAndSavesUntil(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	req := filepath.Join(t.TempDir(), "SPEC.md")
	writeFile(t, req, "# Direct spec\n## Rules\nR1: return 200.\n")
	code, out, errOut := runCmd(e, "start", req, "--here", "--explore", "skip", "--until", "plan", "--no-drive")
	if code != 0 {
		t.Fatalf("start exit %d: %s", code, errOut)
	}
	dir := lastLine(out)
	run := loadRunFile(t, dir)
	if run.Explore != "skip" || run.Until != store.StepPlan {
		t.Fatalf("run = %+v, want explore=skip until=plan", run)
	}
	specData, err := os.ReadFile(filepath.Join(dir, "SPEC.md"))
	if err != nil || !strings.Contains(string(specData), "R1: return 200.") {
		t.Fatalf("SPEC.md = %q, %v", specData, err)
	}
}

func TestFollowupAndResumeAcceptSkipAndUntil(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Base\n")
	code, out, errOut := runCmd(e, "followup", dir, "adjust plan", "--explore", "skip", "--until", "plan")
	if code != 0 {
		t.Fatalf("followup exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "follow-up 1 saved") {
		t.Fatalf("followup out = %q", out)
	}
	run := loadRunFile(t, dir)
	fus, err := store.ReadFollowups(run)
	if err != nil || len(fus) != 1 || fus[0].Explore != "skip" || fus[0].Until != store.StepPlan {
		t.Fatalf("followups = %+v, %v", fus, err)
	}
	// Mark round 1 done at StepPlan with a plan file, then resume to StepExecute.
	writeFile(t, run.PlanPath(1), "## Tasks\n### T1: Do\nRepo: "+filepath.Base(repo)+"\nFiles: a.txt\n")
	if err := store.SaveRound(run, store.Round{N: 1, Start: store.StepExplore, Until: store.StepPlan, Step: store.StepDone, Status: store.RoundDone}); err != nil {
		t.Fatal(err)
	}
	for flag, want := range map[string]string{
		"F1": "the facts of the run have no labels yet",
		" ,": "--raise needs the ids of facts",
	} {
		if code, _, errOut := runCmd(e, "resume", "--run", dir, "--raise", flag); code == 0 || !strings.Contains(errOut, want) {
			t.Fatalf("resume --raise %q: exit %d, err %q, want %q", flag, code, errOut, want)
		}
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--accept", "N1"}, "no round that waits for a decision on the risks"},
		{[]string{"--fix", ","}, "--fix needs the ids of risks"},
		{[]string{"--accept", "N1", "--until", "execute"}, "--accept and --fix cannot be combined"},
		{[]string{"--fix", "N1", "--raise", "F1"}, "--accept and --fix cannot be combined"},
	} {
		if code, _, errOut := runCmd(e, append([]string{"resume", "--run", dir}, tt.args...)...); code == 0 || !strings.Contains(errOut, tt.want) {
			t.Fatalf("resume %q: exit %d, err %q, want %q", tt.args, code, errOut, tt.want)
		}
	}
	code, out, errOut = runCmd(e, "resume", "--run", dir, "--until", "execute")
	if code != 0 || !strings.Contains(out, "round continued") {
		t.Fatalf("resume exit %d, out %q, err %q", code, out, errOut)
	}
	r2, err := store.LoadRound(run, 2)
	if err != nil || r2.Start != store.StepExecute || r2.Until != store.StepExecute {
		t.Fatalf("round 2 = %+v, %v", r2, err)
	}
}

// TestStartDriverArgv checks the terminal that starts the driver: its name, folder, label, and exact argv.
func TestStartDriverArgv(t *testing.T) {
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, "# Driver check\n")
	code, out, errOut := runCmd(e, "start", file, "--here")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	dir := lastLine(out)
	run := loadRunFile(t, dir)
	if len(h.runs) != 1 {
		t.Fatalf("started %d terminals, want 1", len(h.runs))
	}
	got := h.runs[0]
	want := hc.RunOptions{
		Name:     hc.TerminalName(run.ID, 0, "drive", 1),
		Cwd:      run.Worktree,
		Label:    run.ID + "/drive",
		Detached: true,
		Argv:     []string{"/usr/bin/env", "FORGE_NODE=drive", "/fake/forge", "drive", "--run", dir},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("driver options = %+v, want %+v", got, want)
	}
	if !strings.Contains(out, "driver started\n") {
		t.Fatalf("stdout %q does not say the driver started", out)
	}
}

// TestStartWorkspaceMakesRepoWorktree checks a workspace start with one repo worktree.
func TestStartWorkspaceMakesRepoWorktree(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, app, "init", "-b", "main")
	writeFile(t, filepath.Join(app, "a.txt"), "a\n")
	gitIn(t, app, "add", "a.txt")
	gitIn(t, app, "commit", "-m", "init")
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(t, resolved, nil)
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, "# Workspace change\n")
	code, out, errOut := runCmd(e, "start", file, "--branch", "fix/x", "--repo", "app", "--no-drive")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	dir := lastLine(out)
	run := loadRunFile(t, dir)
	if len(run.Repos) != 1 || run.Repos[0].Name != "app" {
		t.Fatalf("repos = %+v", run.Repos)
	}
	wt := filepath.Join(resolved, "worktrees", run.ID, "app")
	if run.Repos[0].Worktree != wt {
		t.Fatalf("repo worktree = %q, want %q", run.Repos[0].Worktree, wt)
	}
	if got := gitIn(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != "fix/x" {
		t.Fatalf("worktree branch = %q, want fix/x", got)
	}
}

// TestStartWorkspaceNeedsBranch checks that a workspace start without --branch is refused and makes nothing.
func TestStartWorkspaceNeedsBranch(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, filepath.Join(root, "app"), "init", "-b", "main")
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(t, resolved, nil)
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, "# No branch\n")
	code, _, errOut := runCmd(e, "start", file, "--no-drive")
	if code != 1 || !strings.Contains(errOut, "a workspace run needs --branch <name>") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(resolved, ".forge")); !os.IsNotExist(err) {
		t.Fatalf("a refused start left a .forge folder")
	}
}

// TestStartRollsBackWhenDriverFails checks that a failed driver start removes the run folder and its registry line.
func TestStartRollsBackWhenDriverFails(t *testing.T) {
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	h.err = os.ErrPermission
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, "# Will fail\n")
	code, _, errOut := runCmd(e, "start", file, "--here")
	if code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, errOut)
	}
	dir := filepath.Join(repo, ".forge", "runs", "local-will-fail")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("run folder %s still exists after the failed start", dir)
	}
	entries, err := store.Entries()
	if err != nil || len(entries) != 0 {
		t.Fatalf("registry still lists %+v, %v", entries, err)
	}
	if !strings.Contains(errOut, "The run folder was removed") {
		t.Fatalf("stderr %q does not say the folder was removed", errOut)
	}
}

// TestStartRefusesExistingRun checks that a second start with the same id is refused and names the branch.
func TestStartRefusesExistingRun(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	startNoDrive(t, e, "# Same title\n")
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, "# Same title\n")
	code, _, errOut := runCmd(e, "start", file, "--here", "--no-drive")
	if code != 1 || !strings.Contains(errOut, "exists already") || !strings.Contains(errOut, "local-same-title") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

// TestStatusJSONOfRun checks the status JSON of a run with one round.
func TestStatusJSONOfRun(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Status run\n")
	run := loadRunFile(t, dir)
	if err := store.SaveRound(run, store.Round{N: 1, Start: store.StepExplore, Step: store.StepExplore, Status: store.RoundRunning}); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCmd(e, "status", "--run", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var st view.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status is not JSON: %v\n%s", err, out)
	}
	if st.Run.ID != run.ID || st.Round != 1 || st.Status != "running" || st.Run.Old {
		t.Fatalf("status = %+v", st)
	}
}

// writeOldRun makes an old run folder with one cycle and a grill spec, and registers it.
func writeOldRun(t *testing.T, e Env, main, ticket, branch string) string {
	t.Helper()
	dir := filepath.Join(main, ".forge", "tickets", ticket)
	writeFile(t, filepath.Join(dir, "run.json"),
		`{"ticket":"`+ticket+`","branch":"`+branch+`","main":"`+main+`","worktree":"`+main+`","created":"2026-01-01T00:00:00Z"}`)
	if err := os.MkdirAll(filepath.Join(dir, "cycles", "001-initial"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "cycles", "001-initial", "grill", "SPEC.md"), "# old spec\n")
	reg := os.Getenv("FORGE_REGISTRY")
	line := `{"ticket":"` + ticket + `","dir":"` + dir + `","created":"2026-01-01T00:00:00Z"}` + "\n"
	appendTo(t, reg, line)
	return dir
}

// appendTo appends text to a file.
func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// TestStatusOfOldRun checks that an old run folder shows as an old run.
func TestStatusOfOldRun(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := writeOldRun(t, e, repo, "old-1", "fix/old-1")
	code, out, errOut := runCmd(e, "status", "--run", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var st view.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status is not JSON: %v", err)
	}
	if !st.Run.Old || st.Run.ID != "old-1" {
		t.Fatalf("status run = %+v, want an old run with id old-1", st.Run)
	}
}

// TestRunsListsNewAndOld checks `runs --json` with one new run and one old run.
func TestRunsListsNewAndOld(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	newDir := startNoDrive(t, e, "# Listed run\n")
	writeOldRun(t, e, repo, "old-1", "fix/old-1")
	code, out, errOut := runCmd(e, "runs", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var rows []runRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("runs is not JSON: %v\n%s", err, out)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2: %s", len(rows), out)
	}
	byDir := map[string]runRow{}
	for _, r := range rows {
		byDir[r.Dir] = r
	}
	nr, ok := byDir[newDir]
	if !ok || nr.Old || nr.Ticket != nr.ID || nr.Status != "running" {
		t.Fatalf("new run row = %+v", nr)
	}
	or, ok := byDir[filepath.Join(repo, ".forge", "tickets", "old-1")]
	if !ok || !or.Old || or.Ticket != "old-1" || or.Status == "" {
		t.Fatalf("old run row = %+v", or)
	}
	state := filepath.Dir(os.Getenv("FORGE_REGISTRY"))
	if nr.Chat != filepath.Join(newDir, "chat.json") {
		t.Fatalf("new run chat = %q, want its run folder", nr.Chat)
	}
	if or.Chat != filepath.Join(state, "chats", "old-1", "chat.json") {
		t.Fatalf("old run chat = %q, want the state folder", or.Chat)
	}
}

// TestFollowupSavesAndStartsDriver checks a follow-up on a new run with --start explore, that the start step prove
// and the old --source flag are refused, and that --start plan is saved in the follow-up.
func TestFollowupSavesAndStartsDriver(t *testing.T) {
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Follow me\n")
	code, out, errOut := runCmd(e, "followup", dir, "Also do the second part", "--start", "explore")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "follow-up 1 saved") || !strings.Contains(out, "driver started") {
		t.Fatalf("stdout = %q", out)
	}
	fus, err := store.ReadFollowups(loadRunFile(t, dir))
	if err != nil || len(fus) != 1 || fus[0].Start != "explore" || fus[0].Source != "" || fus[0].Text != "Also do the second part" {
		t.Fatalf("followups = %+v, %v", fus, err)
	}
	if len(h.runs) != 1 {
		t.Fatalf("started %d terminals, want 1", len(h.runs))
	}
	code, _, errOut = runCmd(e, "followup", dir, "Bad start", "--start", "prove")
	if code != 1 || !strings.Contains(errOut, `--start must be explore or plan, not "prove"`) {
		t.Fatalf("start prove: exit %d, stderr %q", code, errOut)
	}
	code, _, errOut = runCmd(e, "followup", dir, "Old flag", "--source", "qa")
	if code != 1 || !strings.Contains(errOut, "--source is gone: a follow-up starts at explore, or at plan with --start plan") {
		t.Fatalf("old source flag: exit %d, stderr %q", code, errOut)
	}
	if fus, err := store.ReadFollowups(loadRunFile(t, dir)); err != nil || len(fus) != 1 {
		t.Fatalf("followups after the refused commands = %+v, %v, want still 1", fus, err)
	}
	if code, _, errOut = runCmd(e, "followup", dir, "Only the plan", "--start", "plan"); code != 0 {
		t.Fatalf("start plan: exit %d, stderr %q", code, errOut)
	}
	if fus, err := store.ReadFollowups(loadRunFile(t, dir)); err != nil || len(fus) != 2 || fus[1].Start != "plan" {
		t.Fatalf("followups after --start plan = %+v, %v, want a second follow-up with the start plan", fus, err)
	}
}

// TestStatusShowsOldRoundWithSource checks that a round.json from an earlier forge, with a source label and
// a start at execute, still loads and shows in the status.
func TestStatusShowsOldRoundWithSource(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Legacy run\n")
	run := loadRunFile(t, dir)
	writeFile(t, run.RoundPath(1), `{"n":1,"start":"execute","step":"execute","status":"running","followup":{"id":1,"text":"also do Y","source":"qa"}}`)
	code, out, errOut := runCmd(e, "status", "--run", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var st view.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status is not JSON: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"start": "execute"`) && !strings.Contains(out, `"start":"execute"`) {
		t.Fatalf("status does not show the start execute: %s", out)
	}
	if !strings.Contains(out, `"source": "qa"`) && !strings.Contains(out, `"source":"qa"`) {
		t.Fatalf("status does not show the old source: %s", out)
	}
}

// TestFollowupOnOldRunMakesNewRun checks that a follow-up on an old run makes a new run with `from` and old-SPEC.md.
func TestFollowupOnOldRunMakesNewRun(t *testing.T) {
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	oldDir := writeOldRun(t, e, repo, "old-2", "fix/old-2")
	code, out, errOut := runCmd(e, "followup", oldDir, "Fix the rest")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	newDir := filepath.Join(repo, ".forge", "runs", "fix-old-2")
	if !strings.Contains(out, "new run fix-old-2 made from the old run") {
		t.Fatalf("stdout = %q", out)
	}
	run := loadRunFile(t, newDir)
	if run.From != oldDir || run.Branch != "fix/old-2" {
		t.Fatalf("new run = %+v", run)
	}
	spec, err := os.ReadFile(filepath.Join(newDir, "old-SPEC.md"))
	if err != nil || string(spec) != "# old spec\n" {
		t.Fatalf("old-SPEC.md = %q, %v", spec, err)
	}
	if len(h.runs) != 1 {
		t.Fatalf("started %d terminals, want 1", len(h.runs))
	}
}

// TestRemoveDeletesNewRunAndRefusesOld checks that remove deletes a new run and refuses an old one.
func TestRemoveDeletesNewRunAndRefusesOld(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Remove me\n")
	if code, _, errOut := runCmd(e, "remove", "--run", dir, "--yes"); code != 0 {
		t.Fatalf("remove exit %d: %s", code, errOut)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("run folder still exists after remove")
	}
	oldDir := writeOldRun(t, e, repo, "old-3", "fix/old-3")
	code, _, errOut := runCmd(e, "remove", "--run", oldDir)
	if code != 1 || !strings.Contains(errOut, "an old run is read-only: delete its folder by hand") {
		t.Fatalf("old remove: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(oldDir); err != nil {
		t.Fatalf("old run folder was touched: %v", err)
	}
}

// TestAgentCannotChangeRuns checks that an agent node is refused for start, followup, and conform, and the driver
// is not.
func TestAgentCannotChangeRuns(t *testing.T) {
	repo := newRepo(t)
	file := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, file, "# Agent check\n")

	agent, _ := testEnv(t, repo, map[string]string{"FORGE_NODE": "code-t1-t1"})
	for _, args := range [][]string{{"start", file, "--here", "--no-drive"}, {"followup", repo, "text"}, {"conform", "--run", repo}} {
		code, _, errOut := runCmd(agent, args...)
		if code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
			t.Fatalf("%v as an agent: exit %d, stderr %q", args, code, errOut)
		}
	}

	driver, _ := testEnv(t, repo, map[string]string{"FORGE_NODE": "drive"})
	if code, _, errOut := runCmd(driver, "start", file, "--here", "--no-drive"); code != 0 {
		t.Fatalf("start as the driver: exit %d: %s", code, errOut)
	}
}

// TestUnknownCommandExitsTwo checks the exit code of an unknown command.
func TestUnknownCommandExitsTwo(t *testing.T) {
	e, _ := testEnv(t, t.TempDir(), nil)
	if code, _, _ := runCmd(e, "nope"); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

// TestNeedsUserOnlyForStoppedRound checks that only a stopped round needs the user. A running explore node in
// mode me does not: it writes its questions to a file and the round stops.
func TestNeedsUserOnlyForStoppedRound(t *testing.T) {
	running := store.Round{N: 1, Status: store.RoundRunning, Nodes: []store.Node{{ID: "explore", Kind: store.KindExplore, Status: store.NodeRunning}}}
	if needsUser(running, true) {
		t.Fatal("a running explore node needs the user")
	}
	if !needsUser(store.Round{N: 1, Status: store.RoundStopped}, true) {
		t.Fatal("a stopped round does not need the user")
	}
	if needsUser(store.Round{N: 1, Status: store.RoundStopped}, false) {
		t.Fatal("a run with no round needs the user")
	}
}

// TestPickTitleOrder checks that the title comes from the flag, then the front matter, then the heading, then the first words.
func TestPickTitleOrder(t *testing.T) {
	cases := []struct {
		name, flag, fm, body, want string
	}{
		{"flag wins", "From flag", "From front", "# Heading\nbody", "From flag"},
		{"front matter next", "", "From front", "# Heading\nbody", "From front"},
		{"heading next", "", "", "text\n# Heading\nbody", "Heading"},
		{"first eight words", "", "", "one two three four five six seven eight nine ten", "one two three four five six seven eight"},
	}
	for _, c := range cases {
		got, err := pickTitle(c.flag, c.fm, c.body)
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// TestParseOwnerRepo checks the owner/name of common git URLs.
func TestParseOwnerRepo(t *testing.T) {
	cases := map[string]string{
		"https://github.com/acme/tool.git": "acme/tool",
		"git@github.com:acme/tool.git":     "acme/tool",
		"https://github.com/acme/tool/":    "acme/tool",
		"":                                 "",
	}
	for url, want := range cases {
		if got := parseOwnerRepo(url); got != want {
			t.Errorf("parseOwnerRepo(%q) = %q, want %q", url, got, want)
		}
	}
}

// TestHelpCoversAllCommands checks that every registered command appears in `forge help`.
func TestHelpCoversAllCommands(t *testing.T) {
	for name := range commands {
		needle := "forge " + name
		if !strings.Contains(usage, needle) {
			t.Errorf("command %q is missing from usage text", name)
		}
	}
}
