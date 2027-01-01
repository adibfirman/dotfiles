package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"forge/internal/gitx"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/view"
)

// cmdStatus prints the status of a run: text by default, JSON with --json.
func cmdStatus(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run", "round"}, []string{"json"})
	if err != nil {
		return err
	}
	pick := 0
	if r := f.get("round"); r != "" {
		n, err := strconv.Atoi(r)
		if err != nil || n < 1 {
			return usagef("--round must be a round number, not %q", r)
		}
		pick = n
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	st, err := statusOf(run, old, pick)
	if err != nil {
		return err
	}
	st.SetLimits(loopLimits(e.Home))
	if f.flag("json") {
		return writeJSON(out, st)
	}
	fmt.Fprint(out, view.Text(st))
	return nil
}

// loopLimits returns the limits of the loops file of the forge home, by key. A file with a fault gives the
// defaults, so that the status still shows.
func loopLimits(home string) map[string]int {
	file, err := rules.ReadLoops(home)
	if err != nil {
		file = rules.DefaultLoops()
	}
	return file.Values()
}

// statusOf returns the status of one round of a run. Pick 0 means the newest round.
func statusOf(run store.Run, old bool, pick int) (view.Status, error) {
	if old {
		return view.BuildOld(run.Dir, pick)
	}
	rounds, err := loadRounds(run)
	if err != nil {
		return view.Status{}, err
	}
	st := view.Build(run, rounds, pick, "")
	notice, err := noticeOf(run, st.Round)
	if err != nil {
		return view.Status{}, err
	}
	st.Notice = notice
	return st, nil
}

// loadRounds reads every round of a run, in order.
func loadRounds(run store.Run) ([]store.Round, error) {
	numbers, err := store.Rounds(run)
	if err != nil {
		return nil, err
	}
	rounds := make([]store.Round, 0, len(numbers))
	for _, n := range numbers {
		r, err := store.LoadRound(run, n)
		if err != nil {
			return nil, err
		}
		rounds = append(rounds, r)
	}
	return rounds, nil
}

// noticeOf returns the text of the newest notice line of round n, or "" when there is none.
func noticeOf(run store.Run, n int) (string, error) {
	if n == 0 {
		return "", nil
	}
	lines, err := store.ReadLog(run, n)
	if err != nil {
		return "", err
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i].Kind == "notice" {
			return lines[i].Text, nil
		}
	}
	return "", nil
}

// runRow is one run as `forge runs --json` prints it. The windows read these names.
type runRow struct {
	ID        string    `json:"id"`
	Ticket    string    `json:"ticket"`
	Title     string    `json:"title"`
	Dir       string    `json:"dir"`
	Main      string    `json:"main"`
	Worktree  string    `json:"worktree"`
	Branch    string    `json:"branch"`
	Created   string    `json:"created"`
	Old       bool      `json:"old"`
	Status    string    `json:"status"`
	Step      string    `json:"step"`
	Round     int       `json:"round"`
	Driver    bool      `json:"driver"`
	NeedsUser bool      `json:"needsUser"`
	Mode      string    `json:"mode"`
	Space     string    `json:"space"`
	Repo      string    `json:"repo"`
	Repos     []repoRow `json:"repos"`
	Chat      string    `json:"chat"`
}

// repoRow is one repo of a run, as `forge runs --json` prints it.
type repoRow struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Worktree string `json:"worktree"`
	Branch   string `json:"branch"`
	Base     string `json:"base"`
	Remote   string `json:"remote"`
	// PR is the number of the pull request that `forge pr add` recorded for the entry. 0 means none.
	PR int `json:"pr,omitempty"`
}

// cmdRuns lists every run on this machine: one line per run, or JSON with --json. With --space it lists only the runs
// of one herdr-app space, and the text has the folder of each run too.
func cmdRuns(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"space"}, []string{"json"})
	if err != nil {
		return err
	}
	space, oneSpace := f.get("space"), len(f.all("space")) > 0
	if oneSpace && space == "" {
		return usagef("--space needs the id of a space")
	}
	var rows []runRow
	if oneSpace {
		rows, err = e.spaceRows(space)
	} else {
		rows, err = allRows()
	}
	if err != nil {
		return err
	}
	if f.flag("json") {
		return writeJSON(out, rows)
	}
	for _, r := range rows {
		if oneSpace {
			fmt.Fprint(out, spaceLine(r))
			continue
		}
		fmt.Fprintf(out, "%s %s %s %s\n", r.ID, r.Status, r.Step, r.Title)
	}
	return nil
}

// allRows returns the row of every run on this machine. A run that cannot be read is left out, so the list of the
// other runs still shows.
func allRows() ([]runRow, error) {
	entries, err := store.Entries()
	if err != nil {
		return nil, err
	}
	rows := make([]runRow, 0, len(entries))
	for _, en := range entries {
		row, err := rowOf(en)
		if err != nil {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// spaceRows returns the rows of the runs of one space, with that space in each row.
func (e Env) spaceRows(space string) ([]runRow, error) {
	all, err := allRows()
	if err != nil {
		return nil, err
	}
	sidebar := e.sidebarSpaces()
	rows := []runRow{}
	for _, r := range all {
		if spaceOf(r.Dir, r.Space, sidebar) == space {
			r.Space = space
			rows = append(rows, r)
		}
	}
	return rows, nil
}

// spaceLine returns the text of one run of a space: its state and its title, then its folder on its own line.
func spaceLine(r runRow) string {
	needs := ""
	if r.NeedsUser {
		needs = ", needs the user"
	}
	return fmt.Sprintf("%s: %s, round %d at %s%s: %s\n  %s\n", r.ID, r.Status, r.Round, r.Step, needs, r.Title, r.Dir)
}

// rowOf returns the row of one registry entry.
func rowOf(en store.Entry) (runRow, error) {
	if view.IsOldRun(en.Dir) {
		row, err := oldRow(en.Dir)
		if err != nil {
			return row, err
		}
		// The registry title wins over the title of the old folder, when it differs from the ticket.
		if en.Title != "" && en.Title != row.Ticket {
			row.Title = en.Title
		}
		row.Chat, err = oldChatFile(en.Dir, row.Ticket)
		return row, err
	}
	run, err := store.LoadRun(en.Dir)
	if err != nil {
		return runRow{}, err
	}
	latest, ok, err := store.LatestRound(run)
	if err != nil {
		return runRow{}, err
	}
	row := runRow{
		ID: run.ID, Ticket: run.ID, Title: run.Title, Dir: run.Dir,
		Main: run.Main, Worktree: run.Worktree, Branch: run.Branch, Created: run.Created,
		Status: "running", Step: string(store.StepExplore),
		Mode: run.Mode, Space: run.Space, Repos: repoRows(run.Repos),
	}
	if ok {
		row.Round = latest.N
		row.Step = string(latest.Step)
		row.Status = string(latest.Status)
	}
	_, row.Driver = store.DriverPID(run)
	row.NeedsUser = needsUser(latest, ok)
	row.Repo = firstRemote(run.Repos)
	row.Chat = filepath.Join(run.Dir, "chat.json")
	return row, nil
}

// needsUser is true when the round is stopped. Every wait for the user is a stopped round: the questions of
// mode me, the approval of the laws, the proof cases, and a failed publish.
func needsUser(latest store.Round, ok bool) bool {
	return ok && latest.Status == store.RoundStopped
}

// repoRows turns the repos of a run into rows, with the owner/name of each origin remote.
func repoRows(repos []store.Repo) []repoRow {
	out := make([]repoRow, 0, len(repos))
	for _, r := range repos {
		out = append(out, repoRow{
			Name: r.Name, Path: r.Path, Worktree: r.Worktree, Branch: r.Branch,
			Base: r.Base, Remote: ownerRepo(r.Path), PR: r.PR,
		})
	}
	return out
}

// firstRemote returns the owner/name of the first repo that has an origin remote, or "".
func firstRemote(repos []store.Repo) string {
	if len(repos) == 0 {
		return ""
	}
	return ownerRepo(repos[0].Path)
}

// ownerRepo returns owner/name of the origin URL of the repo at path, or "" when there is none.
func ownerRepo(path string) string {
	if path == "" {
		return ""
	}
	url, err := gitx.Git(path, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return parseOwnerRepo(url)
}

// parseOwnerRepo reads owner/name from a git URL, such as https://host/owner/name.git or git@host:owner/name.
func parseOwnerRepo(url string) string {
	u := strings.TrimSuffix(strings.TrimSpace(url), "/")
	u = strings.TrimSuffix(u, ".git")
	i := strings.LastIndexAny(u, ":/")
	if i < 0 {
		return ""
	}
	name := u[i+1:]
	rest := u[:i]
	j := strings.LastIndexAny(rest, ":/")
	owner := rest[j+1:]
	if owner == "" || name == "" {
		return ""
	}
	return owner + "/" + name
}

// oldRunFile is the part of an old run.json that the commands read.
type oldRunFile struct {
	Ticket   string    `json:"ticket"`
	Branch   string    `json:"branch"`
	Base     string    `json:"base"`
	Main     string    `json:"main"`
	Worktree string    `json:"worktree"`
	Mode     string    `json:"mode"`
	Space    string    `json:"space"`
	Created  string    `json:"created"`
	Repos    []oldRepo `json:"repos"`
}

// oldRepo is one repo entry of an old run.json.
type oldRepo struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Base     string `json:"base"`
	Worktree string `json:"worktree"`
	Branch   string `json:"branch"`
}

// readOldRun reads the run.json of an old run folder.
func readOldRun(dir string) (oldRunFile, error) {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return oldRunFile{}, fmt.Errorf("read run.json of %s: %w", dir, err)
	}
	var f oldRunFile
	if err := json.Unmarshal(data, &f); err != nil {
		return oldRunFile{}, fmt.Errorf("parse run.json of %s: %w", dir, err)
	}
	return f, nil
}

// oldRepos returns the repos of an old run. A repo run that has no repo list gets one entry: its main checkout.
func oldRepos(f oldRunFile) []store.Repo {
	if len(f.Repos) == 0 && f.Mode != "workspace" {
		return []store.Repo{{
			Name: filepath.Base(f.Main), Path: f.Main, Worktree: f.Worktree,
			Branch: f.Branch, Base: f.Base,
		}}
	}
	out := make([]store.Repo, 0, len(f.Repos))
	for _, r := range f.Repos {
		out = append(out, store.Repo{
			Name: r.Name, Path: r.Path, Worktree: r.Worktree, Branch: r.Branch, Base: r.Base,
		})
	}
	return out
}

// oldRow returns the row of an old run. Its status comes from the old events, and it is done when they cannot be read.
func oldRow(dir string) (runRow, error) {
	f, err := readOldRun(dir)
	if err != nil {
		return runRow{}, err
	}
	mode := f.Mode
	if mode == "" {
		mode = "repo"
	}
	repos := oldRepos(f)
	row := runRow{
		Ticket: f.Ticket, ID: f.Ticket, Dir: dir, Main: f.Main, Worktree: f.Worktree,
		Branch: f.Branch, Created: f.Created, Old: true, Status: "done",
		Mode: mode, Space: f.Space, Repos: repoRows(repos),
	}
	st, err := view.BuildOld(dir, 0)
	if err != nil {
		return row, nil
	}
	row.Title = st.Run.Title
	if st.Run.ID != "" {
		row.ID, row.Ticket = st.Run.ID, st.Run.ID
	}
	row.Round = st.Round
	if st.Status != "" {
		row.Status = st.Status
	}
	row.Step = currentStep(st.Steps)
	row.Repo = firstRemote(repos)
	return row, nil
}

// currentStep returns the newest step that has started, or explore when none has.
func currentStep(steps []view.StepInfo) string {
	step := string(store.StepExplore)
	for _, s := range steps {
		if s.Status != "waiting" {
			step = s.Name
		}
	}
	return step
}
