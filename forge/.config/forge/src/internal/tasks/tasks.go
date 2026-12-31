// Package tasks writes the task text of each node of a forge run.
// Every function here is pure: it builds text from its input and touches no file.
// Each task names its paths in full, because an agent has no other context.
package tasks

import (
	"fmt"
	"strings"

	"forge/internal/judge"
)

// testTailLines is how many lines of a failed test run a fix task shows.
const testTailLines = 60

// checkLinesLimit is how many new lines of one failed check a fix task shows.
const checkLinesLimit = 80

// commitSubjectLimit is how many recent commit subjects a commit task shows.
const commitSubjectLimit = 10

// endRule tells an agent how the last lines of its output file must look.
const endRule = "End your output file with the line `SUMMARY: <one sentence>`, then the line `STATUS: done`, or `STATUS: failed: <short reason>`."

// Earlier is one failed try of a node, with its error and the hint that followed it.
type Earlier struct {
	Try   int
	Error string
	Hint  string
}

// Retry is the context of a new try: the error of the last try, the hint, and the earlier tries.
type Retry struct {
	Try     int
	Error   string
	Hint    string
	Earlier []Earlier
	// Screen is the last lines of the agent screen of the last try, when the program saved it.
	Screen string
}

// FollowupText is the text of a follow-up, and the repos that it may change. No target means no limit.
type FollowupText struct {
	Text    string
	Targets []string
}

// VaultRef asks a spec task for the section "Vault note" of the spec. A nil VaultRef means that the vault is off.
type VaultRef struct {
	// Folders lists the folders that exist in the vault, for example __WORK__/payment.
	Folders []string
	// Unknown is true when the program could not read the folders of the vault.
	Unknown bool
}

// OldNotes tells a task how to read the old notes of the decision vault. A nil OldNotes means that the task reads
// none: the vault is off.
type OldNotes struct {
	// Machine is the hc machine that holds the vault, and Dir is the vault folder there.
	Machine string
	Dir     string
	// Notes lists the notes that exist in the vault, for example __WORK__/payment/2026-12-29-pay-once.md.
	Notes []string
	// Unknown is true when the program could not read the notes of the vault.
	Unknown bool
}

// RepoRef names one repo of a run with its main checkout and its worktree. Branch and PR tell two entries of one
// repo apart: an entry of the run, and an entry of a pull request that the user added. PR is 0 when the entry has
// no number.
type RepoRef struct {
	Name     string
	Path     string
	Worktree string
	Branch   string
	PR       int
}

// branchNote names the branch of a repo entry, and its pull request when it has a number. It is "" for an entry
// with no branch.
func branchNote(r RepoRef) string {
	switch {
	case r.Branch == "":
		return ""
	case r.PR > 0:
		return fmt.Sprintf(", branch %s, pull request #%d", r.Branch, r.PR)
	}
	return ", branch " + r.Branch
}

// RepoCmd is a repo with the package manager command of its worktree.
// An empty PackageManager means the repo has no package.json.
type RepoCmd struct {
	RepoRef
	PackageManager string
}

// ReviewRepo is a repo under review, with its uncommitted changed files.
// ConformTests lists the conformance tests of the repo. Git ignores them, so they are not in ChangedFiles.
type ReviewRepo struct {
	RepoRef
	ChangedFiles []string
	ConformTests []string
}

// TestResult is the outcome of the test run of a round.
// Status is "passed", "failed", or "not run". Reason explains a run that did not happen.
type TestResult struct {
	Status      string
	Reason      string
	OutputPaths []string
}

// ExploreInput holds what the explore task needs.
type ExploreInput struct {
	Mode        string // "auto" or "me"
	RequestPath string
	SpecPath    string
	OutputPath  string
	Worktree    string
	Repos       []RepoRef
	OldSpecPath string // empty when the run has no earlier spec
	Followup    *FollowupText
	AfterClosed int // the number of the stopped round that this round follows and closed, 0 when none
	Workspace   bool
	Root        string   // the workspace root, used in a workspace
	RepoFolders []string // repo folder names of the workspace, used in a workspace

	// FactProblems lists the facts of the spec whose sources the program cannot read or find.
	FactProblems []string

	// Vault asks for the section "Vault note" of the spec. It is nil when the vault is off.
	Vault *VaultRef
	// OldNotes tells how to read the old notes of the decision vault. It is nil when the vault is off.
	OldNotes *OldNotes

	// The fields below are used by the fact flow. When QuestionsPaths is empty, the task is the
	// explore task of the run with no fact nodes, and the text does not change.
	QuestionsPaths    []string // the questions files to read, round 1 first
	FactsDir          string   // the folder of the fact files
	FactFiles         []string // the fact files that the fact nodes wrote
	AnswersPath       string   // the answers file of mode me: the questions and the answers of the user
	AsksPath          string   // the file where mode me writes the choice questions for the user
	FactRound         int      // the fact round that the explore node follows
	LastRound         bool     // true when no more fact round is allowed
	NextQuestionsPath string   // the questions file of the next fact round, when LastRound is false
}

// QuestionsInput holds what the questions task needs.
type QuestionsInput struct {
	Mode          string // "auto" or "me"
	RequestPath   string
	RefsIndexPath string // the references index, empty when the run has none
	Worktree      string
	Repos         []RepoRef
	Workspace     bool
	Root          string   // the workspace root, used in a workspace
	RepoFolders   []string // repo folder names of the workspace, used in a workspace
	QuestionsPath string   // the questions file to write
	Followup      *FollowupText
	AfterClosed   int    // the number of the stopped round that this round follows and closed, 0 when none
	OldSpecPath   string // empty when the run has no earlier spec
	OutputPath    string

	// OldNotes tells how to read the old notes of the decision vault. It is nil when the vault is off.
	OldNotes *OldNotes
}

// FactInput holds what one fact task needs. Question is the full text of the question.
type FactInput struct {
	Number        int
	Question      string
	FactPath      string // the facts file to write
	RequestPath   string
	RefsIndexPath string // the references index, empty when the run has none
	Worktree      string
	Repos         []RepoRef
	OutputPath    string
}

// LawFix is a counterexample or an untestable law. It waits for the choice of the user, and the laws task shows it.
type LawFix struct {
	Slug    string
	Kind    string // "counterexample" or "untestable"
	UseCase string
}

// LawsInput holds what the laws task needs.
type LawsInput struct {
	SpecPath      string
	LawsDir       string
	Files         []string
	OutputPath    string
	ExistingSlugs []string
	Mismatch      string   // the mismatch text of the review, when the laws node starts from a review
	Fixes         []LawFix // the open fix cases, in the order they came
	Followup      *FollowupText
	Note          string // the note of the user from forge resume --note
	// OutsideFacts and UnknownFacts list the facts that the code of the run cannot show. Each one needs a line.
	OutsideFacts []string
	UnknownFacts []string
}

// ModelInput holds what the model task needs.
type ModelInput struct {
	SpecPath     string
	LawsDir      string
	ModelPath    string
	MapPath      string
	OutputPath   string
	CodeFolders  []string // the worktrees of the repos of the run
	ChangedRules []string // the rules that are new or changed in this round; empty when every rule is new
	Mismatch     string   // the mismatch text of the review, when the model node starts from a review
	Fixes        []LawFix // the open fix cases of the laws node, in the order they came
	Followup     *FollowupText
	Note         string // the note of the user from forge resume --note
	// AuditFindings lists the open findings of the last audit, each as "kind | name | path:line | value".
	AuditFindings []string
}

// AuditInput holds what the audit task needs.
type AuditInput struct {
	SpecPath    string
	ModelPath   string
	MapPath     string
	OutputPath  string
	CodeFolders []string // the worktrees of the repos of the run
	Earlier     []string // the findings of the audit before this one
	Pass        int      // the number of this audit pass in the round, from 1
	Limit       int      // the limit of audit passes, from the loops file
	OwnFacts    []string // the ids of the facts with the label own, which the audit can raise
}

// ProofInput holds what the proof task of one law needs.
type ProofInput struct {
	Slug         string
	LawTitle     string
	LawDir       string
	ModelPath    string
	Files        []string
	CheckCommand string
}

// PBTInput holds what the task of the random test (PBT) of one law needs.
type PBTInput struct {
	Slug       string
	LawTitle   string
	LawDir     string
	ModelPath  string
	SpecPath   string
	OutputPath string
	Defs       []string // the defs that keep the law: the program breaks them to check the test
	Runs       int      // how many random inputs the test must try
	MinHits    int      // how many of them must reach the condition of the law
	Note       string   // the note of the user, or ""
}

// PlanInput holds what the plan task needs.
type PlanInput struct {
	SpecPath     string
	LawsPath     string
	PlanPath     string
	OutputPath   string
	Workspace    bool
	Root         string   // the workspace root, used in a workspace
	RepoFolders  []string // repo folder names that a task can name, used in a workspace
	Repos        []RepoCmd
	Followup     *FollowupText
	LastPlanPath string     // the plan of the earlier round, used in a follow-up round
	Gaps         []string   // the slugs of the laws that are a proof gap
	Tables       []TableRef // the conformance tables that the program built from the model
	NoTable      []string   // the operations of the model with no table, each as "def: reason"
}

// TableRef is one conformance table of the run, as the plan task names it.
type TableRef struct {
	Def    string // the def of the model
	Source string // the place in the code, or the rule, that the def comes from
	Path   string // the table file in the run folder
	Rows   int
}

// CodeInput holds what the code task of one plan task needs.
type CodeInput struct {
	TaskID         string
	TaskTitle      string
	TaskBody       string
	Repo           RepoRef
	PackageManager string
	SpecPath       string
	LawsPath       string
	PlanPath       string
	OutputPath     string
	// Parallel is true when other tasks of the plan run at the same time in this worktree.
	Parallel bool
}

// ConformRepair is one conformance test whose own code is wrong, as the fix node for failing tests named it.
type ConformRepair struct {
	Repo  string `json:"repo"`
	Test  string `json:"test"`  // the path of the test file in the repo, as the plan names it
	Cause string `json:"cause"` // the cause that the fix node for failing tests gave
}

// FailedCheck is one check with new errors: the lint or the type check of one repo.
type FailedCheck struct {
	Repo       string
	Name       string // "lint" or "type check"
	Command    string
	NewLines   string // the lines of the output that are new
	NewPath    string // the file with all new lines
	OutputPath string // the file with the whole output
}

// RiskFix is one risk of the review that the user wants fixed.
type RiskFix struct {
	Path  string // <path>:<line>
	What  string
	Steps string
}

// FixInput holds what a fix task needs. Kind is "tests", "checks", "review", "counterexample", "risks", or
// "conformance".
type FixInput struct {
	Kind           string
	Checks         []FailedCheck // for the kind "checks"
	Risks          []RiskFix     // for the kind "risks"
	TestOutputPath string
	TestOutput     string // the full test output; the task shows its last lines
	MustFix        string // the ## Must fix text of the review
	Law            string
	UseCase        string
	Conformance    []ConformRepair // the conformance tests to repair, for the kind "conformance"
	TablesDir      string          // the folder of the tables in the run folder, for the kind "conformance"
	Repos          []RepoCmd
	SpecPath       string
	PlanPath       string
	OutputPath     string
}

// ReviewInput holds what the review task needs.
type ReviewInput struct {
	Repos      []ReviewRepo
	SpecPath   string
	LawsPath   string
	OutputPath string
	Tests      TestResult
	Checks     []string // one line for each lint and type check of the program
	LastRisks  []string // the risks of the last review of the round
	Gaps       []string // the slugs of the laws that are a proof gap
	// ConformGaps lists the operations with a table and with no conformance test.
	ConformGaps []ConformGap
}

// ConformGap is one operation of the model that has a table and no conformance test: the plan says why no test
// can reach its code with no change of the repo.
type ConformGap struct {
	Def       string
	Repo      string
	Reason    string
	TablePath string // the table file in the run folder
}

// CommitInput holds what the commit task of one repo needs.
type CommitInput struct {
	Repo           RepoRef
	Branch         string
	BaseCommit     string
	ChangedFiles   []string
	RecentSubjects []string // newest first, as git log prints them
	TestLine       string
	CheckLines     []string // one line for each lint and type check of the repo
	AcceptedRisks  []string // the accepted risks of SPEC.md
	KnownRisks     []string // the accepted risks that the review found in the code, with their place
	PRPath         string
	// RunBaseCommit is the commit of the repo at the start of the run. The pull request holds every commit after it.
	RunBaseCommit string
	// EarlierPRPath is the pull request text of the newest earlier round for this repo, empty when there is none.
	EarlierPRPath string
	// TextOnly is true when the node runs again only for the pull request text: the program moved the commits of
	// the repo to a follow-up branch, and that branch gets a new pull request.
	TextOnly   bool
	OutputPath string
}

// WithRetry adds the section about earlier tries to a task text.
// A nil Retry gives the task as it is, which is the first try.
func WithRetry(task string, r *Retry) string {
	if r == nil {
		return task
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(task, "\n"))
	b.WriteString("\n\n## Earlier tries\n")
	fmt.Fprintf(&b, "This is try %d. Read this section first. Do not repeat what failed.\n", r.Try)
	for _, e := range r.Earlier {
		fmt.Fprintf(&b, "- Try %d failed with: %s. Hint then: %s.\n", e.Try, e.Error, e.Hint)
	}
	fmt.Fprintf(&b, "## The last error\n%s\n", r.Error)
	if r.Screen != "" {
		fmt.Fprintf(&b, "## The last lines of the screen of the last try\n%s\n", r.Screen)
	}
	fmt.Fprintf(&b, "## Hint for this try\n%s\n", r.Hint)
	return b.String()
}

// Explore writes the task text of the explore node.
func Explore(in ExploreInput) string {
	var b strings.Builder
	b.WriteString("# Task: explore the request\n\n")
	fmt.Fprintf(&b, "Mode: %s\n", in.Mode)
	b.WriteString(exploreMode(in.Mode))
	fmt.Fprintf(&b, "\nRequest file: %s\n", in.RequestPath)
	fmt.Fprintf(&b, "Working folder (the worktree): %s\n", in.Worktree)
	fmt.Fprintf(&b, "Spec to write: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("Repos of this run:\n")
	repoLines(&b, in.Repos)
	if in.Workspace {
		workspaceBlock(&b, in.Root, in.RepoFolders)
	}
	if in.OldSpecPath != "" {
		fmt.Fprintf(&b, "\nEarlier spec from an old run, input only. Check each part against the code. Do not copy it blind: %s\n", in.OldSpecPath)
	}
	if in.Followup != nil {
		writeFollowup(&b, in.Followup)
		b.WriteString("The program already added this note under `## Follow-ups` in the spec. Read the notes there first.\n")
	}
	writeAfterClosed(&b, in.AfterClosed)
	writeFactRepairs(&b, in.FactProblems)
	if len(in.QuestionsPaths) > 0 {
		exploreFacts(&b, in)
	}
	writeOldNotes(&b, in.OldNotes)
	writeVault(&b, in.Vault)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Audit writes the task text of the audit node.
func Audit(in AuditInput) string {
	var b strings.Builder
	b.WriteString("# Task: audit the model against the code\n\n")
	fmt.Fprintf(&b, "Spec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Model to read: %s\n", in.ModelPath)
	fmt.Fprintf(&b, "Map to read: %s\n", in.MapPath)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("Code folders, read only:\n")
	bullets(&b, in.CodeFolders)
	fmt.Fprintf(&b, "\nThis is audit pass %d of %d in this round.\n", in.Pass, in.Limit)
	b.WriteString("\nYour output file has the section `## Findings`. Each line has this form:\n")
	b.WriteString("- <kind> | <name> | <path:line of the code> | <value of the model, or none>\n")
	b.WriteString("The kind is copy, writer, reader, state, or other. With no finding, write the one line `- none`.\n")
	if len(in.OwnFacts) > 0 {
		fmt.Fprintf(&b, "\n## Facts with the label own\n%s\n", strings.Join(in.OwnFacts, ", "))
		b.WriteString("Read each of these facts in the spec. Your output file also has the section `## Raised facts`: one line `- F<n> | <why>` for each fact that the code of the run alone cannot show, or the one line `- none`.\n")
	}
	if len(in.Earlier) > 0 {
		b.WriteString("\n## Findings of the audit before this one\n")
		bullets(&b, in.Earlier)
		b.WriteString("The model agent ran after these findings. Check each one again. A finding is closed when the model has it, or when `## Left out` of the map names it with a reason that holds. Write a finding that is still open again.\n")
	}
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Model writes the task text of the model node.
func Model(in ModelInput) string {
	var b strings.Builder
	b.WriteString("# Task: write the model\n\n")
	fmt.Fprintf(&b, "Spec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Laws folder: %s\n", in.LawsDir)
	fmt.Fprintf(&b, "Model to write: %s\n", in.ModelPath)
	fmt.Fprintf(&b, "Map to write: %s\n", in.MapPath)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("Code folders, read only:\n")
	bullets(&b, in.CodeFolders)
	b.WriteString("\nThe map has exactly these 3 sections. Each line has this form:\n")
	b.WriteString("## Defs\n- <def name> | <path:line of the code, or R<n>, or model>\n")
	b.WriteString("## States\n- <Type.Constructor> | <path:line of the code, or R<n>>\n")
	b.WriteString("## Left out\n- <name> | <path:line of the code, or R<n>> | <reason>\n")
	if len(in.ChangedRules) > 0 {
		fmt.Fprintf(&b, "\n## Rules that are new or changed in this round\n%s\n", strings.Join(in.ChangedRules, ", "))
		b.WriteString("Read the code of each of these rules again. A rule about logic or state must have its operation and its state in the model. When you leave a part out, name it under `## Left out` of the map with the reason. Keep the rest of the model as it is.\n")
	}
	if in.Mismatch != "" {
		fmt.Fprintf(&b, "\n## Mismatch from the review\n%s\n", in.Mismatch)
		b.WriteString("Change the model only when the mismatch shows that the model differs from the code or from the spec. Else keep the model as it is, and say so under `## Changes`.\n")
	}
	if len(in.Fixes) > 0 {
		b.WriteString("\n## Fix cases\n")
		for _, f := range in.Fixes {
			fmt.Fprintf(&b, "\nLaw: %s\nResult: %s\nUse case: %s\n", f.Slug, f.Kind, f.UseCase)
		}
		b.WriteString("\nThe laws node handles the law and the rule of each case after you. Change the model only when a use case shows that the model differs from the code or from the spec. Else keep the model as it is, and say so under `## Changes`.\n")
	}
	if len(in.AuditFindings) > 0 {
		b.WriteString("\n## Findings of the audit\n")
		bullets(&b, in.AuditFindings)
		b.WriteString("Each line is `kind | name | path:line | value of the model`. Read the code at each place. A finding of the kind copy, writer, or reader of a value that the model has must go into the model: add the state, the event, or the operation. A finding of the kind state or other goes into the model, or under `## Left out` of the map with the reason. Say what you did with each finding under `## Changes`.\n")
	}
	if in.Followup != nil {
		writeFollowup(&b, in.Followup)
		b.WriteString("Change the model only for the rules that the follow-up touches.\n")
	}
	if in.Note != "" {
		fmt.Fprintf(&b, "\n## Note from the user\n%s\n", in.Note)
		b.WriteString("The user read the proposed laws and wrote this note. Change the model only when the note asks for a change of the model, or shows that the model differs from the code or from the spec. Else keep the model as it is, and say so under `## Changes`.\n")
	}
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Laws writes the task text of the laws node.
func Laws(in LawsInput) string {
	var b strings.Builder
	b.WriteString("# Task: write the laws\n\n")
	fmt.Fprintf(&b, "Spec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Laws folder: %s\n", in.LawsDir)
	fmt.Fprintf(&b, "Shared model, fixed: %s/MODEL.bend\n", in.LawsDir)
	fmt.Fprintf(&b, "Map of the model: %s/model.md\n", in.LawsDir)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("Files to write:\n")
	bullets(&b, in.Files)
	fmt.Fprintf(&b, "\nExisting law slugs (never delete one of these): %s\n", joinOrNone(in.ExistingSlugs))
	if len(in.OutsideFacts) > 0 || len(in.UnknownFacts) > 0 {
		b.WriteString("\n## Facts that need a line\nThe code of the run cannot show these facts of the spec. Each one needs a line in `laws/laws.md`, as your role file says.\n")
		if len(in.OutsideFacts) > 0 {
			fmt.Fprintf(&b, "- Label outside: %s. Name each one in a law line, in a test line, or in a line under `## Risks`.\n", strings.Join(in.OutsideFacts, ", "))
		}
		if len(in.UnknownFacts) > 0 {
			fmt.Fprintf(&b, "- Label unknown: %s. Name each one in a test line or in a line under `## Risks`.\n", strings.Join(in.UnknownFacts, ", "))
		}
	}
	if in.Mismatch != "" {
		fmt.Fprintf(&b, "\n## Mismatch from the review\n%s\n", in.Mismatch)
		b.WriteString("Decide the case with the most careful reading. When the rule is wrong, change the rule in SPEC.md with a decision line, or change the law. When the code is wrong and the rule is right, change nothing and add the line `CODE: wrong` to your output.\n")
	}
	if len(in.Fixes) > 0 {
		b.WriteString("\n## Fix cases\n")
		for _, f := range in.Fixes {
			fmt.Fprintf(&b, "\nLaw: %s\nResult: %s\nUse case: %s\n", f.Slug, f.Kind, f.UseCase)
		}
		b.WriteString("\nThe user read these cases and chose the fix for each one in the note of the user. Do what the note says for each case: change the rule in SPEC.md, change the law, or make the law a test line. Do not choose a fix by yourself: when the note names no choice for a case, change nothing for that case, and say so under `## Changes`. The model node ran before you, so never change MODEL.bend. Never change a (user) decision: when the note asks for that, end with `STATUS: failed: needs the user: <which decision>`. Write one line under `## Changes` for each case.\n")
	}
	if in.Followup != nil {
		writeFollowup(&b, in.Followup)
		b.WriteString("Change the touched rules in SPEC.md first. Write each decision that the follow-up states with the mark (user). Then write the laws for the changed rules.\n")
	}
	if in.Note != "" {
		fmt.Fprintf(&b, "\n## Note from the user\n%s\n", in.Note)
		b.WriteString("The user read the proposed laws and wrote this note. Do what the note asks: change, add, or remove the laws that it names, and keep each other law byte for byte. Never make a law weaker than the note asks. Write one line under `## Changes` for each law that you changed.\n")
	}
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// PBT writes the task text of the PBT node of one law.
func PBT(in PBTInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: test the law %s with random inputs: %s\n\n", in.Slug, in.LawTitle)
	fmt.Fprintf(&b, "Law slug: %s\n", in.Slug)
	fmt.Fprintf(&b, "Law folder: %s\n", in.LawDir)
	fmt.Fprintf(&b, "Law file, fixed: %s/LAWS.bend\n", in.LawDir)
	fmt.Fprintf(&b, "Note of the law, fixed: %s/NOTE.md\n", in.LawDir)
	fmt.Fprintf(&b, "Shared model, fixed: %s\n", in.ModelPath)
	fmt.Fprintf(&b, "Spec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Script to write: %s/pbt.mjs\n", in.LawDir)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	fmt.Fprintf(&b, "Defs that the program breaks to check your script: %s\n", joinOrNone(in.Defs))
	fmt.Fprintf(&b, "Inputs to try: %d. Inputs that must reach the condition of the law: %d.\n", in.Runs, in.MinHits)
	fmt.Fprintf(&b, "Check command: `forge pbt %s`\n", in.LawDir)
	if in.Note != "" {
		fmt.Fprintf(&b, "\n## Note from the user\n%s\n", in.Note)
		b.WriteString("The laws agent did what the note asks of the laws. Use only the parts of the note that are about this test.\n")
	}
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Proof writes the task text of the proof node of one law.
func Proof(in ProofInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: prove the law %s: %s\n\n", in.Slug, in.LawTitle)
	fmt.Fprintf(&b, "Law slug: %s\n", in.Slug)
	fmt.Fprintf(&b, "Law title: %s\n", in.LawTitle)
	fmt.Fprintf(&b, "Law folder: %s\n", in.LawDir)
	fmt.Fprintf(&b, "Law file, fixed: %s/LAWS.bend\n", in.LawDir)
	fmt.Fprintf(&b, "Shared model, fixed: %s\n\n", in.ModelPath)
	b.WriteString("Files to write:\n")
	bullets(&b, in.Files)
	fmt.Fprintf(&b, "\nCheck command, run it in the folder that the role file names: %s\n", in.CheckCommand)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Plan writes the task text of the plan node.
func Plan(in PlanInput) string {
	var b strings.Builder
	b.WriteString("# Task: plan the work\n\n")
	fmt.Fprintf(&b, "Spec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Laws list: %s\n", in.LawsPath)
	fmt.Fprintf(&b, "Plan to write: %s\n", in.PlanPath)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	if in.Workspace {
		fmt.Fprintf(&b, "Mode: workspace. Workspace root: %s\n", in.Root)
		fmt.Fprintf(&b, "Repo folders that a task can name: %s\n", joinOrNone(in.RepoFolders))
		b.WriteString("A task names one repo. A task never changes two repos.\n")
		b.WriteString("A task can name any repo folder above. A repo with no worktree yet is still allowed: the program makes its worktree after the plan.\n\n")
	} else {
		b.WriteString("Mode: repo.\n\n")
	}
	b.WriteString("Repos:\n")
	for _, r := range in.Repos {
		fmt.Fprintf(&b, "- %s: main checkout %s, worktree %s%s\n", r.Name, r.Path, r.Worktree, branchNote(r.RepoRef))
		fmt.Fprintf(&b, "  %s\n", packageLine(r.PackageManager, r.Worktree))
	}
	if in.Followup != nil {
		writeFollowup(&b, in.Followup)
		fmt.Fprintf(&b, "Last plan: %s\n", in.LastPlanPath)
		b.WriteString("Change only the tasks that the follow-up needs.\n")
	}
	writeProofGaps(&b, in.Gaps)
	writeTables(&b, in.Tables, in.NoTable)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// writeTables lists the conformance tables and what the plan needs for each table, then the operations of the model
// with no table.
func writeTables(b *strings.Builder, tables []TableRef, noTable []string) {
	if len(tables) > 0 {
		b.WriteString("\n## Conformance tables\n")
		b.WriteString("The program built one table for each operation of the model below. A table has each input of the operation, and the output that the model gives. The code must give the same output.\n")
		for _, t := range tables {
			fmt.Fprintf(b, "- %s (source: %s): %s, %d rows\n", t.Def, t.Source, t.Path, t.Rows)
		}
		b.WriteString("A table file stays in the run folder. No copy of it goes into a repo. A test reads it at `$FORGE_RUN/laws/tables/<def>.json`: the program sets the variable `FORGE_RUN` to the run folder for each test run.\n")
		b.WriteString("For each table, the plan needs two things:\n")
		b.WriteString("- One line under `## Conformance`, at the end of the plan: `- <def> | <repo> | <path of the test file in the repo>`. The file name of the test has the word `forgeconf`, for example `cancel_forgeconf_test.go` or `cancel.forgeconf.test.ts`. Git ignores such a file, so it is in no commit.\n")
		b.WriteString("- One task that names the test path in `Files:`. The task writes the test in the test framework of the repo. The test reads the table file, calls the real code of the operation for each row, and compares the result with the row. The test file holds no other test.\n")
		b.WriteString("A helper that only the conformance tests use is a file of its own, with the word `forgeconf` in its file name, for example `conformance_helper_forgeconf_test.go` or `order-run.forgeconf.tsx`. The task that writes it names it in `Files:`. The program keeps it out of git in the same way as a conformance test. No normal test and no code of the repo uses such a file.\n")
		b.WriteString("The conformance tests are files of forge: the repo must be the same with them and without them. Never plan a change of the code of the repo only so that a conformance file can reach it: no new export, no new parameter, and no test hook. A test reaches a private function through its nearest public caller.\n")
		b.WriteString("When no test can reach an operation with no such change, plan no test for its table, and write its line as `- <def> | <repo> | none: <reason>`. That is a conformance gap: the review checks the code of the operation by hand, and the report lists the gap.\n")
	}
	if len(noTable) > 0 {
		b.WriteString("\n## Operations of the model with no table\n")
		for _, line := range noTable {
			fmt.Fprintf(b, "- %s\n", line)
		}
		b.WriteString("Cover each of these operations with a normal test in a task.\n")
	}
}

// writeProofGaps lists the laws that have no proof. Each law gets the same instruction, to check its code by hand.
func writeProofGaps(b *strings.Builder, gaps []string) {
	if len(gaps) == 0 {
		return
	}
	b.WriteString("\n## Proof gaps\n")
	for _, slug := range gaps {
		fmt.Fprintf(b, "- %s: This law has no proof. Read the code that keeps it, line by line, and check it against the rule by hand.\n", slug)
	}
}

// Code writes the task text of one code node, which makes one task of the plan.
func Code(in CodeInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: code %s: %s\n\n", in.TaskID, in.TaskTitle)
	b.WriteString("The task of the plan. Do this task and nothing else:\n\n")
	b.WriteString(in.TaskBody + "\n\n")
	if in.Parallel {
		b.WriteString("Other tasks can change other files of this worktree at the same time. Touch only the files of your task.\n\n")
	}
	fmt.Fprintf(&b, "Repo: %s%s\n", in.Repo.Name, branchNote(in.Repo))
	fmt.Fprintf(&b, "Worktree (working folder): %s\n", in.Repo.Worktree)
	fmt.Fprintf(&b, "Spec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Laws list: %s\n", in.LawsPath)
	fmt.Fprintf(&b, "Plan: %s\n", in.PlanPath)
	fmt.Fprintf(&b, "Your output file: %s\n", in.OutputPath)
	b.WriteString(packageLine(in.PackageManager, in.Repo.Worktree) + "\n")
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Fix writes the task text of a fix node. The kind names what failed.
func Fix(in FixInput) string {
	var b strings.Builder
	b.WriteString("# Task: fix\n\n")
	switch in.Kind {
	case "tests":
		fmt.Fprintf(&b, "## What to fix: failing tests\nThe test run failed. Full output: %s\n", in.TestOutputPath)
		fmt.Fprintf(&b, "Last %d lines of the output:\n```\n%s\n```\n", testTailLines, judge.Tail(in.TestOutput, testTailLines))
	case "checks":
		b.WriteString("## What to fix: lint and type errors\n")
		b.WriteString("The program ran each command below before the code changed, and again after it. The lines below are the new errors. The number before a line is its line in the output file: read the lines around it when the line does not name the file.\n")
		for _, c := range in.Checks {
			fmt.Fprintf(&b, "\n%s, %s: `%s`\nFull output: %s\nAll new lines: %s\n", c.Repo, c.Name, c.Command, c.OutputPath, c.NewPath)
			fmt.Fprintf(&b, "```\n%s\n```\n", firstLines(c.NewLines, checkLinesLimit))
		}
		b.WriteString("\nAn error that is not in these lists is old: leave it as it is. Never turn a check off: no ignore comment, and no change of the lint or type check settings.\n")
	case "risks":
		b.WriteString("## What to fix: risks of the review\nThe review found these risks, and the user wants them fixed. SPEC.md has a new rule for each one:\n")
		for _, risk := range in.Risks {
			fmt.Fprintf(&b, "- %s: %s Steps: %s\n", risk.Path, risk.What, risk.Steps)
		}
		b.WriteString("Change the code so that it keeps the new rules. Write a test for each new test line of laws/laws.md.\n")
	case "review":
		fmt.Fprintf(&b, "## What to fix: review findings\nFix exactly these must-fix items:\n%s\n", in.MustFix)
	case "counterexample":
		fmt.Fprintf(&b, "## What to fix: counterexample\nLaw: %s\nUse case: %s\n", in.Law, in.UseCase)
		b.WriteString("Change the code so that the law holds in this use case.\n")
	case "conformance":
		b.WriteString("## What to fix: the code of a conformance test\n")
		b.WriteString("The fix node for the failing tests read the failure, and it says that the code of each test below is wrong. It says that the code of the repo and the rows of the table are correct.\n")
		for _, c := range in.Conformance {
			fmt.Fprintf(&b, "- %s | %s | %s\n", c.Repo, c.Test, c.Cause)
		}
		fmt.Fprintf(&b, "Full output of the failed test run: %s\n", in.TestOutputPath)
		fmt.Fprintf(&b, "Tables: %s\n", in.TablesDir)
		b.WriteString("Repair the code of each test, as the rules for a repair of a conformance test in your role file say. Change only files with `forgeconf` in the name. Never change a file of the repo, and never change a table.\n")
	default:
		fmt.Fprintf(&b, "## What to fix\nUnknown fix kind %q. End with `STATUS: failed: unknown fix kind`.\n", in.Kind)
	}
	fmt.Fprintf(&b, "\nSpec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Plan: %s\n", in.PlanPath)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("Repos:\n")
	for _, r := range in.Repos {
		fmt.Fprintf(&b, "- %s: worktree %s%s\n", r.Name, r.Worktree, branchNote(r.RepoRef))
		fmt.Fprintf(&b, "  %s\n", packageLine(r.PackageManager, r.Worktree))
	}
	b.WriteString("\nChange only the files that the findings name.\n")
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Review writes the task text of the review node.
func Review(in ReviewInput) string {
	var b strings.Builder
	b.WriteString("# Task: review the changes\n\n")
	b.WriteString("Review only these uncommitted changes. A commit that is already in the branch is not part of this round, also when it is newer than the start of the round.\n\n")
	b.WriteString("Repos to review:\n")
	for _, r := range in.Repos {
		fmt.Fprintf(&b, "- %s: worktree %s. Run `git diff HEAD` in the worktree.\n", r.Name, r.Worktree)
		b.WriteString("  Changed files of the round (uncommitted; some can be new and not tracked by git, so `git diff` does not show them: read those files in full):\n")
		for _, f := range r.ChangedFiles {
			fmt.Fprintf(&b, "  %s\n", f)
		}
		if len(r.ConformTests) > 0 {
			b.WriteString("  Conformance tests of the round (git ignores them, so they are in no diff and in no commit: read each one in full, and check it as the role file says):\n")
			for _, f := range r.ConformTests {
				fmt.Fprintf(&b, "  %s\n", f)
			}
		}
	}
	fmt.Fprintf(&b, "\nSpec: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Laws list: %s\n", in.LawsPath)
	b.WriteString("Name the code that keeps each law of the laws list, under the section ## Laws in the code, as the role file says.\n")
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	fmt.Fprintf(&b, "Test result: %s\n", in.Tests.Status)
	if in.Tests.Reason != "" {
		fmt.Fprintf(&b, "Reason: %s\n", in.Tests.Reason)
	}
	for _, p := range in.Tests.OutputPaths {
		fmt.Fprintf(&b, "Test output: %s\n", p)
	}
	b.WriteString("\nLint and type check, run by the program:\n")
	bullets(&b, in.Checks)
	if len(in.LastRisks) > 0 {
		b.WriteString("\n## Risks of your last review\nLook at each one again. List it under ## Risks again when it still holds, also when its repo is not in the list above. Leave it out when the code or the spec handles it now.\n")
		bullets(&b, in.LastRisks)
	}
	writeProofGaps(&b, in.Gaps)
	writeConformGaps(&b, in.ConformGaps)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// writeConformGaps lists the operations with a table and with no conformance test, for the review.
func writeConformGaps(b *strings.Builder, gaps []ConformGap) {
	if len(gaps) == 0 {
		return
	}
	b.WriteString("\n## Conformance gaps\n")
	b.WriteString("The plan wrote no conformance test for each operation below. Its reason says why no test can reach the code with no change of the repo. Check each one as the role file says.\n")
	for _, g := range gaps {
		fmt.Fprintf(b, "- %s (repo %s), table %s: %s\n", g.Def, g.Repo, g.TablePath, g.Reason)
	}
}

// Commit writes the task text of the commit node of one repo.
// Commit every file of the list: the list holds every changed file of the worktree.
func Commit(in CommitInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: commit %s\n\n", in.Repo.Name)
	fmt.Fprintf(&b, "Worktree: %s\n", in.Repo.Worktree)
	fmt.Fprintf(&b, "Branch: %s\n", in.Branch)
	fmt.Fprintf(&b, "Base commit: %s\n\n", in.BaseCommit)
	b.WriteString("Changed files, with paths from the repo root:\n")
	bullets(&b, in.ChangedFiles)
	b.WriteString("\nCommit every file of this list. A secret file is the one exception: leave it out and name it under `## Steps for you`, as the role file says.\n\n")
	subjects := in.RecentSubjects
	if len(subjects) > commitSubjectLimit {
		subjects = subjects[:commitSubjectLimit]
	}
	b.WriteString("Recent commit subjects of this repo, newest first. Copy their style:\n")
	bullets(&b, subjects)
	fmt.Fprintf(&b, "\nTest result for PR.md: %s\n", in.TestLine)
	b.WriteString("Lint and type check for PR.md:\n")
	bullets(&b, in.CheckLines)
	if len(in.AcceptedRisks) > 0 {
		b.WriteString("Accepted risks of the spec, for `## Accepted risks` of PR.md:\n")
		bullets(&b, in.AcceptedRisks)
	}
	if len(in.KnownRisks) > 0 {
		b.WriteString("Where the review found accepted risks in the code:\n")
		bullets(&b, in.KnownRisks)
	}
	fmt.Fprintf(&b, "Write the pull request text to: %s\n", in.PRPath)
	if in.RunBaseCommit != "" {
		fmt.Fprintf(&b, "The pull request holds every commit of the branch since the start of the run: `git log %s..HEAD`. Write PR.md for all of them, not only for your commit.\n", in.RunBaseCommit)
	}
	if in.EarlierPRPath != "" {
		fmt.Fprintf(&b, "Pull request text of the earlier round, input for the new text: %s\n", in.EarlierPRPath)
	}
	if in.TextOnly {
		b.WriteString("Nothing is left to commit: make no commit. The commits of this range are on a new branch, and that branch gets a new pull request. Write only PR.md, for the commits of the range above. The pull request text of an earlier round describes a pull request that is merged: do not read it.\n")
	}
	fmt.Fprintf(&b, "Your output file: %s\n", in.OutputPath)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Title returns the plain title of a node for the graph.
// For a commit, pass an empty repo when the run has one repo: the title is then "Commit the changes".
func Title(kind string, law string, lawTitle string, taskID string, taskTitle string, repo string) string {
	switch kind {
	case "questions":
		return "List the questions"
	case "fact":
		return "Find: " + judge.ShortTitle(taskTitle, 10)
	case "explore":
		return "Write the spec"
	case "spec":
		return "Write the spec"
	case "model":
		return "Write the model"
	case "audit":
		return "Audit the model"
	case "laws":
		return "Write the laws"
	case "pbt", "proof":
		name := lawTitle
		if name == "" {
			name = strings.ReplaceAll(law, "-", " ")
		}
		if kind == "pbt" {
			return "Test: " + name
		}
		return "Prove: " + name
	case "plan":
		return "Plan the work"
	case "code":
		name := taskTitle
		if name == "" {
			name = taskID
		}
		return "Code: " + name
	case "setup":
		return "Get the worktrees ready"
	case "tests":
		return "Run the tests"
	case "checks":
		return "Run lint and type check"
	case "review":
		return "Review the changes"
	case "commit":
		if repo == "" {
			return "Commit the changes"
		}
		return "Commit " + repo
	case "publish":
		if repo == "" {
			return "Push and open the pull request"
		}
		return "Publish " + repo
	case "report":
		return "Write the report"
	}
	return kind
}

// exploreMode returns the rule of the explore mode in plain words.
func exploreMode(mode string) string {
	switch mode {
	case "auto":
		return "Never ask. Decide each open point with the most careful reading. Record each decision with its reason under ## Decisions, and list each open point under ## Assumptions.\n"
	case "me":
		return "Never ask in your terminal: no person reads it. Write your open choice questions to the asks file, at most 5, with the facts first. Add the line `MORE: answers` to your output and write no spec. The user answers in the chat of the run, and you run again with the answers file.\n"
	default:
		return fmt.Sprintf("The mode %q is not known. Treat it as mode auto.\n", mode)
	}
}

// exploreFacts writes the part of the explore task that names the questions and the facts of the round.
func exploreFacts(b *strings.Builder, in ExploreInput) {
	b.WriteString("\n## Questions and facts of this run\n")
	fmt.Fprintf(b, "Fact round: %d\n", in.FactRound)
	b.WriteString("Questions files to read:\n")
	bullets(b, in.QuestionsPaths)
	fmt.Fprintf(b, "Facts folder: %s\n", in.FactsDir)
	b.WriteString("Fact files to read:\n")
	bullets(b, in.FactFiles)
	if in.Mode == "me" {
		fmt.Fprintf(b, "Answers file (the chat of the run writes it, you only read it): %s\n", in.AnswersPath)
		fmt.Fprintf(b, "Asks file (you write your open choice questions here): %s\n", in.AsksPath)
		b.WriteString("Read the answers file first, when it exists. A choice that it answers is a `(user)` decision. Ask only a choice that it does not answer.\n")
	}
	b.WriteString("Do no deep code search yourself. The fact nodes did the search. A fact that is missing is a new fact question, when the round allows it.\n")
	if in.LastRound {
		b.WriteString("This is the last fact round. Write the spec now. An open fact goes under `## Assumptions`.\n")
		return
	}
	fmt.Fprintf(b, "If the answers open new fact questions, write them to `%s` as `Q<n> [fact]: ...` lines and add the line `MORE: facts` to your output, and do not write the spec yet.\n", in.NextQuestionsPath)
}

// workspaceBlock writes the workspace part of a task: the root, the repo folders, and the scope rule.
func workspaceBlock(b *strings.Builder, root string, repoFolders []string) {
	folders := make([]string, 0, len(repoFolders))
	for _, name := range repoFolders {
		folders = append(folders, fmt.Sprintf("%s (%s/%s)", name, root, name))
	}
	fmt.Fprintf(b, "\nThis run is in a workspace. Root: %s\n", root)
	fmt.Fprintf(b, "Repo folders of the workspace: %s\n", joinOrNone(folders))
	b.WriteString("A repo is in scope when the request needs a change in it. A repo with no worktree yet is still in scope: the program makes its worktree after the plan. Read its code in its folder under the root, and change nothing there.\n")
}

// packageLine returns the package manager line of a worktree.
// An empty command means the repo has no package.json.
func packageLine(cmd, worktree string) string {
	if cmd == "" {
		return fmt.Sprintf("Package manager command: no package.json (worktree %s)", worktree)
	}
	return fmt.Sprintf("Package manager command: %s (worktree %s)", cmd, worktree)
}

// writeFollowup writes the text of a follow-up.
func writeFollowup(b *strings.Builder, f *FollowupText) {
	fmt.Fprintf(b, "\n## Follow-up\nText: %s\n", f.Text)
	if len(f.Targets) > 0 {
		fmt.Fprintf(b, "Targets: %s\n", strings.Join(f.Targets, ", "))
		b.WriteString("The user named these repos as the targets of the follow-up. The follow-up changes only these repos: the program refuses a new or changed plan task in another repo.\n")
	}
}

// writeAfterClosed writes the note of a round that follows a closed round. With n 0 it writes nothing.
func writeAfterClosed(b *strings.Builder, n int) {
	if n == 0 {
		return
	}
	fmt.Fprintf(b, "Round %d was stopped and is closed. Its uncommitted changes, if any, are still in the worktree: read the real state of the branches and the worktree first, and say in the spec what this round keeps and what it replaces.\n", n)
}

// writeVault asks for the section "Vault note" of the spec, and lists the folders of the vault. With nil it
// writes nothing: the vault is off.
func writeVault(b *strings.Builder, v *VaultRef) {
	if v == nil {
		return
	}
	b.WriteString("\nVault note: write the section `## Vault note` in the spec. Your role file says how.\n")
	switch {
	case v.Unknown:
		b.WriteString("The program could not read the folders of the vault. Pick a short folder name from the request.\n")
	case len(v.Folders) == 0:
		b.WriteString("The vault has no module folder yet. Pick a short folder name from the request.\n")
	default:
		b.WriteString("Folders that exist in the vault:\n")
		bullets(b, v.Folders)
	}
}

// writeOldNotes tells the agent how to read the old notes of the decision vault, and lists them. With nil, and
// with a vault that has no note, it writes nothing. When the notes cannot be read, it says so: the agent goes on
// without them.
func writeOldNotes(b *strings.Builder, o *OldNotes) {
	switch {
	case o == nil:
	case o.Unknown:
		b.WriteString("\nOld decisions: the program could not read the notes of the decision vault. Go on without them, and say so under `## Assumptions`.\n")
	case len(o.Notes) > 0:
		b.WriteString("\nOld decisions: the decision vault of the user has notes of earlier work. Your role file says how to use them.\n")
		fmt.Fprintf(b, "Read one note with: hc file read --on %s %s/<note>\n", o.Machine, strings.TrimRight(o.Dir, "/"))
		b.WriteString("Notes that exist:\n")
		bullets(b, o.Notes)
	}
}

// repoLines writes one line for each repo with its worktree and main checkout.
func repoLines(b *strings.Builder, repos []RepoRef) {
	for _, r := range repos {
		fmt.Fprintf(b, "- %s: worktree %s (main checkout %s)%s\n", r.Name, r.Worktree, r.Path, branchNote(r))
	}
}

// bullets writes each item as a list line. An empty list writes "- none".
func bullets(b *strings.Builder, items []string) {
	if len(items) == 0 {
		b.WriteString("- none\n")
		return
	}
	for _, it := range items {
		fmt.Fprintf(b, "- %s\n", it)
	}
}

// firstLines returns the first n lines of a text, and says how many more there are.
func firstLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	return fmt.Sprintf("%s\n... and %d more lines", strings.Join(lines[:n], "\n"), len(lines)-n)
}

// joinOrNone joins the items with ", ", or returns "none" for an empty list.
func joinOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}
