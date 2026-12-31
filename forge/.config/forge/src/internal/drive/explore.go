package drive

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/refs"
	"forge/internal/store"
	"forge/internal/tasks"
)

// factRound returns the fact round that a round is in: the highest fact round that a fact node of the round has,
// and 1 when it has none. The fact nodes are saved in round.json, so a restart reads the same fact round.
func factRound(r store.Round) int {
	k := 1
	for _, n := range r.Nodes {
		if fk, _, ok := parseFactID(n.ID); ok && fk > k {
			k = fk
		}
	}
	return k
}

// factRoundDone reports whether every fact node of the newest fact round is done. A round with no fact node of
// that fact round is not done.
func factRoundDone(r store.Round) bool {
	prefix := fmt.Sprintf("fact-r%d-", factRound(r))
	found := false
	for _, n := range r.Nodes {
		if !strings.HasPrefix(n.ID, prefix) {
			continue
		}
		found = true
		if n.Status != store.NodeDone {
			return false
		}
	}
	return found
}

// factsDir returns the folder of the fact files.
func factsDir(run store.Run) string {
	return filepath.Join(run.ExploreDir(), "facts")
}

// factID returns the node id of fact question n in fact round k, for example fact-r1-q2.
func factID(k, n int) string {
	return fmt.Sprintf("fact-r%d-q%d", k, n)
}

// parseFactID reads the fact round and the question number from a fact node id.
func parseFactID(id string) (int, int, bool) {
	var k, n int
	if _, err := fmt.Sscanf(id, "fact-r%d-q%d", &k, &n); err != nil {
		return 0, 0, false
	}
	return k, n, true
}

// questionsOf reads and parses the questions file of fact round k. A missing file has no questions.
// A file with a problem is an error, so the caller can say what is wrong with it.
func questionsOf(run store.Run, k int) ([]judge.Question, error) {
	text, err := readOptional(run.QuestionsPath(k))
	if err != nil {
		return nil, err
	}
	qs, problems := judge.ParseQuestions(text)
	if len(problems) > 0 {
		return nil, fmt.Errorf("questions-r%d.md has problems: %s", k, strings.Join(problems, "; "))
	}
	return qs, nil
}

// factQuestions returns the fact questions of a list, in order.
func factQuestions(qs []judge.Question) []judge.Question {
	var out []judge.Question
	for _, q := range qs {
		if q.Kind == "fact" {
			out = append(out, q)
		}
	}
	return out
}

// addFactNodes adds one fact node for each fact question of fact round k that has no node yet.
// Each fact node waits for the questions node. It returns the ids of the fact nodes, in question order.
func addFactNodes(r *store.Round, k int, qs []judge.Question) []string {
	var ids []string
	for _, q := range factQuestions(qs) {
		id := factID(k, q.N)
		ids = append(ids, id)
		if r.Node(id) != nil {
			continue
		}
		n := newNode(id, store.StepExplore, store.KindFact, []string{"questions"})
		n.Title = tasks.Title("fact", "", "", "", q.Text, "")
		r.Upsert(n)
	}
	return ids
}

// addExploreNodes adds the fact nodes of fact round 1, and the explore node that waits for them.
// It runs once the questions node is done. With no fact question, the explore node waits for questions.
func addExploreNodes(run store.Run, r *store.Round) error {
	qs, err := questionsOf(run, 1)
	if err != nil {
		return err
	}
	deps := addFactNodes(r, 1, qs)
	if len(deps) == 0 {
		deps = []string{"questions"}
	}
	r.Upsert(newNode("explore", store.StepExplore, store.KindExplore, deps))
	return nil
}

// checkQuestions checks the questions file of fact round 1. It must exist and parse with no problem.
func checkQuestions(run store.Run) (string, error) {
	if !exists(run.QuestionsPath(1)) {
		return "the questions file is missing: " + run.QuestionsPath(1), nil
	}
	text, err := readOptional(run.QuestionsPath(1))
	if err != nil {
		return "", err
	}
	_, problems := judge.ParseQuestions(text)
	return strings.Join(problems, "; "), nil
}

// checkFact checks the facts file of one fact node. It must have an ANSWER line and a REF line. The program must also read and find each source.
func checkFact(run store.Run, id string) (string, error) {
	k, n, ok := parseFactID(id)
	if !ok {
		return "bad fact node id: " + id, nil
	}
	path := run.FactPath(k, n)
	if !exists(path) {
		return "the facts file is missing: " + path, nil
	}
	text, err := readOptional(path)
	if err != nil {
		return "", err
	}
	_, problems := judge.ParseFact(text)
	sources, bad := judge.FactFileSources(text)
	files, err := newFactFiles(run)
	if err != nil {
		return "", err
	}
	_, missing := files.label(sources)
	if bad = append(bad, missing...); len(bad) > 0 {
		problems = append(problems, factProblemText(bad))
	}
	return strings.Join(problems, "; "), nil
}

// moreFacts handles an explore output with the line MORE: facts. It is accepted while the fact round is below the
// limit of the loops file, and only when the questions file of the next fact round has a fact question. Then the
// fact nodes of the next fact round are added in memory, and the explore node
// waits for them and runs again. The fact round is saved with the nodes in round.json, so one save holds all of it.
// The run of explore again is not a failed try: it carries no error and no hint. A failed close of the terminal
// is logged, and it does not stop this.
func moreFacts(run *store.Run, d *Deps, r *store.Round, id string) error {
	k := factRound(*r)
	if k >= d.loops().Explore.FactRounds {
		return failTry(run, d, r, id, fmt.Sprintf("MORE: facts is not accepted in fact round %d, the spec must be written now", k))
	}
	next := k + 1
	qs, err := questionsOf(*run, next)
	if err != nil {
		return failTry(run, d, r, id, err.Error())
	}
	if len(factQuestions(qs)) == 0 {
		return failTry(run, d, r, id, "MORE: facts needs "+run.QuestionsPath(next)+" with at least one [fact] question")
	}
	ids := addFactNodes(r, next, qs)
	node := r.Node(id)
	node.Deps = ids
	if err := d.Agent.Close(*run, r.N, id, node.Tries+1, node.Terminal); err != nil {
		if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("the terminal did not close before fact round %d: %s", next, err.Error())); err != nil {
			return err
		}
	}
	node.Terminal = ""
	node.LastError = ""
	node.Hint = ""
	node.Status = store.NodeWaiting
	node.Tries++
	node.Nudged = false
	if err := clearOverride(*run, r.N, id); err != nil {
		return err
	}
	if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("fact round %d has %d fact questions", next, len(ids))); err != nil {
		return err
	}
	return logLine(run, d, r.N, id, "notice", node.Title+" runs again")
}

// setAsideMarker is the file in the round folder that says the earlier explore was set aside for this round.
const setAsideMarker = "explore-set-aside"

// setAsideExplore moves the questions files, the facts, and the answers of the earlier explore into
// explore/round-<m>/, before the questions node of round n starts. m is the number of the newest earlier round
// that had a questions node. With none, the folder is explore/earlier. It runs once per round: after the move it
// writes the marker file, and a later start of the questions node in the same round skips the move. Nothing that
// round n wrote can be moved, because the marker is written before the questions agent starts.
func setAsideExplore(run store.Run, n int) error {
	roundDir := run.RoundDir(n)
	marker := filepath.Join(roundDir, setAsideMarker)
	if exists(marker) {
		return nil
	}
	m, err := newestQuestionsRound(run, n)
	if err != nil {
		return err
	}
	dst := filepath.Join(run.ExploreDir(), "earlier")
	if m > 0 {
		dst = filepath.Join(run.ExploreDir(), fmt.Sprintf("round-%d", m))
	}
	questions, err := filepath.Glob(filepath.Join(run.ExploreDir(), "questions-r*.md"))
	if err != nil {
		return fmt.Errorf("list the questions files: %w", err)
	}
	made := false
	for _, src := range append(questions, factsDir(run), run.AnswersPath(), run.AsksPath()) {
		if !exists(src) {
			continue
		}
		if !made {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return fmt.Errorf("create %s: %w", dst, err)
			}
			made = true
		}
		if err := os.Rename(src, filepath.Join(dst, filepath.Base(src))); err != nil {
			return fmt.Errorf("move %s aside: %w", src, err)
		}
	}
	if err := os.MkdirAll(roundDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", roundDir, err)
	}
	return writeText(marker, "")
}

// newestQuestionsRound returns the number of the newest round before round n that had a questions node,
// or 0 when there is none. It reads the round.json files of the earlier rounds.
func newestQuestionsRound(run store.Run, n int) (int, error) {
	for m := n - 1; m >= 1; m-- {
		if !exists(run.RoundPath(m)) {
			continue
		}
		r, err := store.LoadRound(run, m)
		if err != nil {
			return 0, err
		}
		for _, node := range r.Nodes {
			if node.Kind == store.KindQuestions {
				return m, nil
			}
		}
	}
	return 0, nil
}

// buildQuestions builds the task of the questions node. old tells how to read the old notes of the vault. It is
// nil when the vault is off.
func buildQuestions(run store.Run, r store.Round, node store.Node, old *tasks.OldNotes) (string, error) {
	var folders []string
	if run.Mode == "workspace" {
		folders = gitx.WorkspaceRepos(run.Main)
	}
	closed, err := afterClosed(run, r)
	if err != nil {
		return "", err
	}
	return tasks.Questions(tasks.QuestionsInput{
		Mode:          exploreMode(run, r),
		RequestPath:   run.RequestPath(),
		Worktree:      run.Worktree,
		Repos:         repoRefs(run),
		Workspace:     run.Mode == "workspace",
		Root:          run.Main,
		RepoFolders:   folders,
		QuestionsPath: run.QuestionsPath(1),
		Followup:      followupText(r),
		AfterClosed:   closed,
		OldSpecPath:   oldSpecPath(run),
		OutputPath:    run.OutPath(r.N, node.ID),
		OldNotes:      old,
	}), nil
}

// afterClosed returns the number of the closed round that round r follows, or 0 when round r does not follow one.
func afterClosed(run store.Run, r store.Round) (int, error) {
	if r.N < 2 {
		return 0, nil
	}
	prev, err := store.LoadRound(run, r.N-1)
	if err != nil {
		return 0, err
	}
	if prev.Closed {
		return prev.N, nil
	}
	return 0, nil
}

// buildFact builds the task of one fact node. The fact round and the question number come from the node id.
func buildFact(run store.Run, r store.Round, node store.Node) (string, error) {
	k, n, ok := parseFactID(node.ID)
	if !ok {
		return "", fmt.Errorf("fact node %s has a bad id", node.ID)
	}
	qs, err := questionsOf(run, k)
	if err != nil {
		return "", err
	}
	text := ""
	for _, q := range factQuestions(qs) {
		if q.N == n {
			text = q.Text
		}
	}
	if text == "" {
		return "", fmt.Errorf("fact node %s has no fact question Q%d", node.ID, n)
	}
	return tasks.Fact(tasks.FactInput{
		Number:      n,
		Question:    text,
		FactPath:    run.FactPath(k, n),
		RequestPath: run.RequestPath(),
		Worktree:    run.Worktree,
		Repos:       repoRefs(run),
		OutputPath:  run.OutPath(r.N, node.ID),
	}), nil
}

// buildExplore builds the explore task. It names the questions of every fact round so far, and the fact files.
// factRounds is the limit of the fact rounds: the task of the last fact round says that the spec must be written.
// vaultNote asks for the vault note of the spec, and old tells how to read the old notes of the vault. Both are
// nil when the vault is off.
func buildExplore(run store.Run, r store.Round, node store.Node, factRounds int, vaultNote *tasks.VaultRef, old *tasks.OldNotes) (string, error) {
	k := factRound(r)
	var folders []string
	if run.Mode == "workspace" {
		folders = gitx.WorkspaceRepos(run.Main)
	}
	closed, err := afterClosed(run, r)
	if err != nil {
		return "", err
	}
	repairs, err := factRepairs(run)
	if err != nil {
		return "", err
	}
	in := tasks.ExploreInput{
		FactProblems:      repairs,
		Mode:              exploreMode(run, r),
		RequestPath:       run.RequestPath(),
		SpecPath:          run.SpecPath(),
		OutputPath:        run.OutPath(r.N, node.ID),
		Worktree:          run.Worktree,
		Repos:             repoRefs(run),
		OldSpecPath:       oldSpecPath(run),
		Followup:          followupText(r),
		AfterClosed:       closed,
		Workspace:         run.Mode == "workspace",
		Root:              run.Main,
		RepoFolders:       folders,
		FactsDir:          factsDir(run),
		AnswersPath:       run.AnswersPath(),
		AsksPath:          run.AsksPath(),
		FactRound:         k,
		LastRound:         k >= factRounds,
		NextQuestionsPath: run.QuestionsPath(k + 1),
		Vault:             vaultNote,
		OldNotes:          old,
	}
	for j := 1; j <= k; j++ {
		qs, err := questionsOf(run, j)
		if err != nil {
			return "", err
		}
		in.QuestionsPaths = append(in.QuestionsPaths, run.QuestionsPath(j))
		for _, q := range factQuestions(qs) {
			in.FactFiles = append(in.FactFiles, run.FactPath(j, q.N))
		}
	}
	return tasks.Explore(in), nil
}

// buildSpec builds the direct spec-writer task for --explore skip. vaultNote asks for the vault note of the spec.
// It is nil when the vault is off.
func buildSpec(run store.Run, r store.Round, node store.Node, vaultNote *tasks.VaultRef) (string, error) {
	var folders []string
	if run.Mode == "workspace" {
		folders = gitx.WorkspaceRepos(run.Main)
	}
	closed, err := afterClosed(run, r)
	if err != nil {
		return "", err
	}
	repairs, err := factRepairs(run)
	if err != nil {
		return "", err
	}
	refsIndex, _ := refs.IndexPath(run.Dir)
	return tasks.Spec(tasks.SpecInput{
		FactProblems:  repairs,
		RequestPath:   run.RequestPath(),
		SpecPath:      run.SpecPath(),
		OutputPath:    run.OutPath(r.N, node.ID),
		Worktree:      run.Worktree,
		Repos:         repoRefs(run),
		RefsIndexPath: refsIndex,
		OldSpecPath:   oldSpecPath(run),
		Followup:      followupText(r),
		AfterClosed:   closed,
		Workspace:     run.Mode == "workspace",
		Root:          run.Main,
		RepoFolders:   folders,
		Vault:         vaultNote,
	}), nil
}
