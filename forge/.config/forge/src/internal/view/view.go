// Package view builds the status of a run for people and for the herdr-app windows.
// It turns the state of a round into plain titles, four steps, and a short text form.
package view

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"forge/internal/store"
)

// noteLimit is the longest decision reason or error text that a note shows.
const noteLimit = 80

// Status is the picture of one round. Its JSON is the output of `forge status --json`.
type Status struct {
	Run        RunInfo     `json:"run"`
	Rounds     []RoundInfo `json:"rounds"`
	Round      int         `json:"round"`
	Status     string      `json:"status"`
	StopReason string      `json:"stopReason"`
	Notice     string      `json:"notice"`
	Steps      []StepInfo  `json:"steps"`
	Nodes      []NodeInfo  `json:"nodes"`
	Edges      [][2]string `json:"edges"`
	// Loops lists the loops of the round, always in the same order.
	Loops []LoopInfo `json:"loops"`
}

// RunInfo names the run that a status belongs to.
type RunInfo struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Branch string `json:"branch"`
	Dir    string `json:"dir"`
	Old    bool   `json:"old"`
}

// RoundInfo is one row of the list of rounds.
type RoundInfo struct {
	N        int             `json:"n"`
	Start    string          `json:"start"`
	Until    string          `json:"until,omitempty"`
	Status   string          `json:"status"`
	Followup *store.Followup `json:"followup"`
	// StopReason is set only for a closed round, so the list says why a stopped round was closed.
	StopReason string `json:"stopReason,omitempty"`
}

// StepInfo is the state of one of the four steps.
type StepInfo struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// NodeInfo is one node as the windows show it. A fix node is folded into the node it repairs.
// Output is the absolute path of the file that the node wrote, or empty when the file is not there.
type NodeInfo struct {
	ID       string `json:"id"`
	Step     string `json:"step"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Tries    int    `json:"tries"`
	Note     string `json:"note"`
	Summary  string `json:"summary"`
	Terminal string `json:"terminal"`
	Output   string `json:"output"`
}

// kindOrder is the order of the node kinds in the picture. Kinds not listed go last.
var kindOrder = map[string]int{
	"questions": 0, "fact": 1, "explore": 2, "spec": 2, "model": 3, "audit": 4, "laws": 5, "pbt": 6, "proof": 7, "plan": 8, "setup": 9, "code": 10,
	"tests": 11, "checks": 12, "review": 13, "commit": 14, "report": 15,
}

// factIDRe reads the round and the number of a fact node id, such as fact-r1-q3.
var factIDRe = regexp.MustCompile(`^fact-r(\d+)-q(\d+)$`)

// stepTitles are the plain names of the steps, as the text form shows them.
var stepTitles = map[string]string{
	"explore": "Explore", "prove": "Prove", "plan": "Plan", "execute": "Execute",
}

// Build returns the status of round pick of run. Pick 0 means the newest round.
// The notice is a line for the windows, and it is passed through unchanged.
func Build(run store.Run, rounds []store.Round, pick int, notice string) Status {
	sorted := sortRounds(rounds)
	numbers := make([]int, len(sorted))
	for i, r := range sorted {
		numbers[i] = r.N
	}
	st := Status{
		Run:    RunInfo{ID: run.ID, Title: run.Title, Branch: run.Branch, Dir: run.Dir},
		Rounds: roundInfos(sorted),
		Notice: notice,
		Nodes:  []NodeInfo{},
		Edges:  [][2]string{},
		Loops:  []LoopInfo{},
	}
	i := pickIndex(numbers, pick)
	if i < 0 {
		st.Steps = stepStatuses(nil, roundState{})
		return st
	}
	cur := sorted[i]
	st.Round = cur.N
	st.Status = string(cur.Status)
	st.StopReason = cur.StopReason
	st.Nodes = foldFixes(cur.Nodes)
	fillOutputs(st.Nodes, cur.Nodes, run, cur.N)
	sortNodes(st.Nodes)
	st.Steps = stepStatuses(st.Nodes, roundState{start: string(cur.Start), until: string(cur.Until), step: string(cur.Step), status: string(cur.Status)})
	st.Edges = newEdges(st.Nodes, depsOf(cur.Nodes))
	st.Loops = loopsOf(cur)
	return st
}

// depsOf maps each node id of a round to the ids that the node waits for.
func depsOf(rnodes []store.Node) map[string][]string {
	out := make(map[string][]string, len(rnodes))
	for _, n := range rnodes {
		out[n.ID] = n.Deps
	}
	return out
}

// fillOutputs sets the Output of each node: the file that the node wrote, when it exists.
// nodes are the folded nodes of the round, rnodes are the stored nodes, and round is the round number.
func fillOutputs(nodes []NodeInfo, rnodes []store.Node, run store.Run, round int) {
	stored := make(map[string]store.Node, len(rnodes))
	for _, n := range rnodes {
		stored[n.ID] = n
	}
	for i := range nodes {
		if n, ok := stored[nodes[i].ID]; ok {
			nodes[i].Output = outputOf(run, round, n, nodes[i].Status)
		}
	}
}

// outputOf returns the file that a node wrote, or "" when the run has no such file.
// status is the status of the node in the picture. The explore node gives SPEC.md when it is done.
func outputOf(run store.Run, round int, n store.Node, status string) string {
	if run.Dir == "" {
		return ""
	}
	var path string
	switch n.Kind {
	case store.KindQuestions:
		path = run.QuestionsPath(1)
	case store.KindFact:
		k, q, ok := factKey(n.ID)
		if !ok {
			return ""
		}
		path = run.FactPath(k, q)
	case store.KindExplore, store.KindSpec:
		path = run.OutPath(round, n.ID)
		if status == string(store.NodeDone) && isFile(run.SpecPath()) {
			path = run.SpecPath()
		}
	case store.KindModel:
		path = filepath.Join(run.LawsDir(), "MODEL.bend")
	case store.KindLaws:
		path = filepath.Join(run.LawsDir(), "laws.md")
	case store.KindProof:
		path = filepath.Join(run.LawDir(n.Law), "result.md")
	case store.KindPlan:
		path = run.PlanPath(round)
	case store.KindTests:
		path = run.TestsOutPath(round)
	case store.KindChecks:
		path = run.ChecksOutPath(round)
	case store.KindReport:
		path = run.ReportPath(round)
	default:
		path = run.OutPath(round, n.ID)
	}
	if isFile(path) {
		return path
	}
	return ""
}

// factKey returns the fact round and the question number of a fact node id, such as fact-r2-q1.
// The bool is false for any other id.
func factKey(id string) (round, num int, ok bool) {
	m := factIDRe.FindStringSubmatch(id)
	if m == nil {
		return 0, 0, false
	}
	round, err1 := strconv.Atoi(m[1])
	num, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return round, num, true
}

// Text returns the status as plain text for `forge status`. Each line ends with a newline.
func Text(s Status) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", s.Run.Title)
	fmt.Fprintf(&b, "Round %d: %s\n", s.Round, s.Status)
	for _, step := range s.Steps {
		fmt.Fprintf(&b, "\n%s: %s\n", stepTitles[step.Name], step.Status)
		for _, n := range s.Nodes {
			if n.Step == step.Name {
				b.WriteString(nodeLine(n))
			}
		}
	}
	if s.Status == "stopped" {
		fmt.Fprintf(&b, "\nStop reason: %s\n", s.StopReason)
		// Old runs cannot continue, so they get no resume line.
		if !s.Run.Old {
			fmt.Fprintf(&b, "Run: forge resume --run %s\n", s.Run.Dir)
		}
	}
	return b.String()
}

// nodeLine returns one line of the text form: a mark, the title, and the note in brackets.
func nodeLine(n NodeInfo) string {
	line := fmt.Sprintf("  %s %s", mark(n.Status), n.Title)
	if n.Note != "" {
		line += " [" + n.Note + "]"
	}
	return line + "\n"
}

// mark returns the symbol of a node status in the text form.
func mark(status string) string {
	switch status {
	case "done":
		return "✓"
	case "running":
		return "●"
	case "failed":
		return "✗"
	case "stopped":
		return "■"
	default:
		return "·"
	}
}

// sortRounds returns a copy of rounds in order of round number.
func sortRounds(rounds []store.Round) []store.Round {
	sorted := append([]store.Round(nil), rounds...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].N < sorted[j].N })
	return sorted
}

// pickIndex returns the index of round pick in numbers, which are in ascending order.
// Pick 0, or a number that is not there, gives the newest round. It returns -1 for no rounds.
func pickIndex(numbers []int, pick int) int {
	if len(numbers) == 0 {
		return -1
	}
	if pick == 0 {
		return len(numbers) - 1
	}
	for i, n := range numbers {
		if n == pick {
			return i
		}
	}
	return len(numbers) - 1
}

// roundInfos returns the list of rounds for the status, in order of round number.
func roundInfos(sorted []store.Round) []RoundInfo {
	out := make([]RoundInfo, 0, len(sorted))
	for _, r := range sorted {
		info := RoundInfo{N: r.N, Start: string(r.Start), Until: string(r.Until), Status: string(r.Status), Followup: r.Followup}
		if r.Closed {
			info.StopReason = r.StopReason
		}
		out = append(out, info)
	}
	return out
}

// foldFixes returns the nodes of a round without the fix nodes. Each fix adds its tries and
// its decisions to the node that it repairs. A fix that repairs no node is left out.
func foldFixes(rnodes []store.Node) []NodeInfo {
	var bases, fixes []store.Node
	for _, n := range rnodes {
		if n.Kind == store.KindFix {
			fixes = append(fixes, n)
		} else {
			bases = append(bases, n)
		}
	}
	byBase := make(map[int][]store.Node)
	for _, f := range fixes {
		if i := repairedIndex(bases, f); i >= 0 {
			byBase[i] = append(byBase[i], f)
		}
	}
	out := make([]NodeInfo, 0, len(bases))
	for i, n := range bases {
		out = append(out, foldOne(n, byBase[i]))
	}
	return out
}

// repairedIndex returns the index of the node that fix repairs, or -1.
// A counterexample fix has a Law, so it repairs the proof of that law. Otherwise the fix
// names a node in Task, such as tests or review. Otherwise it names the first node in Deps.
func repairedIndex(bases []store.Node, fix store.Node) int {
	if fix.Law != "" {
		for i, n := range bases {
			if n.Kind == store.KindProof && n.Law == fix.Law {
				return i
			}
		}
	}
	if i := indexOfID(bases, fix.Task); i >= 0 {
		return i
	}
	for _, dep := range fix.Deps {
		if i := indexOfID(bases, dep); i >= 0 {
			return i
		}
	}
	return -1
}

// indexOfID returns the index of the node with the given id, or -1.
func indexOfID(bases []store.Node, id string) int {
	if id == "" {
		return -1
	}
	for i, n := range bases {
		if n.ID == id {
			return i
		}
	}
	return -1
}

// foldOne returns the view of one node with its fixes added in.
func foldOne(n store.Node, fixes []store.Node) NodeInfo {
	info := NodeInfo{
		ID: n.ID, Step: string(n.Step), Kind: string(n.Kind), Title: n.Title,
		Status: string(n.Status), Tries: n.Tries, Summary: n.Summary, Terminal: n.Terminal,
	}
	decisions := append([]store.Decision(nil), n.Decisions...)
	errSource := n
	var running, failed, stopped *store.Node
	for i := range fixes {
		f := &fixes[i]
		info.Tries += f.Tries
		decisions = append(decisions, f.Decisions...)
		switch f.Status {
		case store.NodeRunning:
			if running == nil {
				running = f
			}
		case store.NodeFailed:
			if failed == nil {
				failed = f
			}
		case store.NodeStopped:
			if stopped == nil {
				stopped = f
			}
		}
	}
	fixing := running != nil
	switch {
	case running != nil:
		info.Status = "running"
	case failed != nil:
		info.Status = "failed"
		errSource = *failed
	case stopped != nil:
		info.Status = "stopped"
	}
	sort.SliceStable(decisions, func(i, j int) bool { return decisions[i].At < decisions[j].At })
	info.Note = noteOf(info, fixing, decisions, errSource.LastError)
	if n.Gap {
		info.Note = "proof gap"
		if n.Kind == store.KindPBT {
			info.Note = "weak test"
		}
	}
	return info
}

// noteOf returns the note below a title. It joins the parts with ", ".
func noteOf(info NodeInfo, fixing bool, decisions []store.Decision, lastError string) string {
	var parts []string
	if fixing {
		parts = append(parts, "fixing")
	}
	if info.Tries > 1 {
		parts = append(parts, fmt.Sprintf("%d tries", info.Tries))
	}
	// A done node shows no old coordinator note: only its tries stay.
	if len(decisions) > 0 && info.Status != "done" {
		parts = append(parts, decisionLabel(decisions[len(decisions)-1]))
	}
	if info.Status == "failed" && lastError != "" {
		parts = append(parts, truncate(lastError, noteLimit))
	}
	return strings.Join(parts, ", ")
}

// decisionLabel returns the plain text of a coordinator decision, with its reason.
func decisionLabel(d store.Decision) string {
	var label string
	switch d.Kind {
	case store.DecisionRetry:
		label = "Coordinator: try again"
	case store.DecisionChange:
		label = "Coordinator: task changed"
	case store.DecisionStop:
		label = "Coordinator: stopped"
	default:
		label = "Coordinator: " + string(d.Kind)
	}
	if d.Reason != "" {
		label += ": " + truncate(d.Reason, noteLimit)
	}
	return label
}

// truncate cuts s to at most limit characters.
func truncate(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// sortNodes puts the nodes in the picture order: by kind, and random tests and proofs by title.
// Fact nodes are by round, then by number. Other nodes of one kind keep their order, which is the plan order for code.
func sortNodes(nodes []NodeInfo) {
	sort.SliceStable(nodes, func(i, j int) bool {
		ri, rj := rankOf(nodes[i].Kind), rankOf(nodes[j].Kind)
		if ri != rj {
			return ri < rj
		}
		if nodes[i].Kind == string(store.KindPBT) || nodes[i].Kind == string(store.KindProof) {
			return nodes[i].Title < nodes[j].Title
		}
		if nodes[i].Kind == string(store.KindFact) {
			ri, qi, _ := factKey(nodes[i].ID)
			rj, qj, _ := factKey(nodes[j].ID)
			return ri < rj || (ri == rj && qi < qj)
		}
		return false
	})
}

// rankOf returns the place of a node kind in the picture order.
func rankOf(kind string) int {
	if r, ok := kindOrder[kind]; ok {
		return r
	}
	return len(kindOrder)
}

// roundState is the part of a round that the step states depend on.
// Start is the step the round began at, step is the step it is on, and status is its status.
type roundState struct {
	start  string
	until  string
	step   string
	status string
}

// stepStatuses returns the four steps in order.
func stepStatuses(nodes []NodeInfo, rs roundState) []StepInfo {
	out := make([]StepInfo, 0, len(store.StepOrder))
	for _, step := range store.StepOrder {
		out = append(out, StepInfo{Name: string(step), Status: stepStatus(string(step), nodes, rs)})
	}
	return out
}

// stepStatus returns the state of one step. A failed node wins, then a stopped one,
// then a running one. A step with nodes that are all done is done.
// A step with no nodes is done when the round is done, or when it lies before the round's step.
// A step that is before the start of the round is done too.
func stepStatus(step string, nodes []NodeInfo, rs roundState) string {
	start := rs.start
	var inStep []NodeInfo
	for _, n := range nodes {
		if n.Step == step {
			inStep = append(inStep, n)
		}
	}
	var failed, stopped, running bool
	allDone := len(inStep) > 0
	for _, n := range inStep {
		switch n.Status {
		case "failed":
			failed = true
		case "stopped":
			stopped = true
		case "running":
			running = true
		}
		if n.Status != "done" {
			allDone = false
		}
	}
	switch {
	case failed:
		return "failed"
	case stopped:
		return "stopped"
	case running:
		return "running"
	case allDone:
		return "done"
	case len(inStep) == 0 && rs.status == string(store.RoundDone):
		if rs.until != "" && stepRank(step) > stepRank(rs.until) {
			return "waiting"
		}
		return "done"
	case len(inStep) == 0 && stepRank(step) < stepRank(rs.step):
		return "done"
	case startedAfter(start, step):
		return "done"
	}
	return "waiting"
}

// startedAfter reports whether the round began at a step after step.
func startedAfter(start, step string) bool {
	rs := stepRank(start)
	return rs >= 0 && rs > stepRank(step)
}

// stepRank returns the place of a step in the flow, or -1 for a name that is not a step.
func stepRank(name string) int {
	for i, step := range store.StepOrder {
		if string(step) == name {
			return i
		}
	}
	return -1
}

// newEdges returns the arrows of the picture for a round of the current program.
// deps maps each node id to the ids that the node waits for; it sets the arrows between code nodes.
// It only returns arrows whose two ends are in nodes.
func newEdges(nodes []NodeInfo, deps map[string][]string) [][2]string {
	group := func(kind string) []NodeInfo {
		var out []NodeInfo
		for _, n := range nodes {
			if n.Kind == kind {
				out = append(out, n)
			}
		}
		return out
	}
	questions, facts := group("questions"), group("fact")
	explore, models, laws, proofs := append(group("explore"), group("spec")...), group("model"), group("laws"), group("proof")
	tested := group("pbt")
	audits := group("audit")
	plan, setup, code, tests := group("plan"), group("setup"), group("code"), group("tests")
	checks, reviews, commits, report := group("checks"), group("review"), group("commit"), group("report")
	publishes := group("publish")

	var edges [][2]string
	pairs := func(from, to []NodeInfo) {
		for _, a := range from {
			for _, b := range to {
				edges = append(edges, [2]string{a.ID, b.ID})
			}
		}
	}
	pairs(questions, facts)
	pairs(facts, explore)
	if len(facts) == 0 {
		pairs(questions, explore)
	}
	// A round from before the model node has no model node: its laws follow the explore node.
	if len(models) > 0 {
		pairs(explore, models)
		// A round from before the audit node has no audit node: its laws follow the model node.
		if len(audits) > 0 {
			pairs(models, audits)
			pairs(audits, laws)
		} else {
			pairs(models, laws)
		}
	} else {
		pairs(explore, laws)
	}
	// The random test of a law comes before its proof, or before the plan when the law needs no proof in this round. A
	// law with no random test goes from the laws to its proof. A round that ends before the plan goes to its report.
	afterProve := plan
	if len(plan) == 0 {
		afterProve = report
	}
	pairs(laws, tested)
	for _, t := range tested {
		next := afterProve
		if i := slices.IndexFunc(proofs, func(p NodeInfo) bool { return lawOf(p.ID) == lawOf(t.ID) }); i >= 0 {
			next = proofs[i : i+1]
		}
		pairs([]NodeInfo{t}, next)
	}
	for _, p := range proofs {
		if !slices.ContainsFunc(tested, func(t NodeInfo) bool { return lawOf(t.ID) == lawOf(p.ID) }) {
			pairs(laws, []NodeInfo{p})
		}
	}
	pairs(proofs, afterProve)
	if len(tested)+len(proofs) == 0 {
		pairs(laws, afterProve)
	}

	// The code nodes follow their deps. A code node with no code dep comes after the plan.
	// A code node that no other code node depends on comes before the tests.
	codeIDs := map[string]bool{}
	for _, c := range code {
		codeIDs[c.ID] = true
	}
	hasCodeDep := map[string]bool{}
	dependedOn := map[string]bool{}
	for _, c := range code {
		for _, d := range deps[c.ID] {
			if !codeIDs[d] {
				continue
			}
			hasCodeDep[c.ID] = true
			dependedOn[d] = true
			edges = append(edges, [2]string{d, c.ID})
		}
	}
	// A round with a setup node goes plan → setup → code. An old round goes plan → code.
	firstCode := plan
	if len(setup) > 0 {
		pairs(plan, setup)
		firstCode = setup
	}
	for _, c := range code {
		if !hasCodeDep[c.ID] {
			pairs(firstCode, []NodeInfo{c})
		}
	}
	for _, c := range code {
		if !dependedOn[c.ID] {
			pairs([]NodeInfo{c}, tests)
		}
	}

	// A round from before the checks node goes from the tests to the review.
	if len(checks) > 0 {
		pairs(tests, checks)
		pairs(checks, reviews)
	} else {
		pairs(tests, reviews)
	}
	pairs(reviews, commits)
	// A publish node follows the commit nodes, or the review when no repo has a commit node. The report is last.
	beforePublish := commits
	if len(commits) == 0 {
		beforePublish = reviews
	}
	pairs(beforePublish, publishes)
	switch {
	case len(publishes) > 0:
		pairs(publishes, report)
	case len(commits) > 0:
		pairs(commits, report)
	case len(reviews) > 0:
		pairs(reviews, report)
	case len(plan) > 0 && len(code) == 0 && len(setup) == 0:
		pairs(plan, report)
	case len(explore) > 0 && len(models) == 0 && len(laws) == 0:
		pairs(explore, report)
	}
	if edges == nil {
		edges = [][2]string{}
	}
	return edges
}

// LoopInfo is one loop of a round: an arrow that goes back in the graph. From and To are node kinds. Count is how
// many times the loop ran in the round. Limit is the number of loops.json for the key Name, or 0 for a loop with no
// limit.
type LoopInfo struct {
	Name  string `json:"name"`
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
	Limit int    `json:"limit"`
}

// loopsOf returns the loops of a round, always in the same order and with no limit set. The fact loop counts the
// newest fact round. The audit loop counts the passes of the audit node. The unverified loop counts the highest
// number of one proof, and the loop of weak tests the highest number of one test. The two returns loops count the laws
// that came back, over all random tests and over all proofs. The conformance loop counts
// the repairs of a conformance test. The fix loop counts the highest number of fixes of one failure, of the tests or of
// the checks: it goes back to the code. The two prove returns count how many times the plan, and a mismatch of the
// review, sent the round back to the model and the laws.
func loopsOf(r store.Round) []LoopInfo {
	facts, passes, unverified, returns, repairs := 0, 0, 0, 0, 0
	weak, broken, fixes := 0, 0, 0
	for _, n := range r.Nodes {
		if k, _, ok := factKey(n.ID); ok && k > facts {
			facts = k
		}
		if n.Kind == store.KindAudit {
			passes = n.Passes
		}
		if n.Unverified > unverified {
			unverified = n.Unverified
		}
		weak = max(weak, n.Weak)
		if n.Kind == store.KindPBT {
			broken += n.Returns
		} else {
			returns += n.Returns
		}
		if n.ID == "fix-tests" || n.ID == "fix-checks" {
			fixes = max(fixes, n.Repairs)
		} else {
			repairs += n.Repairs
		}
	}
	return []LoopInfo{
		{Name: "explore.factRounds", From: "explore", To: "fact", Count: facts},
		{Name: "audit.rounds", From: "audit", To: "model", Count: passes},
		{Name: "pbt.repairs", From: "pbt", To: "pbt", Count: weak},
		{Name: "pbt.returns", From: "pbt", To: "model", Count: broken},
		{Name: "proof.unverifiedTries", From: "proof", To: "proof", Count: unverified},
		{Name: "proof.returns", From: "proof", To: "model", Count: returns},
		{Name: "plan.proveReturns", From: "plan", To: "model", Count: r.PlanReturns},
		{Name: "conformance.repairs", From: "tests", To: "tests", Count: repairs},
		{Name: "fix.tries", From: "checks", To: "code", Count: fixes},
		{Name: "review.proveReturns", From: "review", To: "model", Count: r.MismatchReturns()},
	}
}

// SetLimits sets the limit of each loop from limits, by the name of the loop. The keys are the keys of loops.json.
// A loop with no key keeps the limit 0.
func (s *Status) SetLimits(limits map[string]int) {
	for i := range s.Loops {
		s.Loops[i].Limit = limits[s.Loops[i].Name]
	}
}

// lawOf returns the law slug of the id of a PBT node or a proof node.
func lawOf(id string) string {
	return strings.TrimPrefix(strings.TrimPrefix(id, "pbt-"), "proof-")
}
