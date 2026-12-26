package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"forge/internal/hc"
	"forge/internal/judge"
	"forge/internal/store"
)

// cmdBegin transitions a 0-round chat-only run into round 1, sets up its branch/worktrees if needed,
// writes request.md (and SPEC.md when --explore skip applies), and starts the driver unless --no-drive.
func cmdBegin(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args,
		[]string{"run", "branch", "base", "repo", "explore", "until", "title", "ref"},
		[]string{"here", "no-drive", "json"})
	if err != nil {
		return err
	}
	if len(f.pos) == 0 {
		return usagef("forge begin needs a file or text: forge begin [--run <dir>] <file | text> [flags]")
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run cannot begin. Use forge followup to make a new run from it")
	}
	rounds, err := store.Rounds(run)
	if err != nil {
		return err
	}
	if len(rounds) > 0 {
		return refusef("run already has rounds; use forge followup instead")
	}
	text, err := e.readRequest(f.pos)
	if err != nil {
		return err
	}
	fm := frontMatter(text)
	body := stripFrontMatter(text)
	title, err := pickTitle(f.get("title"), fm["title"], body)
	if err != nil {
		return err
	}
	branch := firstOf(f.get("branch"), fm["branch"])
	if branch == "none" {
		branch = ""
	}
	base := firstOf(f.get("base"), fm["base"])
	if err := checkNames(branch, base, f.all("repo")); err != nil {
		return err
	}
	if run.Mode == "workspace" && firstOf(branch, run.Branch) == "" {
		return refusef("a workspace run needs --branch <name>")
	}
	if run.Mode == "repo" && len(f.all("repo")) > 0 {
		return refusef("--repo is for workspace runs. This folder is a git repo")
	}
	explore, err := e.pickExplore(f.get("explore"), fm["explore"], run.Main)
	if err != nil {
		return err
	}
	until, err := pickUntil(f.get("until"), fm["until"])
	if err != nil {
		return err
	}
	reqDir := e.Cwd
	if p := e.absPath(f.pos[0]); isFile(p) {
		reqDir = filepath.Dir(p)
	}
	reqs := []refReq{{refs: frontList(text, "refs"), cwd: reqDir}, {refs: f.all("ref"), cwd: e.Cwd}}
	st, err := e.stageRefs(run.Main, run.ID, reqs)
	if err != nil {
		return err
	}
	defer os.RemoveAll(st.dir)

	var wts []madeWT
	switch run.Mode {
	case "repo":
		if (branch != "" && branch != run.Branch) || len(run.Repos) == 0 {
			if branch != "" {
				run.Branch = branch
			}
			setupEnv := e
			setupEnv.Cwd = firstOf(run.Worktree, run.Main)
			if err := setupEnv.setupRepoRun(&run, base, f.flag("here"), &wts); err != nil {
				return e.rollbackWorktrees(err, wts)
			}
		}
	case "workspace":
		run.Branch = firstOf(branch, run.Branch)
		if err := e.setupWorkspaceRun(&run, f.all("repo"), base, &wts); err != nil {
			return e.rollbackWorktrees(err, wts)
		}
	}

	run.Explore = explore
	run.Until = until
	if f.get("title") != "" || run.Title == "New chat" || run.Title == "" {
		run.Title = title
	}
	prevReq, prevReqErr := os.ReadFile(run.RequestPath())
	hadSpec := exists(run.SpecPath())
	rollbackFiles := func() {
		if prevReqErr == nil {
			_ = os.WriteFile(run.RequestPath(), prevReq, 0o644)
		} else {
			_ = os.Remove(run.RequestPath())
		}
		if !hadSpec {
			_ = os.Remove(run.SpecPath())
		}
	}
	if err := os.WriteFile(run.RequestPath(), []byte(text), 0o644); err != nil {
		rollbackFiles()
		return e.rollbackWorktrees(fmt.Errorf("write request.md: %w", err), wts)
	}
	if explore == "skip" && len(judge.CheckSpec("", body)) == 0 {
		if err := os.WriteFile(run.SpecPath(), []byte(body), 0o644); err != nil {
			rollbackFiles()
			return e.rollbackWorktrees(fmt.Errorf("write SPEC.md: %w", err), wts)
		}
	}
	if err := mergeOrMoveRefs(st.dir, run.Dir); err != nil {
		rollbackFiles()
		return e.rollbackWorktrees(fmt.Errorf("move the references into the run: %w", err), wts)
	}
	if err := store.SaveRun(run); err != nil {
		rollbackFiles()
		return e.rollbackWorktrees(err, wts)
	}
	if err := store.Register(run); err != nil {
		rollbackFiles()
		return e.rollbackWorktrees(err, wts)
	}
	syncChatTabTitle(e, run)

	noDrive := f.flag("no-drive")
	var started bool
	if !noDrive {
		started, err = e.startDriver(run)
		if err != nil {
			return err
		}
	}
	if f.flag("json") {
		return writeJSON(out, map[string]string{"run": run.Dir, "id": run.ID})
	}
	if !noDrive {
		writeDriverLine(out, started)
	}
	fmt.Fprintln(out, run.Dir)
	return nil
}

// mergeOrMoveRefs moves staged refs into runDir, merging entries if runDir/refs already exists.
func mergeOrMoveRefs(stage, runDir string) error {
	if stage == "" {
		return nil
	}
	src := filepath.Join(stage, "refs")
	if !exists(src) {
		return nil
	}
	dst := filepath.Join(runDir, "refs")
	if !exists(dst) {
		return os.Rename(src, dst)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if err := os.Rename(filepath.Join(src, ent.Name()), filepath.Join(dst, ent.Name())); err != nil {
			return err
		}
	}
	return nil
}

// syncChatTabTitle updates the herdr-app tab title best-effort if chat.json records a tab.
func syncChatTabTitle(e Env, run store.Run) {
	tr, ok := e.Hc.(hc.TabRunner)
	if !ok {
		return
	}
	data, err := os.ReadFile(filepath.Join(run.Dir, "chat.json"))
	if err != nil {
		return
	}
	var chat struct {
		Tab string `json:"tab"`
	}
	if err := json.Unmarshal(data, &chat); err != nil || chat.Tab == "" {
		return
	}
	_ = tr.RenameTab(chat.Tab, "Forge: "+firstOf(run.Title, run.ID, "New chat"))
}
