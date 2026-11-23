package view

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"forge/internal/store"
)

// cycleSuffix matches the "-c<n>" end of a law proof node id.
var cycleSuffix = regexp.MustCompile(`-c[0-9]+$`)

// newRunFormat is the first run.json format of the Go program. Runs below it are old.
const newRunFormat = 3

// cycleFacts is what the events of one cycle say, before they become nodes.
type cycleFacts struct {
	nodes       map[string]*oldNode
	order       []string
	start       string
	followupID  int
	hasFollowup bool
	followups   map[int]store.Followup
	phaseDone   map[string]bool
	lastPhase   string
	lastEvent   string
}

// oldRunFile is the part of an old run.json that the view reads.
type oldRunFile struct {
	Format *int   `json:"format"`
	Ticket string `json:"ticket"`
	Branch string `json:"branch"`
}

// oldEvent is one line of an old events.jsonl file.
type oldEvent struct {
	Kind  string         `json:"kind"`
	Phase string         `json:"phase"`
	Node  string         `json:"node"`
	Data  map[string]any `json:"data"`
}

// oldNode collects what the events say about one old node.
type oldNode struct {
	id, role, phase, status, summary, terminal string
	tries                                      int
}

// oldRound is one old cycle, shown as one round.
type oldRound struct {
	n        int
	start    string
	step     string
	status   string
	followup *store.Followup
	nodes    []NodeInfo
}

// IsOldRun reports whether dir is a run of the earlier program. Such a run has a run.json
// with no format field, or a format below 3, and it has a cycles folder.
func IsOldRun(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return false
	}
	var f oldRunFile
	if err := json.Unmarshal(data, &f); err != nil {
		return false
	}
	if f.Format != nil && *f.Format >= newRunFormat {
		return false
	}
	return isDir(filepath.Join(dir, "cycles"))
}

// BuildOld returns the status of round pick of an old run. Each cycle is one round.
// Pick 0 means the newest cycle.
func BuildOld(dir string, pick int) (Status, error) {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return Status{}, fmt.Errorf("read run.json: %w", err)
	}
	var f oldRunFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Status{}, fmt.Errorf("parse run.json: %w", err)
	}
	names, err := oldCycleNames(dir)
	if err != nil {
		return Status{}, err
	}
	rounds := make([]oldRound, 0, len(names))
	numbers := make([]int, 0, len(names))
	for i, name := range names {
		n := cycleNumber(name, i+1)
		r, err := readCycle(filepath.Join(dir, "cycles", name), n)
		if err != nil {
			return Status{}, err
		}
		rounds = append(rounds, r)
		numbers = append(numbers, n)
	}
	st := Status{
		Run:    RunInfo{ID: f.Ticket, Title: oldTitle(dir, f.Ticket), Branch: f.Branch, Dir: dir, Old: true},
		Rounds: oldRoundInfos(rounds),
		Nodes:  []NodeInfo{},
		Edges:  [][2]string{},
	}
	i := pickIndex(numbers, pick)
	if i < 0 {
		st.Steps = stepStatuses(nil, roundState{})
		return st, nil
	}
	cur := rounds[i]
	st.Round = cur.n
	st.Status = cur.status
	st.Steps = stepStatuses(cur.nodes, roundState{start: cur.start, step: cur.step, status: cur.status})
	st.Nodes = cur.nodes
	st.Edges = oldEdges(cur.nodes)
	return st, nil
}

// OldSpecPath returns the spec of the newest old cycle. It looks at the grill folder first,
// then at the gate folder. It returns "" when no cycle has a spec.
func OldSpecPath(dir string) string {
	names, err := oldCycleNames(dir)
	if err != nil {
		return ""
	}
	for _, sub := range []string{"grill", "gate"} {
		for i := len(names) - 1; i >= 0; i-- {
			p := filepath.Join(dir, "cycles", names[i], sub, "SPEC.md")
			if isFile(p) {
				return p
			}
		}
	}
	return ""
}

// oldCycleNames returns the names of the cycle folders, in order.
func oldCycleNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "cycles"))
	if err != nil {
		return nil, fmt.Errorf("list cycles of %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// cycleNumber returns the number at the start of a cycle folder name, such as 001-initial.
// The fallback is used when the name has no number.
func cycleNumber(name string, fallback int) int {
	prefix, _, _ := strings.Cut(name, "-")
	if n, err := strconv.Atoi(prefix); err == nil {
		return n
	}
	return fallback
}

// oldTitle returns the first line of the request of an old run, or the ticket when there is none.
func oldTitle(dir, ticket string) string {
	data, err := os.ReadFile(filepath.Join(dir, "context.md"))
	if err != nil {
		return ticket
	}
	for _, line := range strings.Split(string(data), "\n") {
		if t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#")); t != "" {
			return t
		}
	}
	return ticket
}

// oldRoundInfos returns the list of rounds for an old run.
func oldRoundInfos(rounds []oldRound) []RoundInfo {
	out := make([]RoundInfo, 0, len(rounds))
	for _, r := range rounds {
		out = append(out, RoundInfo{N: r.n, Start: r.start, Status: r.status, Followup: r.followup})
	}
	return out
}

// readCycle reads the events of one cycle. A cycle with no events file has no nodes.
func readCycle(dir string, n int) (oldRound, error) {
	round := oldRound{n: n, start: string(store.StepExplore), status: "stopped", nodes: []NodeInfo{}}
	data, err := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return round, nil
	}
	if err != nil {
		return oldRound{}, fmt.Errorf("read events of %s: %w", dir, err)
	}
	facts := applyEvents(parseEvents(data))
	if s := phaseStep(facts.start); s != "" {
		round.start = s
	}
	if facts.lastEvent == "done" || (facts.lastPhase != "" && facts.phaseDone[facts.lastPhase]) {
		round.status = "done"
	}
	if facts.hasFollowup {
		f, ok := facts.followups[facts.followupID]
		if !ok {
			f = store.Followup{ID: facts.followupID}
		}
		round.followup = &f
	}
	round.nodes = oldNodeInfos(facts.nodes, facts.order)
	// The round is on the step of its last node. A cycle with no nodes is on its start step.
	round.step = round.start
	if len(round.nodes) > 0 {
		round.step = round.nodes[len(round.nodes)-1].Step
	}
	return round, nil
}

// parseEvents reads the lines of an events file. A line that does not parse is skipped.
func parseEvents(data []byte) []oldEvent {
	var out []oldEvent
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e oldEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			continue
		}
		out = append(out, e)
	}
	return out
}

// applyEvents folds the events of one cycle into its nodes, in order of first appearance.
func applyEvents(events []oldEvent) cycleFacts {
	f := cycleFacts{
		nodes:     map[string]*oldNode{},
		followups: map[int]store.Followup{},
		phaseDone: map[string]bool{},
	}
	get := func(id, phase string) *oldNode {
		n, ok := f.nodes[id]
		if !ok {
			n = &oldNode{id: id, phase: phase, status: "waiting"}
			f.nodes[id] = n
			f.order = append(f.order, id)
		}
		return n
	}
	for _, e := range events {
		f.lastEvent = e.Phase
		if e.Phase == "grill" || e.Phase == "verify" || e.Phase == "exec" {
			f.lastPhase = e.Phase
		}
		switch e.Kind {
		case "cycle_open":
			f.start = str(e.Data, "start")
			f.followupID, f.hasFollowup = num(e.Data, "followup")
		case "followup":
			id, _ := num(e.Data, "id")
			f.followups[id] = store.Followup{ID: id, Text: str(e.Data, "text"), Source: str(e.Data, "source")}
		case "phase_done":
			f.phaseDone[e.Phase] = true
		case "node_add", "node_start", "node_done", "node_gap", "node_skip", "node_fail":
			if e.Node != "" {
				applyNode(get(e.Node, e.Phase), e)
			}
		}
	}
	return f
}

// applyNode changes one old node with a node event.
func applyNode(n *oldNode, e oldEvent) {
	if role := str(e.Data, "role"); role != "" {
		n.role = role
	}
	switch e.Kind {
	case "node_start":
		n.status = "running"
		n.tries++
		if name := str(e.Data, "name"); name != "" {
			n.terminal = name
		}
		if t := str(e.Data, "terminal"); t != "" {
			n.terminal = t
		}
	case "node_done", "node_gap", "node_skip":
		n.status = "done"
		if s := str(e.Data, "summary"); s != "" {
			n.summary = s
		}
	case "node_fail":
		n.status = "failed"
	}
}

// oldNodeInfos turns the collected old nodes into the view, in order of first appearance.
func oldNodeInfos(nodes map[string]*oldNode, order []string) []NodeInfo {
	roleCount := map[string]int{}
	for _, id := range order {
		roleCount[nodes[id].role]++
	}
	out := make([]NodeInfo, 0, len(order))
	for _, id := range order {
		n := nodes[id]
		step := stepFor(n.role, n.phase)
		info := NodeInfo{
			ID: id, Step: step, Kind: kindFor(step, n.role), Status: n.status,
			Tries: n.tries, Summary: n.summary, Terminal: n.terminal,
			Title: titleFor(n, roleCount[n.role]),
		}
		info.Note = noteOf(info, false, nil, "")
		out = append(out, info)
	}
	return out
}

// stepFor returns the step of an old node. The role decides first, then the phase.
// A role that the table does not know goes to execute, unless it is in the grill phase.
func stepFor(role, phase string) string {
	switch role {
	case "grill", "find-proof":
		return string(store.StepExplore)
	case "law-generate", "law-proof", "triage":
		return string(store.StepProve)
	case "brief", "planner", "plan":
		return string(store.StepPlan)
	}
	if strings.HasPrefix(role, "tla-") || strings.HasPrefix(role, "spec-") {
		return string(store.StepProve)
	}
	if phase == "grill" {
		return string(store.StepExplore)
	}
	if role == "" {
		if s := phaseStep(phase); s != "" {
			return s
		}
	}
	return string(store.StepExecute)
}

// phaseStep returns the step of an old phase name, or "" for a name it does not know.
func phaseStep(phase string) string {
	switch phase {
	case "grill":
		return string(store.StepExplore)
	case "verify", "gate":
		return string(store.StepProve)
	case "exec":
		return string(store.StepExecute)
	}
	return ""
}

// kindFor returns the kind of an old node, in the words of the new program.
func kindFor(step, role string) string {
	switch role {
	case "law-proof":
		return string(store.KindProof)
	case "law-generate", "triage":
		return string(store.KindLaws)
	case "brief", "planner", "plan":
		return string(store.KindPlan)
	case "commit":
		return string(store.KindCommit)
	case "check", "review":
		return string(store.KindReview)
	}
	switch step {
	case string(store.StepExplore):
		return string(store.KindExplore)
	case string(store.StepProve):
		return string(store.KindLaws)
	case string(store.StepPlan):
		return string(store.KindPlan)
	}
	return string(store.KindCode)
}

// titleFor returns the plain title of an old node. A law proof shows its law.
// Other nodes show their role, and their id when the role is shared by several nodes.
func titleFor(n *oldNode, sameRole int) string {
	if n.role == "law-proof" {
		slug := strings.ReplaceAll(cycleSuffix.ReplaceAllString(strings.TrimPrefix(n.id, "prove-"), ""), "-", " ")
		return "Prove: " + slug
	}
	if n.role == "" {
		return capitalize(n.id)
	}
	title := capitalize(n.role)
	if sameRole > 1 {
		title += " [" + n.id + "]"
	}
	return title
}

// oldEdges returns one arrow from the last node of each step to the first node of the next
// step that has nodes. Nodes of one step have no arrows between them.
func oldEdges(nodes []NodeInfo) [][2]string {
	edges := [][2]string{}
	var prev *NodeInfo
	for _, step := range store.StepOrder {
		var first, last *NodeInfo
		for i := range nodes {
			if nodes[i].Step != string(step) {
				continue
			}
			if first == nil {
				first = &nodes[i]
			}
			last = &nodes[i]
		}
		if first == nil {
			continue
		}
		if prev != nil {
			edges = append(edges, [2]string{prev.ID, first.ID})
		}
		prev = last
	}
	return edges
}

// capitalize returns s with its first letter in upper case.
func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// str returns a text field of event data, or "" when it is missing.
func str(data map[string]any, key string) string {
	s, _ := data[key].(string)
	return s
}

// num returns a number field of event data, and whether it was there.
func num(data map[string]any, key string) (int, bool) {
	v, ok := data[key].(float64)
	return int(v), ok
}

// isDir reports whether path is an existing folder.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// isFile reports whether path is an existing file.
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
