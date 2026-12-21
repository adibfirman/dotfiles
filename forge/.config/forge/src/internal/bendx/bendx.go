// Package bendx runs the Bend checks of the verify phase and names the result of each law proof.
// The agent only claims a result. This package reads the real result from Bend's output and from the files.
package bendx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// bendTimeout stops a Bend run that hangs. A proof can be slow, so the limit is generous.
const bendTimeout = 10 * time.Minute

// Exec runs the Bend binary in dir with args. It returns the exit code and the output.
type Exec func(dir string, args ...string) (code int, output string)

// Checker runs the Bend and fast-check PBT checks. A nil Exec runs the real Bend binary.
type Checker struct {
	Exec Exec
	// PBT runs the property-based check of one law. Nil runs the real fast-check runner via RunPBT.
	PBT func(lawsDir, slug string) (PBTResult, error)
	// NodePath is the PATH used to locate node and npm for RunPBT.
	NodePath string
	// FastCheckRoot overrides the global npm node_modules folder for tests.
	FastCheckRoot string
	// PBTMinRuns overrides MinPBTRuns (1000) when positive.
	PBTMinRuns int
}

// Problem is one law that the laws step refuses. Text says why, in plain English.
type Problem struct{ Slug, Text string }

// Hash holds the sha256 hex of the model, the laws, and the proof of one law. The proof is empty when the file is missing.
type Hash struct{ Model, Laws, Proof string }

// UnverifiedDetail is the Detail of an unverified result. A proof node written before the unverified count keeps
// this text in LastError when its last failed try was an unverified result.
const UnverifiedDetail = "Bend could not verify the law"

// Result is the named outcome of one law proof. Kind is proved, counterexample, untestable, unverified, or failed.
// UseCase holds the text of the "## Use case" section for a counterexample or an untestable law.
// PBTRuns holds the verified fast-check run count for an unverified result.
type Result struct {
	Kind    string
	Detail  string
	UseCase string
	PBTRuns int
}

// Verdict runs `bend PROOF.bend --verdict` in dir, saves the full output to dir/bend.out, and names the result.
// It returns PASS, FAIL, or ERROR, and the last 25 lines of the output.
func (c Checker) Verdict(dir string) (verdict string, tail string, err error) {
	if _, statErr := os.Stat(filepath.Join(dir, "PROOF.bend")); statErr != nil {
		return "", "", fmt.Errorf("%s has no PROOF.bend: %w", dir, statErr)
	}
	_, out := c.run(dir, "PROOF.bend", "--verdict")
	if writeErr := os.WriteFile(filepath.Join(dir, "bend.out"), []byte(out), 0o644); writeErr != nil {
		return "", "", fmt.Errorf("save bend.out in %s: %w", dir, writeErr)
	}
	return verdictOfOutput(out), lastLines(out, 25), nil
}

// LawsAccepted runs `bend LAWS.bend` in dir. Bend accepts the file when it exits 0 or when its only error is the open-law count.
// It returns the last 5 non-empty lines of the output, joined with " | ".
func (c Checker) LawsAccepted(dir string) (ok bool, tail string) {
	if _, err := os.Stat(filepath.Join(dir, "LAWS.bend")); err != nil {
		return false, "LAWS.bend is missing"
	}
	code, out := c.run(dir, "LAWS.bend")
	return code == 0 || onlyTodoError(out), tailJoined(out, 5)
}

// ModelAccepted runs `bend MODEL.bend --check-only` in dir. Bend accepts the model when its output says that all
// proofs check and none fails. It returns the last 5 non-empty lines of the output, joined with " | ".
func (c Checker) ModelAccepted(dir string) (ok bool, tail string) {
	if _, err := os.Stat(filepath.Join(dir, "MODEL.bend")); err != nil {
		return false, "MODEL.bend is missing"
	}
	_, out := c.run(dir, "MODEL.bend", "--check-only")
	return verdictOfOutput(out) == "PASS", tailJoined(out, 5)
}

// CheckLaws checks each law of slugs, in order, and returns the laws that fail. A law fails when its file is missing,
// it uses no def of the model, it uses an invariant of the model that is always true, or Bend rejects it.
func (c Checker) CheckLaws(lawsDir string, slugs []string) []Problem {
	model, modelErr := os.ReadFile(filepath.Join(lawsDir, "MODEL.bend"))
	var out []Problem
	for _, slug := range slugs {
		if p, bad := c.checkLaw(lawsDir, slug, string(model), modelErr); bad {
			out = append(out, p)
		}
	}
	return out
}

// checkLaw runs the four checks of one law. It returns the first problem and true, or false when the law passes.
func (c Checker) checkLaw(lawsDir, slug, model string, modelErr error) (Problem, bool) {
	lawDir := filepath.Join(lawsDir, slug)
	lawText, err := os.ReadFile(filepath.Join(lawDir, "LAWS.bend"))
	if err != nil {
		return Problem{slug, fmt.Sprintf("laws/%s/LAWS.bend is missing", slug)}, true
	}
	if modelErr != nil {
		return Problem{slug, "MODEL.bend is missing"}, true
	}
	uses := UsedInvariantNames(string(lawText))
	if len(uses) == 0 {
		return Problem{slug, fmt.Sprintf("law %s uses no def of the model: use the model as M.<name>", slug)}, true
	}
	for _, name := range uses {
		if IsConstantTrue(DefLines(model, name)) {
			return Problem{slug, fmt.Sprintf("the invariant %s is always true, so law %s tests nothing: make it read the state", name, slug)}, true
		}
	}
	if ok, tail := c.LawsAccepted(lawDir); !ok {
		return Problem{slug, fmt.Sprintf("Bend rejects laws/%s/LAWS.bend: %s", slug, tail)}, true
	}
	return Problem{}, false
}

// Hashes returns the sha256 of the shared model, of the law, and of the proof of one law.
// The model and the law must exist. The proof is empty when PROOF.bend is missing.
func Hashes(lawsDir, slug string) (Hash, error) {
	model, err := fileSHA(filepath.Join(lawsDir, "MODEL.bend"))
	if err != nil {
		return Hash{}, fmt.Errorf("hash MODEL.bend: %w", err)
	}
	laws, err := fileSHA(filepath.Join(lawsDir, slug, "LAWS.bend"))
	if err != nil {
		return Hash{}, fmt.Errorf("hash %s/LAWS.bend: %w", slug, err)
	}
	proof, err := optionalSHA(filepath.Join(lawsDir, slug, "PROOF.bend"))
	if err != nil {
		return Hash{}, fmt.Errorf("hash %s/PROOF.bend: %w", slug, err)
	}
	return Hash{Model: model, Laws: laws, Proof: proof}, nil
}

// NeedsProof returns the slugs whose law needs a proof run. That is a law that is not stored, a law whose model or
// laws changed, and a law whose PROOF.bend is missing or changed.
func NeedsProof(lawsDir string, slugs []string, proved map[string]Hash) []string {
	var out []string
	for _, slug := range slugs {
		now, err := Hashes(lawsDir, slug)
		old, stored := proved[slug]
		if err != nil || !stored || now.Proof == "" || now.Model != old.Model || now.Laws != old.Laws || now.Proof != old.Proof {
			out = append(out, slug)
		}
	}
	return out
}

// JudgeProof names the result of the proof of one law. atLaws holds the hashes taken when the laws step ended.
// A changed model or law file fails the proof.
func (c Checker) JudgeProof(lawsDir, slug string, atLaws Hash) Result {
	lawDir := filepath.Join(lawsDir, slug)
	now, err := Hashes(lawsDir, slug)
	if err != nil {
		return failed(fmt.Sprintf("cannot hash the files: %v", err))
	}
	if now.Model != atLaws.Model {
		return failed("MODEL.bend changed after the laws node")
	}
	if now.Laws != atLaws.Laws {
		return failed("LAWS.bend changed after the laws node")
	}
	raw, err := os.ReadFile(filepath.Join(lawDir, "result.md"))
	if err != nil {
		return failed("result.md is missing")
	}
	text := string(raw)
	verdict := verdictOf(text, "VERDICT", "PASS", "COUNTEREXAMPLE", "UNVERIFIED", "UNTESTABLE")
	mutation := verdictOf(text, "MUTATION", "caught", "not caught", "n/a")
	if verdict == "" || mutation == "" {
		return failed("result.md has no VERDICT or no MUTATION line")
	}
	switch verdict {
	case "UNVERIFIED":
		// The agent says Bend could not verify the law. Require PROOF.bend and a verified fast-check run
		// of at least MinPBTRuns passing inputs on the compiled model before accepting UNVERIFIED.
		if !exists(filepath.Join(lawDir, "PROOF.bend")) {
			return failed("PROOF.bend is missing")
		}
		pbt, err := c.runPBT(lawsDir, slug)
		if err != nil {
			return failed("pbt check failed before UNVERIFIED: " + err.Error())
		}
		if !pbt.Passed {
			for _, r := range pbt.Runs {
				if r.Failed {
					return failed(fmt.Sprintf("pbt.mjs found a counterexample (seed %d, path %s): encode it in cex/LAWS.bend and cex/PROOF.bend and end with VERDICT: COUNTEREXAMPLE", r.Seed, r.CounterexamplePath))
				}
			}
			return failed("pbt.mjs did not pass: " + pbt.Error)
		}
		minRuns := c.PBTMinRuns
		if minRuns <= 0 {
			minRuns = MinPBTRuns
		}
		if pbt.NumRuns < minRuns {
			return failed(fmt.Sprintf("pbt.mjs ran only %d times, need at least %d passing runs before UNVERIFIED", pbt.NumRuns, minRuns))
		}
		return Result{Kind: "unverified", Detail: UnverifiedDetail, PBTRuns: pbt.NumRuns}
	case "UNTESTABLE":
		return c.judgeUntestable(lawDir, mutation, text)
	case "PASS":
		return c.judgePass(lawsDir, lawDir, mutation, now.Model)
	default:
		return c.judgeCounterexample(lawDir, text)
	}
}

// judgeUntestable accepts an untestable law only as a counterexample or as a proof that no mutant can break.
func (c Checker) judgeUntestable(lawDir, mutation, text string) Result {
	if v, _, err := c.Verdict(filepath.Join(lawDir, "cex")); err == nil && v == "PASS" {
		return Result{Kind: "counterexample", UseCase: useCase(text)}
	}
	if mutation != "not caught" {
		return failed("an UNTESTABLE result needs MUTATION: not caught")
	}
	if !exists(filepath.Join(lawDir, "PROOF.bend")) {
		return failed("PROOF.bend is missing")
	}
	if v, _, err := c.Verdict(lawDir); err != nil || v != "PASS" {
		return failed("Bend does not confirm the proof of the law folder for UNTESTABLE")
	}
	return Result{Kind: "untestable", UseCase: useCase(text)}
}

// judgePass checks that the proof passes on the model, and that the same law and the same proof fail on the mutant
// model. The program makes the copy of the law and the proof itself, so the agent cannot change them for the mutant.
func (c Checker) judgePass(lawsDir, lawDir, mutation, modelSHA string) Result {
	if mutation == "not caught" {
		return failed("the mutant was not caught, so the model is vacuous")
	}
	if mutation != "caught" {
		return failed("a PASS needs MUTATION: caught")
	}
	mutantDir := filepath.Join(lawDir, "mutant")
	mutantModelSHA, err := optionalSHA(filepath.Join(mutantDir, "MODEL.bend"))
	if err != nil {
		return failed(fmt.Sprintf("hash mutant/MODEL.bend: %v", err))
	}
	if mutantModelSHA == "" {
		return failed("mutant/MODEL.bend is missing")
	}
	if mutantModelSHA == modelSHA {
		return failed("the mutant model equals the model")
	}
	if !exists(filepath.Join(lawDir, "PROOF.bend")) {
		return failed("PROOF.bend is missing")
	}
	if msg := mutantKeepsTypes(lawsDir, mutantDir); msg != "" {
		return failed(msg)
	}
	if v, _, err := c.Verdict(lawDir); err != nil || v != "PASS" {
		return failed("Bend does not confirm the PASS verdict for PROOF.bend")
	}
	if ok, tail := c.ModelAccepted(mutantDir); !ok {
		return failed("Bend rejects mutant/MODEL.bend: " + tail)
	}
	checkDir, err := copyLawToMutant(lawDir, mutantDir)
	if err != nil {
		return failed(fmt.Sprintf("copy the law and the proof to mutant/check: %v", err))
	}
	if ok, tail := c.LawsAccepted(checkDir); !ok {
		return failed("the law does not fit the mutant model, so the mutant changed more than a rule: " + tail)
	}
	v, _, err := c.Verdict(checkDir)
	switch {
	case err != nil || v == "ERROR":
		return failed("Bend gives no verdict for the law and the proof on the mutant model")
	case v == "PASS":
		return failed("the law and its proof still pass on the mutant model, so the mutant is not caught")
	}
	return Result{Kind: "proved"}
}

// mutantKeepsTypes returns the reason the mutant is not a fair test, or "" when it is. The mutant must keep every
// type of the model as it is: it changes a rule of a def, not the shape of the data.
func mutantKeepsTypes(lawsDir, mutantDir string) string {
	model := readOrEmpty(filepath.Join(lawsDir, "MODEL.bend"))
	mutant := readOrEmpty(filepath.Join(mutantDir, "MODEL.bend"))
	if typeText(model) != typeText(mutant) {
		return "the mutant changed a type of the model: change one rule of a def, and keep every type as it is"
	}
	return ""
}

// typeText returns the lines of every top-level type block of a Bend text, without comments and without empty lines.
// A type block starts at a line that begins with "type " and ends at the next line that is not indented.
func typeText(text string) string {
	var out []string
	inType := false
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(stripComment(raw), " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.TrimLeft(line, " \t") == line {
			inType = strings.HasPrefix(line, "type ")
		}
		if inType {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// copyLawToMutant copies LAWS.bend and PROOF.bend of the law folder, byte for byte, to mutant/check. In that folder
// the import ../MODEL.bend names the mutant model. An older copy is removed first. It returns the folder.
func copyLawToMutant(lawDir, mutantDir string) (string, error) {
	checkDir := filepath.Join(mutantDir, "check")
	if err := os.RemoveAll(checkDir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(checkDir, 0o755); err != nil {
		return "", err
	}
	for _, name := range []string{"LAWS.bend", "PROOF.bend"} {
		data, err := os.ReadFile(filepath.Join(lawDir, name))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(checkDir, name), data, 0o644); err != nil {
			return "", err
		}
	}
	return checkDir, nil
}

// judgeCounterexample accepts a counterexample when result.md has a use case and Bend passes the proof in cex/.
func (c Checker) judgeCounterexample(lawDir, text string) Result {
	uc, found := useCaseSection(text)
	if !found {
		return failed("result.md has no ## Use case section")
	}
	if !exists(filepath.Join(lawDir, "cex", "PROOF.bend")) {
		return failed("cex/ has no PROOF.bend")
	}
	if v, _, err := c.Verdict(filepath.Join(lawDir, "cex")); err != nil || v != "PASS" {
		return failed("Bend does not confirm the counterexample in cex/")
	}
	return Result{Kind: "counterexample", UseCase: uc}
}

// run calls the Exec of the checker, or the real Bend binary when none is set.
func (c Checker) run(dir string, args ...string) (int, string) {
	if c.Exec != nil {
		return c.Exec(dir, args...)
	}
	return realExec(dir, args...)
}

// realExec runs the Bend binary in dir with a 10 minute limit. It returns stdout, then stderr.
func realExec(dir string, args ...string) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), bendTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bendBin(), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "BEND_NO_TELEMETRY=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		code = 1
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() > 0 {
			code = ee.ExitCode()
		}
	}
	return code, stdout.String() + stderr.String()
}

// bendBin finds the Bend binary: $FORGE_BEND, then the installer's place, then bend on PATH.
func bendBin() string {
	if p := os.Getenv("FORGE_BEND"); p != "" && exists(p) {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".bend", "bin", "bend"); exists(p) {
			return p
		}
	}
	return "bend"
}

// verdictOfOutput names the output of `bend PROOF.bend --verdict`. A failed proof wins over a passed one.
func verdictOfOutput(out string) string {
	switch {
	case strings.Contains(out, "SOME PROOFS FAIL"):
		return "FAIL"
	case strings.Contains(out, "ALL PROOFS CHECK"):
		return "PASS"
	default:
		return "ERROR"
	}
}

var todoError = regexp.MustCompile(`^Error: \d+ TODO found\.$`)

// onlyTodoError reports whether the only `Error:` line of the output is the open-law count.
func onlyTodoError(out string) bool {
	var errs []string
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "Error:") {
			errs = append(errs, t)
		}
	}
	return len(errs) == 1 && todoError.MatchString(errs[0])
}

// stripComment removes a Bend comment, which starts at the first #.
func stripComment(line string) string {
	if i := strings.Index(line, "#"); i >= 0 {
		return line[:i]
	}
	return line
}

var invariantUse = regexp.MustCompile(`\bM\.([a-z][A-Za-z0-9_]*)\b`)

// UsedInvariantNames returns the defs of the model that a law uses as M.<name>, in order of first use.
// Comments do not count. The names run, init, and step count too: a law file can hold its own invariant def and
// use the model only through them.
func UsedInvariantNames(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		for _, m := range invariantUse.FindAllStringSubmatch(stripComment(line), -1) {
			name := m[1]
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// DefLines returns the lines of the top-level def called name, without comments. It returns nil when there is no such def.
// The def ends at the first line that is not indented and not empty. A comment-only line does not end it.
func DefLines(text, name string) []string {
	lines := strings.Split(text, "\n")
	defStart := regexp.MustCompile(`^def ` + regexp.QuoteMeta(name) + `\b`)
	start := -1
	for i, l := range lines {
		if defStart.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return nil
	}
	out := []string{stripComment(lines[start])}
	for _, l := range lines[start+1:] {
		if strings.HasPrefix(strings.TrimLeft(l, " \t"), "#") {
			continue
		}
		if strings.TrimSpace(l) != "" && strings.TrimLeft(l, " \t") == l {
			break
		}
		out = append(out, stripComment(l))
	}
	return out
}

var boolReturn = regexp.MustCompile(`->\s*Bool\s*:`)

// IsConstantTrue reports whether a def returns Bool and its body is only `True{}`. Comments and empty lines do not count.
// This covers only the one-line True{} body. Other always-true forms are caught later by the mutant check.
func IsConstantTrue(lines []string) bool {
	if len(lines) == 0 || !boolReturn.MatchString(lines[0]) {
		return false
	}
	var body []string
	for _, l := range lines[1:] {
		if t := strings.TrimSpace(stripComment(l)); t != "" {
			body = append(body, t)
		}
	}
	return len(body) == 1 && body[0] == "True{}"
}

// ConstantInvariants maps each always-true invariant that the laws use to the first law slug that uses it.
// The laws are read in sorted slug order.
func ConstantInvariants(model string, laws map[string]string) map[string]string {
	slugs := make([]string, 0, len(laws))
	for s := range laws {
		slugs = append(slugs, s)
	}
	sort.Strings(slugs)
	out := map[string]string{}
	seen := map[string]bool{}
	for _, slug := range slugs {
		for _, name := range UsedInvariantNames(laws[slug]) {
			if seen[name] {
				continue
			}
			seen[name] = true
			if IsConstantTrue(DefLines(model, name)) {
				out[name] = slug
			}
		}
	}
	return out
}

var (
	defName         = regexp.MustCompile(`^def ([A-Za-z_][A-Za-z0-9_.]*)`)
	typeName        = regexp.MustCompile(`^type ([A-Za-z_][A-Za-z0-9_.]*)`)
	constructorName = regexp.MustCompile(`^[ \t]+([A-Z][A-Za-z0-9_]*)\{`)
	unsafeMark      = regexp.MustCompile(`@unsafe\b`)
	unsafeDef       = regexp.MustCompile(`^def\s+[A-Za-z_][A-Za-z0-9_.]*\?\s*\(`)
	importLine      = regexp.MustCompile(`^\s*import\s`)
	floatType       = regexp.MustCompile(`\bF32\b`)
)

// DefNames returns the names of the top-level defs of a Bend text, in file order. Comments do not count.
func DefNames(text string) []string {
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		if m := defName.FindStringSubmatch(stripComment(raw)); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// Constructors returns the constructors of every top-level type of a Bend text, as Type.Constructor, in file order.
// A constructor is an indented line of a type block that starts with a capital letter and has a brace.
func Constructors(text string) []string {
	var out []string
	current := ""
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(stripComment(raw), " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.TrimLeft(line, " \t") == line {
			current = ""
			if m := typeName.FindStringSubmatch(line); m != nil {
				current = m[1]
			}
			continue
		}
		if current == "" {
			continue
		}
		if m := constructorName.FindStringSubmatch(line); m != nil {
			out = append(out, current+"."+m[1])
		}
	}
	return out
}

// ModelProblems returns the problems of a model text that the program refuses with no Bend run: a def marked
// @unsafe or written as `def name?(`, which is outside the proof guarantees, the float type F32, which is wrong for
// an amount or a count, and an import other than `import Base`. The program runs the compiled model, so a model
// never imports another module or host code. Comments do not count.
func ModelProblems(text string) []string {
	hasUnsafe, hasFloat, hasImport := false, false, false
	for _, raw := range strings.Split(text, "\n") {
		line := stripComment(raw)
		hasUnsafe = hasUnsafe || unsafeMark.MatchString(line) || unsafeDef.MatchString(line)
		hasFloat = hasFloat || floatType.MatchString(line)
		hasImport = hasImport || (importLine.MatchString(line) && strings.TrimSpace(line) != "import Base")
	}
	var problems []string
	if hasUnsafe {
		problems = append(problems, "the model has @unsafe, or its short form `def name?(`: such a def is outside the proof guarantees")
	}
	if hasFloat {
		problems = append(problems, "the model has the float type F32: use Nat or U32 for an amount or a count")
	}
	if hasImport {
		problems = append(problems, "the model has an import other than `import Base`: a model is one file of pure defs, and it imports no other module and no host code")
	}
	return problems
}

// fileSHA returns the sha256 hex of a file. A missing file is an error.
func fileSHA(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// optionalSHA is fileSHA for a file that may be missing. A missing file gives an empty hash and no error.
func optionalSHA(path string) (string, error) {
	h, err := fileSHA(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return h, err
}

// readOrEmpty returns the text of a file, or an empty text when the file cannot be read.
func readOrEmpty(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// exists reports whether a path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// failed builds a failed result with the reason.
func failed(detail string) Result {
	return Result{Kind: "failed", Detail: detail}
}

// useCase returns the use case section of result.md, or an empty text when there is none.
func useCase(text string) string {
	uc, _ := useCaseSection(text)
	return uc
}

// useCaseSection returns the text under the "## Use case" heading, up to the next heading. The bool is false when the heading is missing.
func useCaseSection(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		title, ok := headingTitle(raw)
		if !ok || !strings.EqualFold(title, "Use case") {
			continue
		}
		var body []string
		for _, l := range lines[i+1:] {
			if _, isHeading := headingTitle(l); isHeading {
				break
			}
			body = append(body, l)
		}
		return strings.TrimSpace(strings.Join(body, "\n")), true
	}
	return "", false
}

var headingLine = regexp.MustCompile(`^#{2,6}\s+(.*)$`)
var headingNote = regexp.MustCompile(`\s+[—–-]\s+`)

// headingTitle returns the words of a heading of level 2 to 6, without marks and without a note after a dash.
func headingTitle(line string) (string, bool) {
	m := headingLine.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", false
	}
	words := strings.NewReplacer("*", "", "_", "", "`", "").Replace(m[1])
	return strings.TrimSpace(headingNote.Split(words, 2)[0]), true
}

// labelled returns the value of a `LABEL: value` line. A list dash, bold or code marks, and a final period are allowed.
func labelled(line, label string) (string, bool) {
	re := regexp.MustCompile("^(?:[-*+]\\s+)?[*_`]*" + regexp.QuoteMeta(label) + ":[*_`]*\\s*(.*)$")
	m := re.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", false
	}
	v := strings.Trim(m[1], "*_` \t")
	v = strings.TrimSpace(strings.TrimSuffix(v, "."))
	return v, true
}

// verdictOf returns the first value of a label that is one of values, or "" when none is.
func verdictOf(text, label string, values ...string) string {
	for _, raw := range strings.Split(text, "\n") {
		v, ok := labelled(raw, label)
		if !ok {
			continue
		}
		for _, want := range values {
			if v == want {
				return v
			}
		}
	}
	return ""
}

// lastLines returns the last n lines of a text, joined with newlines.
func lastLines(text string, n int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// tailJoined returns the last n non-empty lines of a text, joined with " | ". It returns "(no output)" when there are none.
func tailJoined(text string, n int) string {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	if len(lines) == 0 {
		return "(no output)"
	}
	return strings.Join(lines, " | ")
}
