package drive

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/store"
)

// factRecord is one fact of laws/facts.json. Raised says who raised the label from own to outside, and why. It is
// empty when the sources of the fact give the label.
type factRecord struct {
	Label  string `json:"label"`
	Raised string `json:"raised,omitempty"`
}

// factLabelsPath returns the path of the labels of the facts of a run.
func factLabelsPath(run store.Run) string {
	return filepath.Join(run.LawsDir(), "facts.json")
}

// loadFactLabels reads the labels of the facts by id. known is false when the run has none: its spec was written
// before the labels existed, and then no fact is checked.
func loadFactLabels(run store.Run) (labels map[string]factRecord, known bool, err error) {
	data, err := os.ReadFile(factLabelsPath(run))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]factRecord{}, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read the labels of the facts: %w", err)
	}
	labels = map[string]factRecord{}
	if err := json.Unmarshal(data, &labels); err != nil {
		return nil, false, fmt.Errorf("read the labels of the facts %s: %w", factLabelsPath(run), err)
	}
	return labels, true, nil
}

// saveFactLabels saves the labels of a new spec. Nobody lowers a label: a fact that was outside stays outside when
// its sources now say own. A fact that is not in the spec any more leaves the file.
func saveFactLabels(run store.Run, labels map[string]string) error {
	old, _, err := loadFactLabels(run)
	if err != nil {
		return err
	}
	next := map[string]factRecord{}
	for id, label := range labels {
		next[id] = factRecord{Label: label}
		if label == judge.LabelOwn && old[id].Label == judge.LabelOutside {
			next[id] = old[id]
		}
	}
	return writeJSON(factLabelsPath(run), next)
}

// raiseFactLabels raises facts from own to outside. The text of an item says why, and who says who raised it.
func raiseFactLabels(run store.Run, items []judge.Item, who string) error {
	if len(items) == 0 {
		return nil
	}
	labels, _, err := loadFactLabels(run)
	if err != nil {
		return err
	}
	for _, it := range items {
		if labels[it.ID].Label != judge.LabelOwn {
			continue
		}
		raised := who
		if it.Text != "" {
			raised += ": " + it.Text
		}
		labels[it.ID] = factRecord{Label: judge.LabelOutside, Raised: raised}
	}
	return writeJSON(factLabelsPath(run), labels)
}

// factIDs returns the ids of the labels in the order of their numbers.
func factIDs(labels map[string]factRecord) []string {
	ids := sortedKeys(labels)
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(len(a), len(b)) })
	return ids
}

// factsByLabel returns the ids of the facts with one label, in the order of their numbers.
func factsByLabel(run store.Run, label string) ([]string, error) {
	labels, _, err := loadFactLabels(run)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range factIDs(labels) {
		if labels[id].Label == label {
			out = append(out, id)
		}
	}
	return out, nil
}

// factRepo is a repo that a source of a fact can be in. folders has its worktree first, then its main checkout.
// tracked has the files that git tracks in the worktree.
type factRepo struct {
	name    string
	folders []string
	tracked map[string]bool
}

// factFiles finds the sources of facts. outside has the folders that the project config names as code from outside.
type factFiles struct {
	run     store.Run
	repos   []factRepo
	outside []string
}

// newFactFiles lists the repos where the sources of a fact can be. A workspace run can have no repo yet at the
// explore step: then each repo folder of the workspace counts.
func newFactFiles(run store.Run) (factFiles, error) {
	outside, err := gitx.ConfigOutside(run.Main)
	if err != nil {
		return factFiles{}, err
	}
	f := factFiles{run: run, outside: outside}
	add := func(name string, folders ...string) error {
		tracked, err := gitx.TrackedFiles(folders[0])
		if err != nil {
			return fmt.Errorf("list the files of %s: %w", folders[0], err)
		}
		f.repos = append(f.repos, factRepo{name: name, folders: folders, tracked: tracked})
		return nil
	}
	switch {
	case len(run.Repos) > 0:
		for _, rp := range run.Repos {
			if err := add(rp.Name, rp.Worktree, rp.Path); err != nil {
				return factFiles{}, err
			}
		}
	case run.Mode == "workspace":
		for _, name := range gitx.WorkspaceRepos(run.Main) {
			if err := add(name, filepath.Join(run.Main, name)); err != nil {
				return factFiles{}, err
			}
		}
	default:
		if err := add("", run.Worktree, run.Main); err != nil {
			return factFiles{}, err
		}
	}
	return f, nil
}

// label returns the label of a fact with these sources, and one problem for each source that is not there. The most
// strict source gives the label.
func (f factFiles) label(sources []judge.FactSource) (string, []string) {
	if len(sources) == 0 {
		return judge.LabelUnknown, nil
	}
	label := judge.LabelOwn
	var problems []string
	for _, s := range sources {
		one, problem := judge.LabelOutside, ""
		switch s.Kind {
		case judge.SourceFile:
			one, problem = f.fileLabel(s.Text)
		case judge.SourceCommit:
			one, problem = f.commitLabel(s.Text)
		case judge.SourceNone:
			one = judge.LabelUnknown
		}
		if problem != "" {
			// A fact can name one file for more than one line. The problem of the file is told once.
			if !slices.Contains(problems, problem) {
				problems = append(problems, problem)
			}
			continue
		}
		label = judge.StricterLabel(label, one)
	}
	return label, problems
}

// fileLabel returns the label of a file, or a problem text. A file that git tracks in a repo is own. Every other
// file that is there is outside: a file that git does not track, such as a library folder, a reference of the run, and
// a file of another repo.
func (f factFiles) fileLabel(file string) (string, string) {
	missing := file + " is not there: write the full path of the file, from the root of its repo"
	if len(f.repos) > 1 {
		missing += ", and start it with the name of the repo"
	}
	clean := filepath.Clean(file)
	if filepath.IsAbs(clean) {
		for _, r := range f.repos {
			for _, folder := range r.folders {
				if folder == "" || !within(folder, clean) {
					continue
				}
				rel, err := filepath.Rel(folder, clean)
				if err != nil {
					continue
				}
				if label := f.labelIn(r, rel); label != "" {
					return label, ""
				}
			}
		}
		if isLawFile(clean) {
			return judge.LabelOutside, ""
		}
		return "", missing
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", file + " leaves the repo: write the full path of the file, from the root of its repo"
	}
	repos, rels := f.repos, []string{clean}
	if first, rest, ok := strings.Cut(clean, string(filepath.Separator)); ok {
		for _, r := range f.repos {
			if r.name == first {
				repos, rels = []factRepo{r}, []string{rest, clean}
				break
			}
		}
	}
	label := ""
	for _, r := range repos {
		// A path with no repo name can be in more than one repo. The most strict of them gives the label.
		if one := f.labelIn(r, rels...); one != "" {
			label = judge.StricterLabel(label, one)
		}
	}
	if label != "" {
		return label, ""
	}
	for _, root := range []string{f.run.Dir, f.run.Main} {
		if isLawFile(filepath.Join(root, clean)) {
			return judge.LabelOutside, ""
		}
	}
	return "", missing
}

// labelIn looks for a file in one repo under each of the paths. It returns "" when the repo does not have it.
func (f factFiles) labelIn(r factRepo, rels ...string) string {
	for _, rel := range rels {
		if !r.tracked[filepath.ToSlash(rel)] {
			continue
		}
		for _, folder := range f.outside {
			folder = filepath.Clean(folder)
			if within(folder, rel) || within(folder, filepath.Join(r.name, rel)) {
				return judge.LabelOutside
			}
		}
		return judge.LabelOwn
	}
	for _, rel := range rels {
		for _, folder := range r.folders {
			if folder != "" && isLawFile(filepath.Join(folder, rel)) {
				return judge.LabelOutside
			}
		}
	}
	return ""
}

// commitLabel returns own for a commit of a repo of the run, and a problem text for every other hash.
func (f factFiles) commitLabel(hash string) (string, string) {
	for _, r := range f.repos {
		if _, err := gitx.Git(r.folders[0], "cat-file", "-e", hash+"^{commit}"); err == nil {
			return judge.LabelOwn, ""
		}
	}
	return "", "commit " + hash + " is in no repo of the run"
}

// labelFacts reads the facts of a spec and gives each one its label. A problem means that the spec is refused: a fact
// with no source that the program can read and find.
func labelFacts(run store.Run, spec string) (map[string]string, []string, error) {
	facts, problems := judge.ParseFacts(spec)
	files, err := newFactFiles(run)
	if err != nil {
		return nil, nil, err
	}
	labels := map[string]string{}
	for _, fact := range facts {
		label, missing := files.label(fact.Sources)
		for _, m := range missing {
			problems = append(problems, "fact "+fact.ID+": "+m)
		}
		labels[fact.ID] = label
	}
	return labels, problems, nil
}

// factProblemText joins the problems of facts, and ends with the forms of a source.
func factProblemText(problems []string) string {
	return strings.Join(problems, "; ") + ". " + judge.FactSourceForms
}

// factRepairs returns the problems of the facts of the spec as it is now. A run with no spec yet has none.
func factRepairs(run store.Run) ([]string, error) {
	spec, err := readOptional(run.SpecPath())
	if err != nil || strings.TrimSpace(spec) == "" {
		return nil, err
	}
	_, problems, err := labelFacts(run, spec)
	return problems, err
}

// lawRisks returns the risk lines of laws.md. lawsAndTests reports a line that has a bad form.
func lawRisks(run store.Run) ([]judge.Item, error) {
	text, err := readOptional(lawsMdPath(run))
	if err != nil {
		return nil, err
	}
	risks, _ := judge.ParseRisks(text)
	return risks, nil
}

// factPlaceProblems checks that each fact that the code of the run cannot show ends in a line of laws.md: an outside
// fact in a law, a test, or a risk, and an unknown fact in a test or a risk. It also checks that each fact id of
// laws.md is in the spec. A run with no labels is not checked.
func factPlaceProblems(run store.Run, laws []judge.Law, tests []judge.TestLine) ([]string, error) {
	labels, known, err := loadFactLabels(run)
	if err != nil || !known {
		return nil, err
	}
	risks, err := lawRisks(run)
	if err != nil {
		return nil, err
	}
	inLaw, checked := map[string]bool{}, map[string]bool{}
	var named []string
	for _, l := range laws {
		for _, id := range l.Rules {
			inLaw[id] = true
			named = append(named, id)
		}
	}
	for _, t := range tests {
		for _, id := range t.IDs() {
			checked[id] = true
			named = append(named, id)
		}
	}
	for _, r := range risks {
		checked[r.ID] = true
		named = append(named, r.ID)
	}
	var problems []string
	for _, id := range factIDs(labels) {
		switch label := labels[id].Label; {
		case label == judge.LabelOwn || checked[id]:
			continue
		case label == judge.LabelUnknown:
			problems = append(problems, fmt.Sprintf("fact %s has no source and no line: name it in a test line, or in a line under ## Risks", id))
		case !inLaw[id]:
			problems = append(problems, fmt.Sprintf("fact %s comes from outside and has no line: name it in a law line, in a test line, or in a line under ## Risks", id))
		}
	}
	for _, id := range named {
		if _, ok := labels[id]; judge.IsFactID(id) && !ok {
			problems = append(problems, fmt.Sprintf("laws.md names fact %s, and SPEC.md has no such fact", id))
		}
	}
	return problems, nil
}

// writeAcceptedRisks makes these risks the accepted risks about facts in SPEC.md. It writes nothing when they are
// there already.
func writeAcceptedRisks(run store.Run, risks []judge.Item) error {
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	next := judge.WithAcceptedRisks(spec, risks)
	if next == spec {
		return nil
	}
	return writeText(run.SpecPath(), next)
}

// keepReviewRisks makes the risks of the reviews in SPEC.md the ones of this earlier spec. Only forge resume --accept
// adds one, so no agent can add, change, or drop such a line.
func keepReviewRisks(run store.Run, before string) error {
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	risks := judge.ReviewRisksOf(before)
	if slices.Equal(risks, judge.ReviewRisksOf(spec)) {
		return nil
	}
	return writeText(run.SpecPath(), judge.WithReviewRisks(spec, risks))
}

// restoreAcceptedRisks puts the accepted risks of SPEC.md back as they were at the start of the laws try. The laws
// agent may change decision lines of the spec, but only the user accepts a risk.
func restoreAcceptedRisks(run store.Run, n int) error {
	if !exists(specBeforeLawsPath(run, n)) {
		return nil
	}
	before, err := readOptional(specBeforeLawsPath(run, n))
	if err != nil {
		return err
	}
	if err := keepReviewRisks(run, before); err != nil {
		return err
	}
	return writeAcceptedRisks(run, judge.AcceptedRisks(before))
}

// keepAcceptedRisks puts the accepted risks of the spec before the explore node back into the new spec, for each
// fact that is still there, and each risk of a review. So the user accepts a risk once.
func keepAcceptedRisks(run store.Run, before string, labels map[string]string) error {
	var keep []judge.Item
	for _, r := range judge.AcceptedRisks(before) {
		if _, ok := labels[r.ID]; ok {
			keep = append(keep, r)
		}
	}
	if err := keepReviewRisks(run, before); err != nil {
		return err
	}
	return writeAcceptedRisks(run, keep)
}

// auditedFacts returns the facts of the spec as the audit reads them, or "" for a run with no labels. The audit reads
// the facts, so changed facts need a new audit.
func auditedFacts(run store.Run) (string, error) {
	_, known, err := loadFactLabels(run)
	if err != nil || !known {
		return "", err
	}
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return "", err
	}
	body, _ := judge.Section(spec, "Facts")
	return body, nil
}

// RaiseFacts raises the label of facts from own to outside for the user. The model node and the laws node run again,
// as after a note of the user, so that each fact gets its line. note can be empty. It does not start a driver.
func RaiseFacts(run store.Run, ids []string, note string) error {
	labels, known, err := loadFactLabels(run)
	if err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("the facts of the run have no labels yet: the next explore step sets them")
	}
	items := make([]judge.Item, 0, len(ids))
	for _, id := range ids {
		rec, ok := labels[id]
		if !ok {
			return fmt.Errorf("SPEC.md has no fact %s", id)
		}
		if rec.Label != judge.LabelOwn {
			return fmt.Errorf("fact %s already has the label %s", id, rec.Label)
		}
		items = append(items, judge.Item{ID: id})
	}
	text := fmt.Sprintf("The user raised the label of %s to outside: the code of the run cannot show it. Give each of these facts a law line, a test line, or a risk line.", strings.Join(ids, ", "))
	if note != "" {
		text = note + "\n" + text
	}
	if err := ResumeWithNote(run, text); err != nil {
		return err
	}
	return raiseFactLabels(run, items, "the user")
}
