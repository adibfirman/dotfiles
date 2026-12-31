package drive

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// auditRecord is laws/audit.json: the model that the last audit read, and the findings that it left open. Model is
// a hash of MODEL.bend and model.md. Each finding is one line "kind | name | path:line | value".
type auditRecord struct {
	Model    string   `json:"model"`
	Findings []string `json:"findings"`
}

// auditRecordPath returns the path of the audit record of a run.
func auditRecordPath(run store.Run) string {
	return filepath.Join(run.LawsDir(), "audit.json")
}

// modelHash returns one hash of MODEL.bend and model.md of the run, and of the commit of each repo at the start of
// the round. A round that starts on other code has another hash, also when the model is the same. The facts of the
// spec are part of it, because the audit reads them too.
func modelHash(run store.Run, r store.Round) (string, error) {
	model, err := readOptional(filepath.Join(run.LawsDir(), "MODEL.bend"))
	if err != nil {
		return "", err
	}
	mapText, err := readOptional(modelMapPath(run))
	if err != nil {
		return "", err
	}
	repos := make([]string, 0, len(r.BaseCommits))
	for name := range r.BaseCommits {
		repos = append(repos, name)
	}
	sort.Strings(repos)
	text := model + "\x00" + mapText
	for _, name := range repos {
		text += "\x00" + name + "=" + r.BaseCommits[name]
	}
	facts, err := auditedFacts(run)
	if err != nil {
		return "", err
	}
	if facts != "" {
		text += "\x00facts=" + facts
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:]), nil
}

// loadAudit reads the audit record of a run. A run with no audit yet has an empty record.
func loadAudit(run store.Run) (auditRecord, error) {
	data, err := os.ReadFile(auditRecordPath(run))
	if errors.Is(err, fs.ErrNotExist) {
		return auditRecord{}, nil
	}
	if err != nil {
		return auditRecord{}, fmt.Errorf("read the audit record: %w", err)
	}
	var rec auditRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return auditRecord{}, fmt.Errorf("read the audit record %s: %w", auditRecordPath(run), err)
	}
	return rec, nil
}

// auditUpToDate reports whether the last audit read the model and the map as they are now, on the code that the
// round started with. Then a new audit would read the same text, so the audit node needs no agent.
func auditUpToDate(run store.Run, r store.Round) (bool, error) {
	rec, err := loadAudit(run)
	if err != nil || rec.Model == "" {
		return false, err
	}
	hash, err := modelHash(run, r)
	if err != nil {
		return false, err
	}
	return rec.Model == hash, nil
}

// codeLineProblem checks a file and a line of the code. The file must be in a worktree of a repo of the run, and the
// line must be in the file. It returns the problem text, or "".
func codeLineProblem(run store.Run, file string, line int) string {
	path, problem := lawFilePath(run, file)
	if problem != "" {
		return fmt.Sprintf("%s, and %s", file, problem)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("%s:%d, and that file is not there", file, line)
	}
	if n := lineCount(data); line > n {
		return fmt.Sprintf("%s:%d, and that file has only %d lines", file, line, n)
	}
	return ""
}

// checkAudit checks the output of an audit: the section Findings, the form of each line, and the place in the code
// that each finding names.
func checkAudit(run store.Run, text string) (string, error) {
	findings, problems := judge.ParseAudit(text)
	for _, f := range findings {
		if p := codeLineProblem(run, f.File, f.Line); p != "" {
			problems = append(problems, fmt.Sprintf("Findings: %s names %s", f.Name, p))
		}
	}
	_, bad, err := raisedFacts(run, text)
	if err != nil {
		return "", err
	}
	return strings.Join(append(problems, bad...), "; "), nil
}

// raisedFacts reads the facts that an audit raises. An audit of a run with no own fact has no such section.
func raisedFacts(run store.Run, text string) ([]judge.Item, []string, error) {
	own, err := factsByLabel(run, judge.LabelOwn)
	if err != nil || len(own) == 0 {
		return nil, nil, err
	}
	raised, problems := judge.ParseRaised(text, own)
	return raised, problems, nil
}

// afterAudit runs after an audit pass whose output passed the check. It keeps the findings with the hash of the
// model. With a finding, and below the limit of audit passes of the loops file, the model node and the audit node
// run again. At the limit the round goes on, and the proposal of the laws shows the open findings. An audit node
// that needed no agent has no output, and changes nothing here.
func afterAudit(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	raised, _, err := raisedFacts(*run, text)
	if err != nil {
		return err
	}
	if err := raiseFactLabels(*run, raised, "the audit"); err != nil {
		return err
	}
	for _, f := range raised {
		if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("the audit raised the label of fact %s to %s: %s", f.ID, judge.LabelOutside, f.Text)); err != nil {
			return err
		}
	}
	findings, _ := judge.ParseAudit(text)
	hash, err := modelHash(*run, *r)
	if err != nil {
		return err
	}
	lines := make([]string, 0, len(findings))
	for _, f := range findings {
		lines = append(lines, f.Text())
	}
	if err := writeJSON(auditRecordPath(*run), auditRecord{Model: hash, Findings: lines}); err != nil {
		return err
	}
	node := r.Node(id)
	node.Passes++
	if len(findings) == 0 {
		return nil
	}
	limit := d.loops().Audit.Rounds
	if node.Passes >= limit {
		return logLine(run, d, r.N, id, "notice", fmt.Sprintf("the audit has %d open findings after pass %d of %d: the round goes on, and the proposal of the laws shows them", len(findings), node.Passes, limit))
	}
	if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("the audit has %d findings in pass %d of %d: the model node runs again", len(findings), node.Passes, limit)); err != nil {
		return err
	}
	if err := bump(run, d, r, "model"); err != nil {
		return err
	}
	return bump(run, d, r, id)
}

// buildAudit builds the audit task. It names the findings of the audit before it, so that the agent checks each one
// again.
func buildAudit(run store.Run, r store.Round, node store.Node, limit int) (string, error) {
	rec, err := loadAudit(run)
	if err != nil {
		return "", err
	}
	var folders []string
	for _, rp := range run.Repos {
		folders = append(folders, rp.Worktree)
	}
	own, err := factsByLabel(run, judge.LabelOwn)
	if err != nil {
		return "", err
	}
	return tasks.Audit(tasks.AuditInput{
		OwnFacts:    own,
		SpecPath:    run.SpecPath(),
		ModelPath:   filepath.Join(run.LawsDir(), "MODEL.bend"),
		MapPath:     modelMapPath(run),
		OutputPath:  run.OutPath(r.N, node.ID),
		CodeFolders: folders,
		Earlier:     rec.Findings,
		Pass:        node.Passes + 1,
		Limit:       limit,
	}), nil
}
