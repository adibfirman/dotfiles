package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/judge"
	"forge/internal/refs"
	"forge/internal/store"
)

// frontMatterRe matches the front matter at the start of a request: the lines between two --- lines.
var frontMatterRe = regexp.MustCompile(`(?s)\A---\n(.*?)\n---\n?`)

// frontKeyRe matches one key: value line of the front matter.
var frontKeyRe = regexp.MustCompile(`^([a-z_]+):\s*(.*?)\s*(#.*)?$`)

// madeWT is a worktree that a start made. Both repo and workspace worktrees are created with git and removed on rollback.
type madeWT struct {
	repo      string
	path      string
	branch    string
	newBranch bool
}

// staged is the references that a start fetched into a temp folder before it made any worktree or run folder.
// dir holds refs/ when there are references, and the caller removes dir.
type staged struct {
	dir   string
	added []refs.Item
}

// cmdStart makes a new run, starts its driver, and prints the run folder.
// Every check and the references fetch run before a worktree, a branch, or the run folder is made.
func cmdStart(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args,
		[]string{"branch", "base", "repo", "explore", "until", "space", "title", "ref"},
		[]string{"here", "no-drive", "json", "chat-only"})
	if err != nil {
		return err
	}
	if f.flag("chat-only") {
		return e.startChatOnly(f, out)
	}
	if len(f.pos) == 0 {
		return usagef("forge start needs a file or text: forge start <file | text> [flags]")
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
	place, err := e.locate()
	if err != nil {
		return err
	}
	if place.mode == "workspace" && branch == "" {
		return refusef("a workspace run needs --branch <name>")
	}
	if place.mode == "repo" && len(f.all("repo")) > 0 {
		return refusef("--repo is for workspace runs. This folder is a git repo")
	}
	explore, err := e.pickExplore(f.get("explore"), fm["explore"], place.main)
	if err != nil {
		return err
	}
	until, err := pickUntil(f.get("until"), fm["until"])
	if err != nil {
		return err
	}
	id := store.RunID(branch, title)
	if branch == "" && store.Slug(title, 0) == "" {
		return refusef("the title has no letters or digits, so it makes no run id: use --title or --branch")
	}
	if err := checkNoRun(place.main, id); err != nil {
		return err
	}
	// The refs: list of the front matter is relative to the request file. The --ref flags are relative to the folder.
	reqDir := e.Cwd
	if p := e.absPath(f.pos[0]); isFile(p) {
		reqDir = filepath.Dir(p)
	}
	reqs := []refReq{{refs: frontList(text, "refs"), cwd: reqDir}, {refs: f.all("ref"), cwd: e.Cwd}}
	st, err := e.stageRefs(place.main, id, reqs)
	if err != nil {
		return err
	}
	defer os.RemoveAll(st.dir)
	run := store.Run{
		ID: id, Title: title, Branch: branch, Main: place.main,
		Mode: place.mode, Explore: explore, Until: until, Space: f.get("space"),
	}
	var wts []madeWT
	switch place.mode {
	case "repo":
		err = e.setupRepoRun(&run, base, f.flag("here"), &wts)
	case "workspace":
		err = e.setupWorkspaceRun(&run, f.all("repo"), base, &wts)
	}
	if err != nil {
		return e.rollbackWorktrees(err, wts)
	}
	var files map[string][]byte
	if explore == "skip" && len(judge.CheckSpec("", body)) == 0 {
		files = map[string][]byte{"SPEC.md": []byte(body)}
	}
	noDrive := f.flag("no-drive")
	made, started, err := e.launch(run, text, files, noDrive, st, false, wts)
	if err != nil {
		return err
	}
	if f.flag("json") {
		return writeJSON(out, map[string]string{"run": made.Dir, "id": made.ID})
	}
	if !noDrive {
		writeDriverLine(out, started)
	}
	fmt.Fprintln(out, made.Dir)
	return nil
}

// startChatOnly creates a 0-round chat-only run without starting a driver or making workspace worktrees.
func (e Env) startChatOnly(f flagSet, out io.Writer) error {
	place, err := e.locate()
	if err != nil {
		return err
	}
	title := firstOf(f.get("title"), strings.Join(f.pos, " "), "New chat")
	id, err := uniqueChatID(place.main)
	if err != nil {
		return err
	}
	explore := firstOf(f.get("explore"), "me")
	if explore != "auto" && explore != "me" && explore != "skip" {
		return refusef("explore must be auto, me, or skip, not %q", explore)
	}
	run := store.Run{
		ID:      id,
		Title:   title,
		Main:    place.main,
		Mode:    place.mode,
		Explore: explore,
		Space:   f.get("space"),
	}
	var wts []madeWT
	switch place.mode {
	case "repo":
		if base := f.get("base"); base != "" {
			if err := checkNames("", base, nil); err != nil {
				return err
			}
		}
		if err := e.setupRepoRun(&run, f.get("base"), true, &wts); err != nil {
			return err
		}
	case "workspace":
		run.Worktree = place.main
		run.Repos = []store.Repo{}
	}
	made, _, err := e.launch(run, "", nil, true, staged{}, false, nil)
	if err != nil {
		return err
	}
	if f.flag("json") {
		return writeJSON(out, map[string]string{"run": made.Dir, "id": made.ID})
	}
	fmt.Fprintln(out, made.Dir)
	return nil
}

// uniqueChatID returns a new chat-<6hex> run id whose folder does not exist under main yet.
func uniqueChatID(main string) (string, error) {
	for i := 0; i < 32; i++ {
		var b [3]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", fmt.Errorf("generate chat id: %w", err)
		}
		id := "chat-" + hex.EncodeToString(b[:])
		if !exists(filepath.Join(store.RunsDir(main), id)) {
			return id, nil
		}
	}
	return "", refusef("could not generate a unique chat run id")
}

// readRequest returns the request text. When the first argument is a file, the text is the file.
// Otherwise the text is the plain arguments joined.
func (e Env) readRequest(pos []string) (string, error) {
	if p := e.absPath(pos[0]); isFile(p) {
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("read the request file: %w", err)
		}
		return string(data), nil
	}
	return strings.Join(pos, " "), nil
}

// place is where a run lives: a repo or a workspace, and its main folder.
type place struct {
	mode string
	main string
}

// locate finds the place of a start. A folder in a git repo is a repo run. Otherwise the nearest
// folder that has .forge or a git repo as a direct sub-folder is a workspace run.
func (e Env) locate() (place, error) {
	if gitx.IsRepo(e.Cwd) {
		main, err := gitx.MainCheckout(e.Cwd)
		if err != nil {
			return place{}, fmt.Errorf("find the main checkout: %w", err)
		}
		return place{mode: "repo", main: main}, nil
	}
	for dir := e.Cwd; ; dir = filepath.Dir(dir) {
		if isDir(filepath.Join(dir, ".forge")) || len(gitx.WorkspaceRepos(dir)) > 0 {
			return place{mode: "workspace", main: dir}, nil
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return place{}, refusef("not in a git repo or a workspace")
}

// pickExplore returns the explore mode: the flag, then the front matter, then the project config, then auto.
func (e Env) pickExplore(flagValue, fmValue, main string) (string, error) {
	value := firstOf(flagValue, fmValue)
	if value == "" {
		cfg, err := readProjectConfig(main)
		if err != nil {
			return "", err
		}
		value = firstOf(cfg.Explore)
	}
	if value == "" {
		value = "auto"
	}
	if value != "auto" && value != "me" && value != "skip" {
		return "", refusef("explore must be auto, me, or skip, not %q", value)
	}
	return value, nil
}

// pickUntil returns the target end step: the flag, then the front matter, then execute.
func pickUntil(flagValue, fmValue string) (store.Step, error) {
	value := firstOf(flagValue, fmValue)
	if value == "" {
		return store.StepExecute, nil
	}
	step, ok := store.ValidStep(value)
	if !ok {
		return "", refusef("--until must be explore, prove, plan, or execute, not %q", value)
	}
	return step, nil
}

// pickTitle returns the run title: the flag, then the front matter, then the first heading,
// then the first 8 words of the text.
func pickTitle(flagTitle, fmTitle, body string) (string, error) {
	if t := firstOf(flagTitle, fmTitle); t != "" {
		return t, nil
	}
	for _, line := range strings.Split(body, "\n") {
		if h, ok := strings.CutPrefix(strings.TrimSpace(line), "# "); ok && strings.TrimSpace(h) != "" {
			return strings.TrimSpace(h), nil
		}
	}
	words := strings.Fields(body)
	if len(words) == 0 {
		return "", refusef("the request is empty")
	}
	if len(words) > 8 {
		words = words[:8]
	}
	return strings.Join(words, " "), nil
}

// frontMatter returns the key: value lines between the first two --- lines of text.
func frontMatter(text string) map[string]string {
	out := map[string]string{}
	m := frontMatterRe.FindStringSubmatch(text)
	if m == nil {
		return out
	}
	for _, line := range strings.Split(m[1], "\n") {
		if kv := frontKeyRe.FindStringSubmatch(strings.TrimSpace(line)); kv != nil {
			out[kv[1]] = kv[2]
		}
	}
	return out
}

// stripFrontMatter returns text without its front matter.
func stripFrontMatter(text string) string {
	return frontMatterRe.ReplaceAllString(text, "")
}

// splitRepoSpec splits "name@base" into its name and base. The base is "" when there is none.
func splitRepoSpec(spec string) (string, string) {
	name, base, _ := strings.Cut(spec, "@")
	return strings.TrimSpace(name), strings.TrimSpace(base)
}

// setupRepoRun sets the worktree and the one repo entry of a repo run.
// With --here, or with no branch, the run uses the current checkout. Otherwise it makes a worktree of the branch
// with git, and records that worktree in wts.
func (e Env) setupRepoRun(run *store.Run, base string, here bool, wts *[]madeWT) error {
	top, err := gitx.Git(e.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("find the top folder of the repo: %w", err)
	}
	top = strings.TrimSpace(top)
	owned := false
	if run.Branch == "" || here {
		current, err := gitx.CurrentBranch(top)
		if err != nil {
			return fmt.Errorf("read the current branch: %w", err)
		}
		current = strings.TrimSpace(current)
		if run.Branch != "" && run.Branch != current {
			return refusef("--here runs on the current branch %s, not on %s", current, run.Branch)
		}
		run.Worktree, run.Branch = top, current
	} else {
		base = firstOf(base, gitx.DefaultBase(run.Main), "main")
		// CreateRunWorktree gives back the worktree that the branch already has. forge made only a new one.
		_, already := gitx.WorktreeOf(run.Main, run.Branch)
		_, branchErr := gitx.Git(run.Main, "show-ref", "--verify", "--quiet", "refs/heads/"+run.Branch)
		newBranch := branchErr != nil
		wt, err := gitx.CreateRunWorktree(run.Main, run.Branch, base)
		if err != nil {
			return err
		}
		run.Worktree = wt
		owned = !already
		if !already {
			*wts = append(*wts, madeWT{repo: run.Main, path: wt, branch: run.Branch, newBranch: newBranch})
		}
	}
	head, err := gitx.Head(run.Worktree)
	if err != nil {
		return fmt.Errorf("read the base commit: %w", err)
	}
	run.Repos = []store.Repo{{
		Name: filepath.Base(run.Main), Path: run.Main, Worktree: run.Worktree,
		Branch: run.Branch, Base: base, BaseCommit: strings.TrimSpace(head), OwnWorktree: owned,
	}}
	return nil
}

// setupWorkspaceRun makes one worktree for each repo that the start names.
// The worktree of the run is the workspace root. Each worktree that this start makes is recorded in wts.
func (e Env) setupWorkspaceRun(run *store.Run, specs []string, base string, wts *[]madeWT) error {
	available := gitx.WorkspaceRepos(run.Main)
	run.Worktree = run.Main
	for _, spec := range specs {
		name, repoBase := splitRepoSpec(spec)
		if !slices.Contains(available, name) {
			return refusef("%s is not a git repo in %s", name, run.Main)
		}
		repoPath := filepath.Join(run.Main, name)
		wt := filepath.Join(run.Main, "worktrees", run.ID, name)
		b := firstOf(repoBase, base, gitx.DefaultBase(repoPath), "main")
		if err := os.MkdirAll(filepath.Dir(wt), 0o755); err != nil {
			return fmt.Errorf("make the worktrees folder: %w", err)
		}
		_, already := gitx.WorktreeOf(repoPath, run.Branch)
		_, branchErr := gitx.Git(repoPath, "show-ref", "--verify", "--quiet", "refs/heads/"+run.Branch)
		newBranch := branchErr != nil
		if err := gitx.AddRepoWorktree(repoPath, wt, run.Branch, b, true); err != nil {
			return err
		}
		if !already {
			*wts = append(*wts, madeWT{repo: repoPath, path: wt, branch: run.Branch, newBranch: newBranch})
		}
		head, err := gitx.Head(wt)
		if err != nil {
			return fmt.Errorf("read the base commit of %s: %w", name, err)
		}
		run.Repos = append(run.Repos, store.Repo{
			Name: name, Path: repoPath, Worktree: wt, Branch: run.Branch,
			Base: b, BaseCommit: strings.TrimSpace(head), OwnWorktree: !already,
		})
	}
	return nil
}

// checkNoRun refuses a start whose run folder exists already. The message names the branch of that run.
func checkNoRun(main, id string) error {
	dir := filepath.Join(store.RunsDir(main), id)
	if !exists(dir) {
		return nil
	}
	branch := "unknown"
	if r, err := store.LoadRun(dir); err == nil && r.Branch != "" {
		branch = r.Branch
	}
	return refusef("forge run %s exists already, made from branch %q: use forge status, or add a follow-up", id, branch)
}

// stageRefs fetches the references of reqs into a temp folder next to the runs of main, before any run folder
// or worktree exists. On a failure it removes the temp folder. On success the caller removes st.dir.
func (e Env) stageRefs(main, id string, reqs []refReq) (staged, error) {
	dir := filepath.Join(store.RunsDir(main), ".tmp-"+id)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return staged{}, fmt.Errorf("make the temp folder of the references: %w", err)
	}
	added, err := e.fetchRefs(dir, reqs)
	if err != nil {
		_ = os.RemoveAll(dir)
		return staged{}, err
	}
	return staged{dir: dir, added: added}, nil
}

// moveRefs moves the refs folder of a staged fetch into the run folder. Nothing is moved when nothing was fetched.
func moveRefs(stage, runDir string) error {
	if stage == "" {
		return nil
	}
	src := filepath.Join(stage, "refs")
	if !exists(src) {
		return nil
	}
	return os.Rename(src, filepath.Join(runDir, "refs"))
}

// launch makes the run folder, moves in the staged references, writes the extra files, registers the run,
// and starts its driver. The run folder is removed only when this call made it. A failed step after that
// removes the run folder, the registry line, and the worktrees in wts that this start made.
// When nameRefs is set, the request also gets the line that names the new references (a follow-up does this).
func (e Env) launch(run store.Run, request string, files map[string][]byte, noDrive bool, st staged, nameRefs bool, wts []madeWT) (store.Run, bool, error) {
	run.Created = time.Now().Format(time.RFC3339)
	folder := filepath.Join(store.RunsDir(run.Main), run.ID)
	preExisted := exists(folder)
	made, err := store.CreateRun(run, request)
	if err != nil {
		if !preExisted {
			_ = os.RemoveAll(folder)
		}
		return store.Run{}, false, e.rollbackWorktrees(err, wts)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(made.Dir, name), data, 0o644); err != nil {
			return store.Run{}, false, e.undo(made, fmt.Errorf("write %s: %w", name, err), wts)
		}
	}
	if err := moveRefs(st.dir, made.Dir); err != nil {
		return store.Run{}, false, e.undo(made, fmt.Errorf("move the references into the run: %w", err), wts)
	}
	if nameRefs && len(st.added) > 0 {
		if err := os.WriteFile(made.RequestPath(), []byte(request+"\n\n"+newRefLine(st.added)), 0o644); err != nil {
			return store.Run{}, false, e.undo(made, fmt.Errorf("write the request: %w", err), wts)
		}
	}
	if made.Mode == "repo" {
		if err := hideForge(made.Main); err != nil {
			return store.Run{}, false, e.undo(made, err, wts)
		}
	}
	if err := store.Register(made); err != nil {
		return store.Run{}, false, e.undo(made, err, wts)
	}
	if noDrive {
		return made, false, nil
	}
	started, err := e.startDriver(made)
	if err != nil {
		return store.Run{}, false, e.undo(made, err, wts)
	}
	return made, started, nil
}

// hideForge adds the line .forge/ to the exclude file of the repo, so git does not show the run folders.
// The exclude file lives in the common git dir, which every worktree of the repo shares.
// A line that is there already is not added again.
func hideForge(main string) error {
	common, err := gitx.Git(main, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return fmt.Errorf("find the git dir of %s: %w", main, err)
	}
	exclude := filepath.Join(strings.TrimSpace(common), "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		return fmt.Errorf("make the info folder of the git dir: %w", err)
	}
	data, err := os.ReadFile(exclude)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", exclude, err)
	}
	text := string(data)
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == ".forge/" {
			return nil
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := os.WriteFile(exclude, []byte(text+".forge/\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", exclude, err)
	}
	return nil
}

// undo removes the run folder and its registry line after a failed step, and then the worktrees of wts.
func (e Env) undo(run store.Run, cause error, wts []madeWT) error {
	var errs []error
	if err := store.Unregister(run.Dir); err != nil {
		errs = append(errs, err)
	}
	if err := os.RemoveAll(run.Dir); err != nil {
		errs = append(errs, err)
	}
	return e.finishRollback(cause, "The run folder was removed.", wts, errs)
}

// rollbackWorktrees removes the worktrees of wts after a failed start that has no run folder yet.
// With no worktrees it returns the cause unchanged.
func (e Env) rollbackWorktrees(cause error, wts []madeWT) error {
	if len(wts) == 0 {
		return cause
	}
	return e.finishRollback(cause, "", wts, nil)
}

// finishRollback removes the worktrees of wts, last made first, and builds the message.
func (e Env) finishRollback(cause error, folderNote string, wts []madeWT, errs []error) error {
	var stays []string
	removed := 0
	for i := len(wts) - 1; i >= 0; i-- {
		w := wts[i]
		if err := removeMade(w); err != nil {
			errs = append(errs, err)
			stays = append(stays, w.path)
			continue
		}
		removed++
	}
	msg := fmt.Sprintf("%v.", cause)
	if folderNote != "" {
		msg += " " + folderNote
	}
	if removed > 0 {
		msg += " The worktrees and branches that this start made were removed."
	}
	stayText := "none"
	if len(stays) > 0 {
		stayText = strings.Join(stays, ", ")
	}
	msg += " Worktrees that stay: " + stayText + "."
	if len(errs) > 0 {
		msg += " Cleanup also failed: " + errors.Join(errs...).Error()
	}
	return refusef("%s", msg)
}

// removeMade removes one workspace worktree that a start made, and its branch when the start made that too.
func removeMade(w madeWT) error {
	if _, err := gitx.Git(w.repo, "worktree", "remove", w.path); err != nil {
		return fmt.Errorf("remove worktree %s: %w", w.path, err)
	}
	if w.newBranch {
		if _, err := gitx.Git(w.repo, "branch", "-D", w.branch); err != nil {
			return fmt.Errorf("remove branch %s: %w", w.branch, err)
		}
	}
	// The run's worktrees folder goes too, when it is empty. os.Remove never removes a folder with files.
	_ = os.Remove(filepath.Dir(w.path))
	_ = os.Remove(filepath.Dir(filepath.Dir(w.path)))
	return nil
}

// startDriver starts `forge drive` in its own terminal. It does nothing when a driver is alive.
// The bool is true when this call started the driver.
func (e Env) startDriver(run store.Run) (bool, error) {
	if _, alive := store.DriverPID(run); alive {
		return false, nil
	}
	_, _, err := e.Hc.Run(hc.RunOptions{
		Name:     hc.TerminalName(run.ID, 0, "drive", 1),
		Cwd:      run.Worktree,
		Label:    run.ID + "/drive",
		Detached: true,
		Argv:     []string{"/usr/bin/env", "FORGE_NODE=drive", e.Executable, "drive", "--run", run.Dir},
	})
	if err != nil {
		return false, fmt.Errorf("start the driver of %s: %w", run.ID, err)
	}
	return true, nil
}
