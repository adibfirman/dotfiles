// Package store reads and writes the files of a forge run.
// Every other package goes through it, so the file layout lives in one place.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// runFormat is the run.json format this program writes. Old runs have no format field.
const runFormat = 3

// Step names one of the steps of a round. StepDone marks a round that has finished.
type Step string

const (
	// StepExplore gathers the facts and writes SPEC.md.
	StepExplore Step = "explore"
	// StepProve writes the laws and proves them.
	StepProve Step = "prove"
	// StepPlan writes the implementation plan.
	StepPlan Step = "plan"
	// StepExecute writes the code, runs the tests, reviews, and commits.
	StepExecute Step = "execute"
	// StepDone marks a round that has finished all of its steps.
	StepDone Step = "done"
)

// StepOrder lists the four working steps in flow order. It leaves out StepDone.
var StepOrder = []Step{StepExplore, StepProve, StepPlan, StepExecute}

// ValidStep reports whether name is one of the four working steps (explore, prove, plan, execute).
func ValidStep(name string) (Step, bool) {
	for _, s := range StepOrder {
		if string(s) == name {
			return s, true
		}
	}
	return "", false
}

// StepRank returns the order index of step in StepOrder, 4 for StepDone, or -1 for any other value.
func StepRank(s Step) int {
	for i, step := range StepOrder {
		if step == s {
			return i
		}
	}
	if s == StepDone {
		return len(StepOrder)
	}
	return -1
}

// NextStep returns the working step that follows s in StepOrder, or ("", false) when s is StepExecute or unknown.
func NextStep(s Step) (Step, bool) {
	for i, step := range StepOrder {
		if step == s && i+1 < len(StepOrder) {
			return StepOrder[i+1], true
		}
	}
	return "", false
}

// NodeKind names what a node does.
type NodeKind string

const (
	// KindQuestions lists the questions of the EXPLORE step.
	KindQuestions NodeKind = "questions"
	// KindFact finds the answer to one fact question.
	KindFact NodeKind = "fact"
	// KindExplore is the explore node of the EXPLORE step.
	KindExplore NodeKind = "explore"
	// KindSpec writes SPEC.md directly from the request without questions or fact nodes.
	KindSpec NodeKind = "spec"
	// KindModel writes the shared model and its map.
	KindModel NodeKind = "model"
	// KindAudit reads the code and names the parts that the model lacks.
	KindAudit NodeKind = "audit"
	// KindLaws writes the laws.
	KindLaws NodeKind = "laws"
	// KindPBT writes the property-based test (PBT) of one law: a script that tries the law on random inputs.
	KindPBT NodeKind = "pbt"
	// KindProof proves one law.
	KindProof NodeKind = "proof"
	// KindPlan writes the implementation plan.
	KindPlan NodeKind = "plan"
	// KindCode writes the code of one task.
	KindCode NodeKind = "code"
	// KindSetup gets the worktrees ready before the code nodes: it installs the packages or makes the generated code.
	KindSetup NodeKind = "setup"
	// KindTests runs the test command of a repo.
	KindTests NodeKind = "tests"
	// KindChecks runs the lint and the type check of each repo with changes, after the tests.
	KindChecks NodeKind = "checks"
	// KindFix repairs a failed check.
	KindFix NodeKind = "fix"
	// KindReview runs the review of the diff.
	KindReview NodeKind = "review"
	// KindCommit commits the changes of one repo.
	KindCommit NodeKind = "commit"
	// KindPublish pushes the branch of one repo and opens or updates its pull request.
	KindPublish NodeKind = "publish"
	// KindReport writes the report of the round.
	KindReport NodeKind = "report"
)

// NodeStatus is the state of one node.
type NodeStatus string

const (
	// NodeWaiting means the node has not started.
	NodeWaiting NodeStatus = "waiting"
	// NodeRunning means an agent or the program is working on the node.
	NodeRunning NodeStatus = "running"
	// NodeDone means the node passed its checks.
	NodeDone NodeStatus = "done"
	// NodeFailed means the node failed and no try is left to run.
	NodeFailed NodeStatus = "failed"
	// NodeStopped means the round stopped while the node was open.
	NodeStopped NodeStatus = "stopped"
)

// RoundStatus is the state of one round.
type RoundStatus string

const (
	// RoundRunning means the round is still working.
	RoundRunning RoundStatus = "running"
	// RoundDone means the round finished all steps.
	RoundDone RoundStatus = "done"
	// RoundStopped means the round waits for the user.
	RoundStopped RoundStatus = "stopped"
)

// DecisionKind is what the coordinator decided after a failed try.
type DecisionKind string

const (
	// DecisionRetry runs the same task again with a hint.
	DecisionRetry DecisionKind = "retry"
	// DecisionChange runs a new task text.
	DecisionChange DecisionKind = "change"
	// DecisionStop stops the round for the user.
	DecisionStop DecisionKind = "stop"
)

// Repo is one git repo that a run works in.
type Repo struct {
	// Name is the folder name of the repo in the run.
	Name string `json:"name"`
	// Path is the main checkout of the repo.
	Path string `json:"path"`
	// Worktree is the folder where the run changes the repo.
	Worktree string `json:"worktree"`
	// Branch is the branch that the run commits to.
	Branch string `json:"branch"`
	// Base is the branch that the run starts from.
	Base string `json:"base"`
	// BaseCommit is the commit at the start of the run.
	BaseCommit string `json:"baseCommit"`
	// OwnWorktree is true when forge made the worktree for this run. Only then may the setup put back files
	// that it changed. A run from before this field reads false, so its setup never puts files back.
	OwnWorktree bool `json:"ownWorktree,omitempty"`
	// PR is the number of the pull request of the branch, when `forge pr add` recorded one. 0 means none: the
	// pull request of the branch is then found by the name of the branch.
	PR int `json:"pr,omitempty"`
	// FromPR is true when `forge pr add` made this entry for a pull request that existed already. The entry has
	// its own branch, and its name is not a folder of the workspace. `forge remove` deletes its worktree also
	// when the worktree was there before the pull request was added.
	FromPR bool `json:"fromPr,omitempty"`
	// FollowUp is the number of the follow-up branch that the entry is on: 2 for `<branch>-2`. 0 means the first
	// branch of the entry. The publish moves an entry to a follow-up branch when the pull request of its branch
	// is merged.
	FollowUp int `json:"followUp,omitempty"`
	// MovedInRound is the round in which the entry moved to the branch that it is on now. The pull request text
	// of a round before it describes the merged pull request, so a commit node does not read that text. 0 means
	// that the entry never moved.
	MovedInRound int `json:"movedInRound,omitempty"`
}

// Folder returns the folder name of the main checkout of the repo. It is the name of the repo in the config file
// of the workspace. An entry of `forge pr add` has another name than its folder.
func (r Repo) Folder() string {
	if r.Path == "" {
		return r.Name
	}
	return filepath.Base(r.Path)
}

// Run is the record of one request. It is stored in run.json.
type Run struct {
	// Format is the run.json format version.
	Format int `json:"format"`
	// ID is the run id, taken from the branch.
	ID string `json:"id"`
	// Title is the plain sentence that names the run.
	Title string `json:"title"`
	// Branch is the branch of the run.
	Branch string `json:"branch"`
	// Main is the main checkout of the repo, or the root of the workspace.
	Main string `json:"main"`
	// Mode is "repo" or "workspace".
	Mode string `json:"mode"`
	// Worktree is the code folder of the run.
	Worktree string `json:"worktree"`
	// Repos lists the repos that the run changes.
	Repos []Repo `json:"repos"`
	// Explore is "auto", "me", or "skip".
	Explore string `json:"explore"`
	// Until is the target step where round 1 ends as RoundDone. Empty means StepExecute.
	Until Step `json:"until,omitempty"`
	// Space is the herdr-app space of the run.
	Space string `json:"space"`
	// From is the folder of an old run, when this run started from one.
	From string `json:"from"`
	// Created is the time the run started.
	Created string `json:"created"`
	// Dir is the run folder. It is not stored in run.json.
	Dir string `json:"-"`
}

// Followup is a request for more work that arrives during a run.
type Followup struct {
	// ID is the number of the follow-up in the run. It starts at 1.
	ID int `json:"id"`
	// Text is what the follow-up asks for.
	Text string `json:"text"`
	// Start is the start step that the follow-up names: explore or plan. The driver starts the round at plan only
	// when the run allows it, and at explore in every other case. An old line can hold prove, which counts as explore.
	Start string `json:"start"`
	// Source is the label of the old format (qa, pr, or user). No new follow-up sets it.
	Source string `json:"source,omitempty"`
	// Explore is "", "me", or "skip". It sets the explore mode of the new round.
	Explore string `json:"explore,omitempty"`
	// Until is the target step where the follow-up round ends as RoundDone. Empty means StepExecute.
	Until Step `json:"until,omitempty"`
	// Targets names the repo entries that the follow-up may change. Empty means no limit: a run with one repo
	// entry, and a follow-up from before this field.
	Targets []string `json:"targets,omitempty"`
	// At is the time the follow-up was added.
	At string `json:"at,omitempty"`
}

// Decision records one choice that the coordinator made for a node.
type Decision struct {
	// At is the time of the decision.
	At string `json:"at"`
	// Try is the try that failed.
	Try int `json:"try"`
	// Kind is retry, change, or stop.
	Kind DecisionKind `json:"kind"`
	// Reason is why the coordinator chose this.
	Reason string `json:"reason"`
	// Hint is the advice for the next try.
	Hint string `json:"hint"`
}

// Node is one unit of work in a step. It is stored in round.json.
type Node struct {
	// ID is the node name, for example proof-draft-file-keeps-row.
	ID string `json:"id"`
	// Step is the step that the node belongs to.
	Step Step `json:"step"`
	// Kind is what the node does.
	Kind NodeKind `json:"kind"`
	// Title is a plain sentence that people read in the graph.
	Title string `json:"title"`
	// Law is the law slug of a proof node or of a PBT node. A laws node written before Fixes existed keeps its one fix case here.
	Law string `json:"law"`
	// Fixes lists the slugs of the open fix cases of a laws node, in the order they came. No slug is listed twice.
	Fixes []string `json:"fixes,omitempty"`
	// Gap is true for a proof node whose law got no proof and no counterexample. The node is done, and the law has no proof.
	// It is also true for a PBT node that is done with a weak test.
	Gap bool `json:"gap,omitempty"`
	// Unverified counts the unverified results of a proof node in the round. A laws change does not reset it.
	Unverified int `json:"unverified,omitempty"`
	// Weak counts how many times the agent of a PBT node got a weak test back for a repair since the last laws run.
	Weak int `json:"weak,omitempty"`
	// Returns counts how many times the law of a proof node or of a PBT node came back with a counterexample or an untestable result in the round.
	Returns int `json:"returns,omitempty"`
	// Passes counts the passes of an audit node in the round that wrote their findings.
	Passes int `json:"passes,omitempty"`
	// Repairs counts how many times the program asked the fix-conformance node for a repair in the round. For the fix
	// nodes of failing tests and failing checks, it counts the fixes since the round began or the user resumed it.
	Repairs int `json:"repairs,omitempty"`
	// RepoPrint is the fingerprint of the repo files when the program asked the fix-conformance node for a repair.
	// A repair changes only conformance files, which git ignores, so the fingerprint must be the same when it ends.
	RepoPrint string `json:"repoPrint,omitempty"`
	// Task is the plan task id, for example T1.
	Task string `json:"task"`
	// Repo is the repo name that the node works in.
	Repo string `json:"repo"`
	// TextOnly is true for a commit node that runs again only to write the pull request text, after the publish
	// moved its repo to a follow-up branch. Such a run starts an agent also when nothing is left to commit.
	TextOnly bool `json:"textOnly,omitempty"`
	// Deps lists the node ids that must finish first.
	Deps []string `json:"deps"`
	// Status is the state of the node.
	Status NodeStatus `json:"status"`
	// Tries counts the tries of the node.
	Tries int `json:"tries"`
	// LastError is the error of the last failed try.
	LastError string `json:"lastError"`
	// Hint is the advice for the next try.
	Hint string `json:"hint"`
	// Summary is one sentence that the graph shows.
	Summary string `json:"summary"`
	// Terminal is the herdr-app terminal of the node.
	Terminal string `json:"terminal"`
	// Nudged is true when the program sent a reminder to the agent.
	Nudged bool `json:"nudged"`
	// Decisions lists the coordinator decisions for the node.
	Decisions []Decision `json:"decisions"`
	// Started is the time the node started.
	Started string `json:"started"`
	// Ended is the time the node ended.
	Ended string `json:"ended"`
}

// Round is one pass through the steps. It is stored in round.json.
type Round struct {
	// N is the round number. Round 1 starts at EXPLORE.
	N int `json:"n"`
	// Start is the step where the round began.
	Start Step `json:"start"`
	// Until is the target step where the round ends as RoundDone. Empty means StepExecute.
	Until Step `json:"until,omitempty"`
	// Followup is the follow-up that started the round, or nil for round 1.
	Followup *Followup `json:"followup"`
	// Step is the step that runs now.
	Step Step `json:"step"`
	// Status is the state of the round.
	Status RoundStatus `json:"status"`
	// StopReason says why the round stopped.
	StopReason string `json:"stopReason"`
	// Note is the note of the user for the model node and the laws node, from forge resume --note. An approval
	// makes it empty.
	Note string `json:"note,omitempty"`
	// ApprovalDue is true from the end of a laws run until the program compared the laws with the approval of the
	// user. A round from before the approval has it false, so it never stops for an approval by itself.
	ApprovalDue bool `json:"approvalDue,omitempty"`
	// Closed is true when a follow-up closed the stopped round and started the next round.
	Closed bool `json:"closed,omitempty"`
	// Reproved is true when the round proved laws again after a mismatch of the review.
	Reproved bool `json:"reproved"`
	// Reproves counts how many times a mismatch of the review ran the model and the laws again in the round. The
	// limit is review.proveReturns of the loops file. A round from before the count has Reproved and 0 here: it
	// counts as 1 (see MismatchReturns).
	Reproves int `json:"reproves,omitempty"`
	// PlanReturns counts how many times the plan node of a round that started at plan sent the round back to the
	// model and the laws. The limit is plan.proveReturns of the loops file.
	PlanReturns int `json:"planReturns,omitempty"`
	// FixAgain is true from a plain resume after a stop for decisions until the next test run. When that run
	// fails in the same way as before, the fix node for failing tests runs one more time, and the round does not stop.
	FixAgain bool `json:"fixAgain,omitempty"`
	// BaseCommits maps each repo name to its commit at the start of the round.
	BaseCommits map[string]string `json:"baseCommits"`
	// Nodes lists the nodes of the round.
	Nodes []Node `json:"nodes"`
}

// MismatchReturns returns how many times a mismatch of the review ran the model and the laws again in the round.
// A round that was written before the count existed has only the mark Reproved, which counts as one time.
func (r Round) MismatchReturns() int {
	if r.Reproves == 0 && r.Reproved {
		return 1
	}
	return r.Reproves
}

// LogLine is one entry of the log of a round.
type LogLine struct {
	// TS is the time of the entry, in RFC 3339.
	TS string `json:"ts"`
	// Node is the node that wrote the entry.
	Node string `json:"node"`
	// Kind is the kind of entry.
	Kind string `json:"kind"`
	// Text is the message.
	Text string `json:"text"`
}

// Proved is the record of one proved law. It is stored in proved.json.
type Proved struct {
	// Model is the hash of MODEL.bend when the law was proved.
	Model string `json:"model"`
	// Laws is the hash of LAWS.bend when the law was proved.
	Laws string `json:"laws"`
	// Proof is the hash of PROOF.bend when the law was proved.
	Proof string `json:"proof"`
	// Round is the round that proved the law.
	Round int `json:"round"`
}

// Entry is one line of the run registry.
type Entry struct {
	// Format is the run.json format. Old lines have no format, so it is 0.
	Format int `json:"format,omitempty"`
	// ID is the run id. Old lines use Ticket instead.
	ID string `json:"id,omitempty"`
	// Ticket is the old name of the run id, kept so old lines still match.
	Ticket string `json:"ticket,omitempty"`
	// Dir is the run folder. It is the key of the registry.
	Dir string `json:"dir"`
	// Main is the main checkout of the run.
	Main string `json:"main,omitempty"`
	// Worktree is the code folder of the run.
	Worktree string `json:"worktree,omitempty"`
	// Branch is the branch of the run.
	Branch string `json:"branch,omitempty"`
	// Title is the title of the run.
	Title string `json:"title,omitempty"`
	// Created is the time of this registry line.
	Created string `json:"created"`
	// Removed is true when the run was removed from the registry.
	Removed bool `json:"removed,omitempty"`
}

// Slug turns text into lower case words of a-z and 0-9 joined by "-".
// Each group of other characters becomes one "-". A maxWords of 0 keeps every word.
func Slug(text string, maxWords int) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	if maxWords > 0 && len(words) > maxWords {
		words = words[:maxWords]
	}
	return strings.Join(words, "-")
}

// RunID returns the run id. It comes from the branch, or from the title when there is no branch.
func RunID(branch, title string) string {
	if strings.TrimSpace(branch) != "" {
		return Slug(branch, 0)
	}
	return "local-" + Slug(title, 0)
}

// RunsDir returns the folder that holds the runs of a repo or workspace.
func RunsDir(main string) string {
	return filepath.Join(main, ".forge", "runs")
}

// OldRunsDir returns the folder that holds runs of the earlier program. forge never writes there.
func OldRunsDir(main string) string {
	return filepath.Join(main, ".forge", "tickets")
}

// SpecPath returns the path of SPEC.md in the run folder.
func (r Run) SpecPath() string { return filepath.Join(r.Dir, "SPEC.md") }

// RequestPath returns the path of request.md in the run folder.
func (r Run) RequestPath() string { return filepath.Join(r.Dir, "request.md") }

// LawsDir returns the folder that holds the laws.
func (r Run) LawsDir() string { return filepath.Join(r.Dir, "laws") }

// LawDir returns the folder of one law.
func (r Run) LawDir(slug string) string { return filepath.Join(r.Dir, "laws", slug) }

// ProvedPath returns the path of proved.json.
func (r Run) ProvedPath() string { return filepath.Join(r.Dir, "laws", "proved.json") }

// FollowupsPath returns the path of followups.jsonl.
func (r Run) FollowupsPath() string { return filepath.Join(r.Dir, "followups.jsonl") }

// RefsDir returns the references folder of the run: the tickets, pages, and files that forge fetched.
func (r Run) RefsDir() string { return filepath.Join(r.Dir, "refs") }

// LockPath returns the path of the driver lock.
func (r Run) LockPath() string { return filepath.Join(r.Dir, "driver.lock") }

// RoundDir returns the folder of round n, with 3 digits, for example rounds/001.
func (r Run) RoundDir(n int) string {
	return filepath.Join(r.Dir, "rounds", fmt.Sprintf("%03d", n))
}

// RoundPath returns the path of round.json for round n.
func (r Run) RoundPath(n int) string { return filepath.Join(r.RoundDir(n), "round.json") }

// LogPath returns the path of log.jsonl for round n.
func (r Run) LogPath(n int) string { return filepath.Join(r.RoundDir(n), "log.jsonl") }

// TaskPath returns the task file of one try of a node.
func (r Run) TaskPath(n int, node string, try int) string {
	return filepath.Join(r.RoundDir(n), "tasks", fmt.Sprintf("%s-t%d.md", node, try))
}

// OutPath returns the output file of a node, which holds the newest try.
func (r Run) OutPath(n int, node string) string {
	return filepath.Join(r.RoundDir(n), "out", node+".md")
}

// OutTryPath returns the output file of one try of a node.
func (r Run) OutTryPath(n int, node string, try int) string {
	return filepath.Join(r.RoundDir(n), "out", fmt.Sprintf("%s-t%d.md", node, try))
}

// SpawnDir returns the folder that holds the prompt and the settings of each try.
func (r Run) SpawnDir(n int) string { return filepath.Join(r.RoundDir(n), "spawn") }

// PlanPath returns the path of the plan of round n.
func (r Run) PlanPath(n int) string { return filepath.Join(r.RoundDir(n), "plan.impl.md") }

// SetupPath returns the path of the setup output of one repo in round n.
func (r Run) SetupPath(n int, repo string) string {
	return filepath.Join(r.RoundDir(n), "setup", repo+".txt")
}

// TestsPath returns the path of the test output of one repo in round n.
func (r Run) TestsPath(n int, repo string) string {
	return filepath.Join(r.RoundDir(n), "tests", repo+".txt")
}

// ChecksPath returns the path of a file of one check of one repo in round n, for example checks/app-lint.txt for its
// output.
func (r Run) ChecksPath(n int, repo, name string) string {
	return filepath.Join(r.RoundDir(n), "checks", repo+"-"+name+".txt")
}

// PRPath returns the path of the pull request text of round n.
func (r Run) PRPath(n int) string { return filepath.Join(r.RoundDir(n), "PR.md") }

// ReportPath returns the path of the report of round n.
func (r Run) ReportPath(n int) string { return filepath.Join(r.RoundDir(n), "report.md") }

// ExploreDir returns the folder that holds the files of the EXPLORE step.
func (r Run) ExploreDir() string { return filepath.Join(r.Dir, "explore") }

// QuestionsPath returns the questions file of fact round k, for example explore/questions-r1.md.
func (r Run) QuestionsPath(k int) string {
	return filepath.Join(r.ExploreDir(), fmt.Sprintf("questions-r%d.md", k))
}

// FactPath returns the answer file of fact question n in fact round k, for example explore/facts/r1-q2.md.
func (r Run) FactPath(k, n int) string {
	return filepath.Join(r.ExploreDir(), "facts", fmt.Sprintf("r%d-q%d.md", k, n))
}

// AnswersPath returns the path of answers.md. In mode me it holds the choice questions and the answers of the
// user. The chat of the run writes it.
func (r Run) AnswersPath() string { return filepath.Join(r.ExploreDir(), "answers.md") }

// AsksPath returns the path of questions-for-you.md, where the explore node of mode me writes the choice
// questions that the user must answer.
func (r Run) AsksPath() string { return filepath.Join(r.ExploreDir(), "questions-for-you.md") }

// TestsOutPath returns the path of the tests output file of round n, which the tests node writes.
func (r Run) TestsOutPath(round int) string {
	return filepath.Join(r.RoundDir(round), "out", "tests.md")
}

// ChecksOutPath returns the path of the checks output file of round n, which the checks node writes.
func (r Run) ChecksOutPath(round int) string {
	return filepath.Join(r.RoundDir(round), "out", "checks.md")
}

// Node returns the node with the given id, or nil when the round has none.
func (r *Round) Node(id string) *Node {
	for i := range r.Nodes {
		if r.Nodes[i].ID == id {
			return &r.Nodes[i]
		}
	}
	return nil
}

// Upsert replaces the node with the same id, or adds the node when there is none.
func (r *Round) Upsert(n Node) {
	if existing := r.Node(n.ID); existing != nil {
		*existing = n
		return
	}
	r.Nodes = append(r.Nodes, n)
}

// CreateRun makes the run folder, then writes run.json and request.md into it.
// It refuses when the folder already exists, so a run is never overwritten.
func CreateRun(run Run, request string) (Run, error) {
	if run.ID == "" {
		return Run{}, errors.New("store: run id is empty")
	}
	parent := RunsDir(run.Main)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Run{}, fmt.Errorf("store: make runs folder %s: %w", parent, err)
	}
	dir := filepath.Join(parent, run.ID)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return Run{}, fmt.Errorf("store: create run folder %s: %w", dir, err)
	}
	run.Dir = dir
	if run.Format == 0 {
		run.Format = runFormat
	}
	if err := SaveRun(run); err != nil {
		return Run{}, err
	}
	if err := writeFileAtomic(run.RequestPath(), []byte(request)); err != nil {
		return Run{}, fmt.Errorf("store: write request: %w", err)
	}
	return run, nil
}

// LoadRun reads run.json from a run folder.
func LoadRun(dir string) (Run, error) {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return Run{}, fmt.Errorf("store: read run.json in %s: %w", dir, err)
	}
	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		return Run{}, fmt.Errorf("store: parse run.json in %s: %w", dir, err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Run{}, fmt.Errorf("store: resolve %s: %w", dir, err)
	}
	// An absolute Dir keeps every path of the run valid when an agent starts in another folder.
	run.Dir = abs
	return run, nil
}

// SaveRun writes run.json into the run folder.
func SaveRun(run Run) error {
	if run.Dir == "" {
		return errors.New("store: run folder is not set")
	}
	if run.Repos == nil {
		run.Repos = []Repo{}
	}
	return writeJSON(filepath.Join(run.Dir, "run.json"), run)
}

// Rounds returns the round numbers of a run in ascending order.
func Rounds(run Run) ([]int, error) {
	dir := filepath.Join(run.Dir, "rounds")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []int{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: list rounds in %s: %w", dir, err)
	}
	out := []int{}
	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() || n < 1 {
			continue
		}
		out = append(out, n)
	}
	sort.Ints(out)
	return out, nil
}

// LoadRound reads round.json of round n.
func LoadRound(run Run, n int) (Round, error) {
	data, err := os.ReadFile(run.RoundPath(n))
	if err != nil {
		return Round{}, fmt.Errorf("store: read round %d: %w", n, err)
	}
	var r Round
	if err := json.Unmarshal(data, &r); err != nil {
		return Round{}, fmt.Errorf("store: parse round %d: %w", n, err)
	}
	return r, nil
}

// LatestRound returns the round with the highest number. The bool is false when the run has no round.
func LatestRound(run Run) (Round, bool, error) {
	ns, err := Rounds(run)
	if err != nil {
		return Round{}, false, err
	}
	if len(ns) == 0 {
		return Round{}, false, nil
	}
	r, err := LoadRound(run, ns[len(ns)-1])
	if err != nil {
		return Round{}, false, err
	}
	return r, true, nil
}

// SaveRound writes round.json of round r.N. Only the driver calls it.
func SaveRound(run Run, r Round) error {
	if r.N < 1 {
		return fmt.Errorf("store: round number %d is not valid", r.N)
	}
	if r.Nodes == nil {
		r.Nodes = []Node{}
	}
	if r.BaseCommits == nil {
		r.BaseCommits = map[string]string{}
	}
	return writeJSON(run.RoundPath(r.N), r)
}

// AppendLog adds one line to the log of round n. It sets the time when the line has none.
func AppendLog(run Run, n int, line LogLine) error {
	if line.TS == "" {
		line.TS = nowText()
	}
	data, err := json.Marshal(line)
	if err != nil {
		return fmt.Errorf("store: encode log line: %w", err)
	}
	return appendLine(run.LogPath(n), data)
}

// ReadLog returns the lines of the log of round n. Broken lines are skipped.
func ReadLog(run Run, n int) ([]LogLine, error) {
	return readJSONLines[LogLine](run.LogPath(n))
}

// AppendFollowup adds a follow-up to the run and returns it with its new id.
// A lock file next to followups.jsonl holds the count and the append together.
func AppendFollowup(run Run, f Followup) (Followup, error) {
	unlock, err := lockAppend(run.FollowupsPath() + ".lock")
	if err != nil {
		return Followup{}, err
	}
	defer unlock()
	count, err := countLines(run.FollowupsPath())
	if err != nil {
		return Followup{}, err
	}
	f.ID = count + 1
	if f.At == "" {
		f.At = nowText()
	}
	data, err := json.Marshal(f)
	if err != nil {
		return Followup{}, fmt.Errorf("store: encode follow-up: %w", err)
	}
	if err := appendLine(run.FollowupsPath(), data); err != nil {
		return Followup{}, err
	}
	return f, nil
}

// lockAppend takes the flock at path for a short append. It retries for up to 2 seconds
// while another open file holds the lock.
func lockAppend(path string) (func(), error) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		f, busy, err := takeFlock(path)
		if err != nil {
			return nil, fmt.Errorf("store: lock follow-ups: %w", err)
		}
		if !busy {
			return unlockFile(f), nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("store: lock follow-ups: another append holds the lock")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ReadFollowups returns every follow-up of the run. Broken lines are skipped.
func ReadFollowups(run Run) ([]Followup, error) {
	return readJSONLines[Followup](run.FollowupsPath())
}

// PendingFollowups returns the follow-ups that no round has handled yet.
func PendingFollowups(run Run) ([]Followup, error) {
	all, err := ReadFollowups(run)
	if err != nil {
		return nil, err
	}
	ns, err := Rounds(run)
	if err != nil {
		return nil, err
	}
	handled := map[int]bool{}
	for _, n := range ns {
		r, err := LoadRound(run, n)
		if err != nil {
			return nil, err
		}
		if r.Followup != nil {
			handled[r.Followup.ID] = true
		}
	}
	pending := []Followup{}
	for _, f := range all {
		if !handled[f.ID] {
			pending = append(pending, f)
		}
	}
	return pending, nil
}

// LoadProved reads proved.json. A missing file gives an empty map.
func LoadProved(run Run) (map[string]Proved, error) {
	m := map[string]Proved{}
	data, err := os.ReadFile(run.ProvedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read proved.json: %w", err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("store: parse proved.json: %w", err)
	}
	return m, nil
}

// SaveProved writes proved.json.
func SaveProved(run Run, m map[string]Proved) error {
	if m == nil {
		m = map[string]Proved{}
	}
	return writeJSON(run.ProvedPath(), m)
}

// ProofGap is the record of one law that got no proof and no counterexample. It is stored in gaps.json. A later
// round with the same model and the same law keeps the gap, and starts no proof agent for it.
type ProofGap struct {
	// Model is the hash of MODEL.bend when the law became a proof gap.
	Model string `json:"model"`
	// Laws is the hash of LAWS.bend when the law became a proof gap.
	Laws string `json:"laws"`
	// Reason is the one line that says why the proof has no result.
	Reason string `json:"reason"`
	// Round is the round whose proof node made the gap.
	Round int `json:"round"`
}

// GapsPath returns the path of gaps.json: the laws that are a proof gap, with their hashes.
func (r Run) GapsPath() string { return filepath.Join(r.Dir, "laws", "gaps.json") }

// LoadGaps reads gaps.json. A missing file gives an empty map.
func LoadGaps(run Run) (map[string]ProofGap, error) {
	m := map[string]ProofGap{}
	data, err := os.ReadFile(run.GapsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read gaps.json: %w", err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("store: parse gaps.json: %w", err)
	}
	return m, nil
}

// SaveGaps writes gaps.json.
func SaveGaps(run Run, m map[string]ProofGap) error {
	if m == nil {
		m = map[string]ProofGap{}
	}
	return writeJSON(run.GapsPath(), m)
}

// Approved is the record of one law that the user approved. It is stored in approved.json.
type Approved struct {
	// Model is the hash of MODEL.bend when the user approved the law.
	Model string `json:"model"`
	// Laws is the hash of LAWS.bend when the user approved the law.
	Laws string `json:"laws"`
	// WeakPBT is true when the user approved the law with a weak random test.
	WeakPBT bool `json:"weakPbt,omitempty"`
}

// ApprovedPath returns the path of approved.json: the laws that the user approved, with their hashes.
func (r Run) ApprovedPath() string { return filepath.Join(r.Dir, "laws", "approved.json") }

// LoadApproved reads approved.json. A missing file gives an empty map.
func LoadApproved(run Run) (map[string]Approved, error) {
	m := map[string]Approved{}
	data, err := os.ReadFile(run.ApprovedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read approved.json: %w", err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("store: parse approved.json: %w", err)
	}
	return m, nil
}

// SaveApproved writes approved.json.
func SaveApproved(run Run, m map[string]Approved) error {
	if m == nil {
		m = map[string]Approved{}
	}
	return writeJSON(run.ApprovedPath(), m)
}

// Register adds the run to the registry. The registry is an append-only file.
func Register(run Run) error {
	if run.Dir == "" {
		return errors.New("store: run folder is not set")
	}
	path, err := registryPath()
	if err != nil {
		return err
	}
	created := run.Created
	if created == "" {
		created = nowText()
	}
	e := Entry{
		Format:   runFormat,
		ID:       run.ID,
		Dir:      run.Dir,
		Main:     run.Main,
		Worktree: run.Worktree,
		Branch:   run.Branch,
		Title:    run.Title,
		Created:  created,
	}
	return appendJSON(path, e)
}

// Unregister adds a removed line for the run folder dir.
func Unregister(dir string) error {
	path, err := registryPath()
	if err != nil {
		return err
	}
	return appendJSON(path, Entry{Dir: dir, Removed: true, Created: nowText()})
}

// Rename adds a registry line for the run folder dir with the new title. The line copies the last
// line of dir, so the run keeps its place in the list. It refuses a folder that the registry does not list.
func Rename(dir, title string) error {
	entries, err := Entries()
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Dir != dir {
			continue
		}
		path, err := registryPath()
		if err != nil {
			return err
		}
		e.Title = title
		return appendJSON(path, e)
	}
	return fmt.Errorf("store: no listed run at %s", dir)
}

// Entries returns the live runs in the registry, newest first.
// The last line of each folder wins, and a run without run.json is left out.
func Entries() ([]Entry, error) {
	path, err := registryPath()
	if err != nil {
		return nil, err
	}
	lines, err := readJSONLines[Entry](path)
	if err != nil {
		return nil, err
	}
	last := map[string]Entry{}
	for _, e := range lines {
		last[e.Dir] = e
	}
	out := []Entry{}
	for _, e := range last {
		if e.Removed || !isFile(filepath.Join(e.Dir, "run.json")) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		return out[i].Dir < out[j].Dir
	})
	return out, nil
}

// FindRun returns the run that arg names. An empty arg means the run of cwd.
// arg is a run folder or a run id in the registry.
func FindRun(arg, cwd string) (Run, error) {
	if arg != "" {
		return findByArg(arg)
	}
	return findByCwd(cwd)
}

// findByArg looks up a run folder or a registry id.
func findByArg(arg string) (Run, error) {
	if isFile(filepath.Join(arg, "run.json")) {
		return LoadRun(arg)
	}
	entries, err := Entries()
	if err != nil {
		return Run{}, err
	}
	for _, e := range entries {
		if e.ID == arg || e.Ticket == arg {
			return LoadRun(e.Dir)
		}
	}
	return Run{}, fmt.Errorf("store: no run %q", arg)
}

// findByCwd finds the run of the current folder. It checks the nearest runs folder, then the worktrees.
func findByCwd(cwd string) (Run, error) {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return Run{}, fmt.Errorf("store: resolve %s: %w", cwd, err)
	}
	root := findForgeRoot(abs)
	var ids []string
	if root != "" {
		runs, err := listRuns(RunsDir(root))
		if err != nil {
			return Run{}, err
		}
		if len(runs) == 1 {
			return runs[0], nil
		}
		for _, r := range runs {
			ids = append(ids, r.ID)
		}
	}
	run, ok, err := findByWorktree(abs)
	if err != nil {
		return Run{}, err
	}
	if ok {
		return run, nil
	}
	return Run{}, fmt.Errorf("store: no single run for %s; run ids: %s", cwd, idList(ids))
}

// findForgeRoot returns the nearest folder from dir upward that has .forge/runs, or "".
func findForgeRoot(dir string) string {
	for {
		if isDir(filepath.Join(dir, ".forge", "runs")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// listRuns loads every run folder inside runsDir that has a run.json.
func listRuns(runsDir string) ([]Run, error) {
	entries, err := os.ReadDir(runsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Run{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: list runs in %s: %w", runsDir, err)
	}
	out := []Run{}
	for _, e := range entries {
		dir := filepath.Join(runsDir, e.Name())
		if !e.IsDir() || !isFile(filepath.Join(dir, "run.json")) {
			continue
		}
		run, err := LoadRun(dir)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

// findByWorktree returns the newest registered run whose worktree holds dir.
func findByWorktree(dir string) (Run, bool, error) {
	entries, err := Entries()
	if err != nil {
		return Run{}, false, err
	}
	for _, e := range entries {
		if e.Worktree == "" || !within(dir, e.Worktree) {
			continue
		}
		run, err := LoadRun(e.Dir)
		return run, err == nil, err
	}
	return Run{}, false, nil
}

// within reports whether path is root or a folder inside root.
func within(path, root string) bool {
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// idList joins run ids for an error message.
func idList(ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// ErrDriverRunning says that another driver holds the lock of the run.
var ErrDriverRunning = errors.New("store: a driver is running for this run")

// Lock takes the driver lock of the run. It refuses with ErrDriverRunning while another driver holds it.
// The lock is an flock on driver.lock. The kernel drops it when the process dies, so a
// lock file left by a dead process never blocks. The returned function releases the lock
// and keeps the file in place: a removed lock file lets two drivers hold the lock.
func Lock(run Run) (func(), error) {
	path := run.LockPath()
	f, busy, err := takeFlock(path)
	if err != nil {
		return nil, err
	}
	if busy {
		if pid, ok := readLockPID(path); ok {
			return nil, fmt.Errorf("%w: driver %d", ErrDriverRunning, pid)
		}
		return nil, ErrDriverRunning
	}
	release := unlockFile(f)
	if err := f.Truncate(0); err != nil {
		release()
		return nil, fmt.Errorf("store: clear driver lock: %w", err)
	}
	if _, err := f.WriteAt([]byte(fmt.Sprintf("%d\n", os.Getpid())), 0); err != nil {
		release()
		return nil, fmt.Errorf("store: write driver lock: %w", err)
	}
	return release, nil
}

// takeFlock opens path, creating it when it is missing, and takes an exclusive flock without
// waiting. busy is true when another open file holds the flock. On success the caller owns
// the open file and releases it with unlockFile.
func takeFlock(path string) (f *os.File, busy bool, err error) {
	f, err = os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, fmt.Errorf("store: open lock %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("store: lock %s: %w", path, err)
	}
	return f, false, nil
}

// unlockFile returns the release function of a lock file from takeFlock. It drops the flock
// and closes the file. The file stays in place.
func unlockFile(f *os.File) func() {
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
}

// DriverPID returns the pid in the driver lock and true while a driver holds the lock.
// It tries a shared flock on a new file: when that works, no driver holds the lock.
func DriverPID(run Run) (int, bool) {
	path := run.LockPath()
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			pid, _ := readLockPID(path)
			return pid, true
		}
		return 0, false
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return 0, false
}

// readLockPID reads the pid that a lock file names. It returns false for a missing or broken file.
func readLockPID(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	return lockPID(data)
}

// lockPID reads the pid from the content of a lock file. It returns false for broken content.
func lockPID(data []byte) (int, bool) {
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

// registryPath returns the registry file. FORGE_REGISTRY overrides the default.
func registryPath() (string, error) {
	if p := os.Getenv("FORGE_REGISTRY"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("store: find home folder: %w", err)
	}
	return filepath.Join(home, ".local", "state", "forge", "runs.jsonl"), nil
}

// StateDir returns the folder that holds the registry file. forge keeps its other user state there.
func StateDir() (string, error) {
	path, err := registryPath()
	if err != nil {
		return "", err
	}
	return filepath.Dir(path), nil
}

// nowText returns the current time in RFC 3339. Every file uses this time format.
func nowText() string {
	return time.Now().Format(time.RFC3339)
}

// isFile reports whether path exists and is not a folder.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// isDir reports whether path exists and is a folder.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// writeJSON encodes v with 2-space indent, ends it with a newline, and writes it atomically.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode %s: %w", path, err)
	}
	return writeFileAtomic(path, append(data, '\n'))
}

// writeFileAtomic writes data to a temp file in the same folder, then renames it over path.
// A reader never sees half a file.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("store: make folder %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("store: create temp file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	if err := writeAndClose(tmp, data); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("store: set mode of %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("store: rename to %s: %w", path, err)
	}
	return nil
}

// writeAndClose writes data to f and closes it. It reports the first error.
func writeAndClose(f *os.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// appendJSON encodes v as one JSON line and appends it to path.
func appendJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("store: encode line for %s: %w", path, err)
	}
	return appendLine(path, data)
}

// appendLine appends data and a newline to path. It creates the file and its folder when missing.
func appendLine(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("store: make folder for %s: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("store: open %s: %w", path, err)
	}
	_, werr := f.Write(append(data, '\n'))
	cerr := f.Close()
	if werr != nil || cerr != nil {
		return fmt.Errorf("store: append to %s: %w", path, errors.Join(werr, cerr))
	}
	return nil
}

// readJSONLines decodes each non-empty line of path as T. A missing file gives an empty slice.
// Broken lines are skipped, so one bad write does not hide the rest.
func readJSONLines[T any](path string) ([]T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []T{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: read %s: %w", path, err)
	}
	out := []T{}
	for _, raw := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var v T
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// countLines counts the non-empty lines of path. A missing file has 0 lines.
func countLines(path string) (int, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: read %s: %w", path, err)
	}
	n := 0
	for _, raw := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(raw) != "" {
			n++
		}
	}
	return n, nil
}
