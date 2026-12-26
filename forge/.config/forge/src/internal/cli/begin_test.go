package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/view"
)

// tabChatHC is an hc.Client + hc.TabRunner for testing RunInTab, RenameTab, and fallback to hc.Run.
type tabChatHC struct {
	*chatHC
	tabRuns     []hc.TabRunOptions
	renames     [][2]string
	labels      [][3]string
	tabTerm     string
	tabID       string
	runInTabErr error
}

func (c *tabChatHC) RunInTab(opts hc.TabRunOptions) (string, string, error) {
	c.tabRuns = append(c.tabRuns, opts)
	if c.runInTabErr != nil {
		return "", "", c.runInTabErr
	}
	return c.tabTerm, c.tabID, nil
}

func (c *tabChatHC) RenameTab(tab, name string) error {
	c.renames = append(c.renames, [2]string{tab, name})
	return nil
}

func (c *tabChatHC) Label(terminal, key, value string) error {
	c.labels = append(c.labels, [3]string{terminal, key, value})
	return nil
}

// decodeStartJSON parses the JSON output of `forge start --json` or `forge begin --json`.
func decodeStartJSON(t *testing.T, out string) (dir, id string) {
	t.Helper()
	var res struct {
		Run string `json:"run"`
		ID  string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("decode start json %q: %v", out, err)
	}
	if res.Run == "" || res.ID == "" {
		t.Fatalf("start json missing run or id: %+v", res)
	}
	return res.Run, res.ID
}

func TestStartChatOnlyRepoAndWorkspace(t *testing.T) {
	// Repo mode without request or --branch.
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	code, out, errOut := runCmd(e, "start", "--chat-only", "--json")
	if code != 0 {
		t.Fatalf("repo start --chat-only exit %d: %s", code, errOut)
	}
	repoDir, repoID := decodeStartJSON(t, out)
	if !strings.HasPrefix(repoID, "chat-") {
		t.Fatalf("repo chat-only id = %q, want chat- prefix", repoID)
	}
	repoRun := loadRunFile(t, repoDir)
	if repoRun.Mode != "repo" || repoRun.Title != "New chat" {
		t.Fatalf("repo run = %+v, want mode=repo title='New chat'", repoRun)
	}
	if rounds, err := store.Rounds(repoRun); err != nil || len(rounds) != 0 {
		t.Fatalf("repo rounds = %v, %v, want 0", rounds, err)
	}
	if len(h.runs) != 0 {
		t.Fatalf("repo chat-only started %d driver terminals, want 0", len(h.runs))
	}
	row := rowFor(t, runRowsOf(t, e), repoDir)
	if row.Status != "chat" || row.Step != "chat" || row.Round != 0 {
		t.Fatalf("repo runs row = %+v, want status=chat step=chat round=0", row)
	}

	// Verify status --json and text for chat-only run.
	code, stOut, errOut := runCmd(e, "status", "--run", repoDir, "--json")
	if code != 0 {
		t.Fatalf("status exit %d: %s", code, errOut)
	}
	var st view.Status
	if err := json.Unmarshal([]byte(stOut), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.Status != "chat" || st.Round != 0 {
		t.Fatalf("status = %+v, want status=chat round=0", st)
	}

	// Workspace mode without request or --branch.
	ws, _ := newWorkspace(t)
	ew, hw := testEnv(t, ws, nil)
	code, out, errOut = runCmd(ew, "start", "--chat-only", "--json")
	if code != 0 {
		t.Fatalf("workspace start --chat-only exit %d: %s", code, errOut)
	}
	wsDir, wsID := decodeStartJSON(t, out)
	if !strings.HasPrefix(wsID, "chat-") {
		t.Fatalf("workspace chat-only id = %q, want chat- prefix", wsID)
	}
	wsRun := loadRunFile(t, wsDir)
	if wsRun.Mode != "workspace" || wsRun.Branch != "" || wsRun.Worktree != ws || len(wsRun.Repos) != 0 || wsRun.Title != "New chat" {
		t.Fatalf("workspace run = %+v", wsRun)
	}
	if rounds, err := store.Rounds(wsRun); err != nil || len(rounds) != 0 {
		t.Fatalf("workspace rounds = %v, %v, want 0", rounds, err)
	}
	if len(hw.runs) != 0 {
		t.Fatalf("workspace chat-only started %d driver terminals, want 0", len(hw.runs))
	}
	wsRow := rowFor(t, runRowsOf(t, ew), wsDir)
	if wsRow.Status != "chat" || wsRow.Step != "chat" || wsRow.Round != 0 || wsRow.Mode != "workspace" {
		t.Fatalf("workspace runs row = %+v, want status=chat step=chat round=0 mode=workspace", wsRow)
	}
}

func TestBeginTransitionsChatOnlyRun(t *testing.T) {
	rawWT := isolateWorktrees(t)
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(rawWT))
	if err != nil {
		t.Fatal(err)
	}
	wtRoot := filepath.Join(resolvedParent, filepath.Base(rawWT))

	// Repo mode transition: writes request.md, updates "New chat" title, creates worktree/branch, starts driver.
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	code, out, errOut := runCmd(e, "start", "--chat-only", "--json")
	if code != 0 {
		t.Fatalf("start --chat-only exit %d: %s", code, errOut)
	}
	repoDir, _ := decodeStartJSON(t, out)

	reqText := "# Add login banner\n\nShow the banner once.\n"
	code, out, errOut = runCmd(e, "begin", "--run", repoDir, "--branch", "fix/begin-1", reqText)
	if code != 0 {
		t.Fatalf("begin repo exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "driver started") {
		t.Fatalf("begin stdout = %q, want driver started", out)
	}
	if len(h.runs) != 1 || h.runs[0].Label != loadRunFile(t, repoDir).ID+"/drive" {
		t.Fatalf("driver runs = %+v, want 1 drive terminal", h.runs)
	}
	gotReq, err := os.ReadFile(filepath.Join(repoDir, "request.md"))
	if err != nil || string(gotReq) != reqText {
		t.Fatalf("request.md = %q, %v; want %q", gotReq, err, reqText)
	}
	updated := loadRunFile(t, repoDir)
	if updated.Title != "Add login banner" {
		t.Fatalf("updated title = %q, want 'Add login banner'", updated.Title)
	}
	if updated.Branch != "fix/begin-1" || !strings.HasPrefix(updated.Worktree, wtRoot) {
		t.Fatalf("updated branch/worktree = %q / %q, want fix/begin-1 under %q", updated.Branch, updated.Worktree, wtRoot)
	}
	if gotBranch := gitIn(t, updated.Worktree, "rev-parse", "--abbrev-ref", "HEAD"); gotBranch != "fix/begin-1" {
		t.Fatalf("worktree branch = %q, want fix/begin-1", gotBranch)
	}
	if row := rowFor(t, runRowsOf(t, e), repoDir); row.Title != "Add login banner" || row.Status != "running" {
		t.Fatalf("runs row after begin = %+v, want title='Add login banner' status=running", row)
	}

	// Refuses if rounds already exist.
	if err := store.SaveRound(updated, store.Round{N: 1, Start: store.StepExplore, Step: store.StepExplore, Status: store.RoundRunning}); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = runCmd(e, "begin", "--run", repoDir, "Another request")
	if code != 1 || !strings.Contains(errOut, "run already has rounds; use forge followup instead") {
		t.Fatalf("begin with existing round: exit %d, stderr %q, want refusal", code, errOut)
	}

	// Workspace mode transition: requires --branch, sets up repo worktree, starts driver.
	ws, _ := newWorkspace(t)
	ew, hw := testEnv(t, ws, nil)
	code, out, errOut = runCmd(ew, "start", "--chat-only", "--json")
	if code != 0 {
		t.Fatalf("workspace start --chat-only exit %d: %s", code, errOut)
	}
	wsDir, _ := decodeStartJSON(t, out)

	code, _, errOut = runCmd(ew, "begin", "--run", wsDir, "--repo", "app", "Workspace task")
	if code != 1 || !strings.Contains(errOut, "a workspace run needs --branch <name>") {
		t.Fatalf("workspace begin without --branch: exit %d, stderr %q", code, errOut)
	}
	code, _, errOut = runCmd(ew, "begin", "--run", wsDir, "--branch", "feat/ws-1", "--repo", "app", "Workspace task")
	if code != 0 {
		t.Fatalf("workspace begin exit %d: %s", code, errOut)
	}
	wsRun := loadRunFile(t, wsDir)
	wantWT := filepath.Join(ws, "worktrees", wsRun.ID, "app")
	if wsRun.Title != "Workspace task" || wsRun.Branch != "feat/ws-1" || len(wsRun.Repos) != 1 || wsRun.Repos[0].Worktree != wantWT {
		t.Fatalf("workspace run after begin = %+v, want worktree %q", wsRun, wantWT)
	}
	if gotBranch := gitIn(t, wantWT, "rev-parse", "--abbrev-ref", "HEAD"); gotBranch != "feat/ws-1" {
		t.Fatalf("workspace worktree branch = %q, want feat/ws-1", gotBranch)
	}
	if len(hw.runs) != 1 {
		t.Fatalf("workspace begin started %d driver terminals, want 1", len(hw.runs))
	}
}

func TestChatUsesTabRunnerAndRenameSyncsTab(t *testing.T) {
	t.Setenv("FORGE_TRUST_WAIT_MS", "1")
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")

	th := &tabChatHC{
		chatHC: &chatHC{Fake: &hc.Fake{
			Infos:   map[string]hc.Info{},
			Screens: map[string][]string{},
		}},
		tabTerm: "tab-term-1",
		tabID:   "tab-id-1",
	}
	e.Hc = th

	code, out, errOut := runCmd(e, "start", "--chat-only", "--space", "sp-42", "--title", "Fix login", "--json")
	if code != 0 {
		t.Fatalf("start --chat-only exit %d: %s", code, errOut)
	}
	runDir, _ := decodeStartJSON(t, out)
	run := loadRunFile(t, runDir)

	th.Screens[th.tabTerm] = []string{"❯ \n"}
	th.Screens[chatName(run)] = []string{"❯ \n"}

	// forge chat --focus uses RunInTab with "Forge: <title>" and saves tab & space in chat.json.
	code, out, errOut = runCmd(e, "chat", "--run", runDir, "--focus")
	if code != 0 {
		t.Fatalf("chat --focus exit %d: %s", code, errOut)
	}
	if out != "chat started: tab-term-1\n" {
		t.Fatalf("chat stdout = %q, want 'chat started: tab-term-1\\n'", out)
	}
	if len(th.tabRuns) != 1 || len(th.runs) != 0 {
		t.Fatalf("tabRuns = %d, hc.Runs = %d; want 1, 0", len(th.tabRuns), len(th.runs))
	}
	gotOpts := th.tabRuns[0]
	if gotOpts.Name != "Forge: Fix login" || gotOpts.Space != "sp-42" || !gotOpts.Focus || gotOpts.Cwd != run.Worktree || gotOpts.Label != run.ID+"/chat" {
		t.Fatalf("RunInTab options = %+v", gotOpts)
	}
	saved, err := readChatFile(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != "tab-term-1" || saved.Tab != "tab-id-1" || saved.Space != "sp-42" {
		t.Fatalf("chat.json = %+v, want terminal=tab-term-1 tab=tab-id-1 space=sp-42", saved)
	}

	// forge rename calls RenameTab with "Forge: <newTitle>".
	code, _, errOut = runCmd(e, "rename", "--run", runDir, "Better title")
	if code != 0 {
		t.Fatalf("rename exit %d: %s", code, errOut)
	}
	if len(th.renames) != 1 || th.renames[0] != [2]string{"tab-id-1", "Forge: Better title"} {
		t.Fatalf("RenameTab calls = %+v, want [[tab-id-1, 'Forge: Better title']]", th.renames)
	}

	// Without --focus, forge chat starts a detached hc.Run directly without opening a tab.
	th.Infos["tab-term-1"] = hc.Info{State: "exited"}
	code, out, errOut = runCmd(e, "chat", "--run", runDir)
	if code != 0 {
		t.Fatalf("detached chat exit %d: %s", code, errOut)
	}
	if len(th.tabRuns) != 1 || len(th.runs) != 1 {
		t.Fatalf("after detached chat: tabRuns = %d, hc.Runs = %d; want 1, 1", len(th.tabRuns), len(th.runs))
	}
	if out != "chat started: "+chatName(run)+"\n" {
		t.Fatalf("detached stdout = %q, want terminal %q", out, chatName(run))
	}
	saved, err = readChatFile(runDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != chatName(run) || saved.Tab != "" {
		t.Fatalf("detached chat.json = %+v, want terminal %q and empty tab", saved, chatName(run))
	}

	// With --focus, a RunInTab failure surfaces as a clear refusal.
	th.Infos[chatName(run)] = hc.Info{State: "exited"}
	th.runInTabErr = errors.New("herdr-app unavailable")
	code, _, errOut = runCmd(e, "chat", "--run", runDir, "--focus")
	if code != 1 || !strings.Contains(errOut, "open chat tab: herdr-app unavailable") {
		t.Fatalf("focus error: exit %d, stderr %q, want open chat tab error", code, errOut)
	}
}

func TestChatRespectsRunOverrides(t *testing.T) {
	t.Setenv("FORGE_TRUST_WAIT_MS", "1")
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")
	writeFile(t, filepath.Join(e.Home, "models.json"), `{"default":{"model":"sonnet","effort":"medium"}}`)

	h := &chatHC{Fake: &hc.Fake{
		Infos:   map[string]hc.Info{},
		Screens: map[string][]string{},
	}}
	e.Hc = h

	globalModelsBefore, err := os.ReadFile(rules.ModelsPath(e.Home))
	if err != nil {
		t.Fatalf("read global models.json: %v", err)
	}

	code, out, errOut := runCmd(e, "start", "--chat-only", "--json")
	if code != 0 {
		t.Fatalf("start --chat-only exit %d: %s", code, errOut)
	}
	runDir, _ := decodeStartJSON(t, out)
	run := loadRunFile(t, runDir)
	h.Screens[chatName(run)] = []string{"❯ \n"}

	code, _, errOut = runCmd(e, "models", "set", "--run", runDir, "chat", "--agent", "agy", "--model", "gemini-4-neon-high")
	if code != 0 {
		t.Fatalf("models set --run chat exit %d: %s", code, errOut)
	}

	// Global config must remain untouched.
	if after, err := os.ReadFile(rules.ModelsPath(e.Home)); err != nil || string(after) != string(globalModelsBefore) {
		t.Fatalf("global models.json changed: %v\n%s", err, after)
	}
	if _, err := os.Stat(rules.AgentsPath(e.Home)); !os.IsNotExist(err) {
		t.Fatalf("global agents.json was created: stat err = %v", err)
	}

	code, _, errOut = runCmd(e, "chat", "--run", runDir)
	if code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}
	envArgs := h.runs[0].Argv[5:]
	if len(envArgs) < 3 || envArgs[0] != "FORGE_RUN="+run.Dir || !strings.HasPrefix(envArgs[1], "PATH=") {
		t.Fatalf("env args = %q, want FORGE_RUN and PATH", envArgs)
	}
	wantCmd := []string{"agy", "--model", "gemini-4-neon-high"}
	if !slices.Equal(envArgs[2:], wantCmd) {
		t.Fatalf("command args = %q, want %q", envArgs[2:], wantCmd)
	}
}
