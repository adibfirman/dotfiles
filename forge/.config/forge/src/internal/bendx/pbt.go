package bendx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// FastCheckVersion is the pinned fast-check version installed globally by check-prerequisites.sh.
const FastCheckVersion = "5.0.1"

// The limits of the property-based test (PBT) of a law when the loops file names none.
const (
	// DefaultPBTRuns is how many random inputs a PBT script must try.
	DefaultPBTRuns = 20000
	// DefaultPBTMinHits is how many of these inputs must reach the condition of the law.
	DefaultPBTMinHits = 100
)

const (
	// pbtTimeout stops a run of pbt.mjs that hangs, and brokenTimeout one on a broken model: a broken model can loop
	// with no end, and the driver waits for up to maxBreakages of these runs.
	pbtTimeout    = 2 * time.Minute
	brokenTimeout = 30 * time.Second
	// pbtTryLimit ends one fc.assert of the real model, and brokenTryLimit one of a broken model.
	pbtTryLimit    = time.Minute
	brokenTryLimit = 10 * time.Second
	// brokenAtOnce is how many broken models run at the same time.
	brokenAtOnce = 4
)

// errModelRefused means that Bend cannot compile the model.
var errModelRefused = errors.New("Bend cannot compile the model and the law to JavaScript")

// PBTRun is the recorded outcome of one fc.assert() call inside pbt.mjs. A failed run with no counterexample skipped
// too many inputs.
type PBTRun struct {
	Failed             bool            `json:"failed"`
	NumRuns            int             `json:"numRuns"`
	Seed               int64           `json:"seed"`
	CounterexamplePath string          `json:"counterexamplePath,omitempty"`
	Counterexample     json.RawMessage `json:"counterexample,omitempty"`
	// Message is the error of the failed input, for example of an exception inside the property.
	Message string `json:"message,omitempty"`
}

// PBTResult is the result of one run of laws/<slug>/pbt.mjs on a compiled model.
type PBTResult struct {
	Passed  bool `json:"passed"`
	NumRuns int  `json:"numRuns"`
	// Hits is how many inputs reached the condition of the law: the inputs for which the script called hit().
	Hits  int      `json:"hits"`
	Runs  []PBTRun `json:"runs"`
	Error string   `json:"error,omitempty"`
}

// counterexample returns the first run that failed on an input.
func (r PBTResult) counterexample() (PBTRun, bool) {
	for _, run := range r.Runs {
		if run.Failed && len(run.Counterexample) > 0 && string(run.Counterexample) != "null" {
			return run, true
		}
	}
	return PBTRun{}, false
}

// pbtModule is ./forge.mjs, which pbt.mjs imports: the number of inputs, and the count of the inputs that reach the
// condition of the law.
const pbtModule = `export const RUNS = %d;
let calls = 0;
export const hit = () => { calls += 1; };
export const calledSoFar = () => calls;
`

// Bend compiles the law file to _bend.mjs, together with the model that it imports. ./model.mjs and ./law.mjs give the
// defs of each file under their own names, so a script calls the same defs that the law names.
const (
	modelModule = `import all from "./_bend.mjs";
const prefix = "../MODEL:";
const own = Object.entries(all).filter(([name]) => name.startsWith(prefix));
export default Object.fromEntries(own.map(([name, def]) => [name.slice(prefix.length), def]));
`
	lawModule = `import all from "./_bend.mjs";
export default Object.fromEntries(Object.entries(all).filter(([name]) => !name.includes(":")));
`
)

// pbtRunnerScript installs a fast-check v5 global plugin before importing pbt.mjs, so that every fc.assert() call
// reports its real RunDetails to pbt-result.json. The seed is fixed: the same files give the same result.
const pbtRunnerScript = `import * as fc from "fast-check";
import { writeFileSync } from "node:fs";
import { calledSoFar } from "./forge.mjs";

const runs = [];
let hits = 0;
fc.configureGlobal({ seed: %d, interruptAfterTimeLimit: %d, endOnFailure: %t });
fc.installGlobalPlugin(() => ({
  decorateRun: (run) => (value) => {
    const before = calledSoFar();
    const count = (out) => {
      if (calledSoFar() > before && !fc.PreconditionFailure.isFailure(out)) hits += 1;
      return out;
    };
    const out = run(value);
    return out && typeof out.then === "function" ? out.then(count) : count(out);
  },
  onAllRunsComplete(d) {
    runs.push({
      failed: Boolean(d.failed),
      numRuns: Number(d.numRuns) || 0,
      seed: Number(d.seed) || 0,
      counterexamplePath: d.counterexamplePath || "",
      counterexample: d.counterexample ?? null,
      message: d.errorInstance ? String(d.errorInstance).split("\n")[0] : "",
    });
  },
}));

let error = "";
try {
  await import("./pbt.mjs");
} catch (e) {
  error = e && e.message ? String(e.message) : String(e);
}
writeFileSync("./pbt-result.json", JSON.stringify({ runs, hits, error }, (_, v) => (typeof v === "bigint" ? v.toString() : v)));
`

var (
	modelImportRe    = regexp.MustCompile(`import\s+(?:\*\s+as\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s+from\s+["']\.\/model\.mjs["']`)
	lawImportRe      = regexp.MustCompile(`import\s+(?:\*\s+as\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s+from\s+["']\.\/law\.mjs["']`)
	forgeImportRe    = regexp.MustCompile(`import\s*\{[^}]*\bhit\b[^}]*\}\s*from\s+["']\.\/forge\.mjs["']`)
	ownSettingsRe    = regexp.MustCompile(`\b(noGlobalPlugins|configureGlobal|resetConfigureGlobal)\b`)
	taggedBoolCtorRe = regexp.MustCompile(`\{\s*["']?\$["']?\s*:\s*["'](?:True|False)["']\s*\}`)
	taggedBoolCmpRe  = regexp.MustCompile(`\.\$\s*[!=]==?\s*["'](?:True|False)["']|["'](?:True|False)["']\s*[!=]==?\s*[A-Za-z0-9_$.?)[\]]+\.\$`)
	lawBlockRe       = regexp.MustCompile(`^law\b`)
	defCallRe        = regexp.MustCompile(`((?:M\.)?[a-z_][A-Za-z0-9_.]*)\s*\(`)
	lineCommentRe    = regexp.MustCompile(`(?m)//.*$`)
	blockCommentRe   = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// PBTScriptProblems checks a pbt.mjs script before running it: it must import hit from ./forge.mjs, call each def that
// the statement of the law calls, from ./model.mjs or from ./law.mjs, never change the global settings of fast-check
// (the runner records the real runs through them), and never treat Bend Bool values as tagged objects ({$: "True"} /
// .$ === "True").
func PBTScriptProblems(script, law string) []string {
	clean := blockCommentRe.ReplaceAllString(script, "")
	clean = lineCommentRe.ReplaceAllString(clean, "")
	var problems []string
	if m := ownSettingsRe.FindString(clean); m != "" {
		problems = append(problems, "pbt.mjs must not use "+m)
	}
	if !forgeImportRe.MatchString(clean) {
		problems = append(problems, `pbt.mjs must import { RUNS, hit } from "./forge.mjs", and call hit() for each input that reaches the condition of the law`)
	}
	if taggedBoolCtorRe.MatchString(clean) || taggedBoolCmpRe.MatchString(clean) {
		problems = append(problems, `pbt.mjs treats Bool as a tagged object ({$: "True"} or .$ === "True"): Bend compiles Bool to JS true/false`)
	}
	modelDefs, lawDefs := statedDefs(law)
	for _, need := range []struct {
		file string
		re   *regexp.Regexp
		defs []string
	}{{"./model.mjs", modelImportRe, modelDefs}, {"./law.mjs", lawImportRe, lawDefs}} {
		if len(need.defs) == 0 {
			continue
		}
		m := need.re.FindStringSubmatch(clean)
		if m == nil {
			problems = append(problems, fmt.Sprintf("pbt.mjs must import the default export of %q: the law names %s", need.file, strings.Join(need.defs, ", ")))
			continue
		}
		for _, def := range need.defs {
			if !callsDef(clean, m[1], def) {
				problems = append(problems, fmt.Sprintf("pbt.mjs never calls %s.%s of %s: the law names it, so test that def and not a copy of it", m[1], def, need.file))
			}
		}
	}
	return problems
}

// callsDef reports whether a script calls a def of an import, as M.def( or as M["def"](.
func callsDef(script, ident, def string) bool {
	name := regexp.QuoteMeta(def)
	re := regexp.MustCompile(`(?:^|[^\w$.])` + regexp.QuoteMeta(ident) + `(?:\.` + name + `|\[\s*["']` + name + `["']\s*\])\s*\(`)
	return re.MatchString(script)
}

// splitLaw splits a law file into its defs with the imports, and its law blocks. Comments of a block stay in it.
func splitLaw(law string) (defs, blocks string) {
	var kept, cut []string
	inLaw := false
	for _, line := range strings.Split(law, "\n") {
		indented := strings.TrimSpace(line) == "" || strings.TrimLeft(line, " \t") != line
		if !indented {
			inLaw = lawBlockRe.MatchString(line)
		}
		if inLaw {
			cut = append(cut, line)
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n") + "\n", strings.Join(cut, "\n")
}

// statedDefs returns the defs that the statement of a law calls: the ones of the model, as M.<name>, and the ones of
// the law file itself.
func statedDefs(law string) (model, own []string) {
	defs, blocks := splitLaw(law)
	names := DefNames(defs)
	for _, line := range strings.Split(blocks, "\n") {
		for _, m := range defCallRe.FindAllStringSubmatch(stripComment(line), -1) {
			if name, ok := strings.CutPrefix(m[1], "M."); ok {
				if !slices.Contains(model, name) {
					model = append(model, name)
				}
			} else if slices.Contains(names, m[1]) && !slices.Contains(own, m[1]) {
				own = append(own, m[1])
			}
		}
	}
	return model, own
}

// FindFastCheck locates the global npm node_modules folder containing fast-check and returns that root folder
// and the installed version. It returns an actionable install message when fast-check is missing or wrong major version.
func FindFastCheck(pathEnv string) (rootDir string, version string, err error) {
	npm := toolBin("npm", pathEnv)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, npm, "root", "-g")
	if pathEnv != "" {
		cmd.Env = replacePathEnv(os.Environ(), pathEnv)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if runErr := cmd.Run(); runErr != nil {
		return "", "", fmt.Errorf("fast-check@%s is missing (npm root -g failed: %v); run npm install -g fast-check@%s", FastCheckVersion, runErr, FastCheckVersion)
	}
	root := strings.TrimSpace(stdout.String())
	if root == "" {
		return "", "", fmt.Errorf("fast-check@%s is missing; run npm install -g fast-check@%s", FastCheckVersion, FastCheckVersion)
	}
	pkgPath := filepath.Join(root, "fast-check", "package.json")
	data, readErr := os.ReadFile(pkgPath)
	if readErr != nil {
		return "", "", fmt.Errorf("fast-check@%s is missing; run npm install -g fast-check@%s", FastCheckVersion, FastCheckVersion)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if jsonErr := json.Unmarshal(data, &pkg); jsonErr != nil || pkg.Version == "" {
		return "", "", fmt.Errorf("cannot read fast-check version at %s; run npm install -g fast-check@%s", pkgPath, FastCheckVersion)
	}
	if !strings.HasPrefix(pkg.Version, "5.") {
		return "", pkg.Version, fmt.Errorf("fast-check@%s is required (found %s); run npm install -g fast-check@%s", FastCheckVersion, pkg.Version, FastCheckVersion)
	}
	return root, pkg.Version, nil
}

// RunPBT compiles a model and the defs of a law to JavaScript, links the global fast-check package into a temp
// directory, and runs laws/<slug>/pbt.mjs through the runner hook. An empty model is laws/MODEL.bend; any other text is
// a broken copy of it. A fault of the script is in the Error of the result. The error says that the check itself cannot
// run.
func (c Checker) RunPBT(lawsDir, slug, model string) (PBTResult, error) {
	broken := model != ""
	if !broken {
		data, err := os.ReadFile(filepath.Join(lawsDir, "MODEL.bend"))
		if err != nil {
			return PBTResult{}, fmt.Errorf("MODEL.bend is missing: %w", err)
		}
		model = string(data)
	}
	if problems := ModelProblems(model); len(problems) > 0 {
		return PBTResult{}, fmt.Errorf("MODEL.bend is refused: %s", strings.Join(problems, "; "))
	}
	script, err := os.ReadFile(filepath.Join(lawsDir, slug, "pbt.mjs"))
	if errors.Is(err, os.ErrNotExist) {
		return PBTResult{Error: fmt.Sprintf("pbt.mjs is missing in laws/%s", slug)}, nil
	}
	if err != nil {
		return PBTResult{}, fmt.Errorf("read pbt.mjs: %w", err)
	}
	law, err := os.ReadFile(filepath.Join(lawsDir, slug, "LAWS.bend"))
	if err != nil {
		return PBTResult{}, fmt.Errorf("read LAWS.bend: %w", err)
	}
	if problems := PBTScriptProblems(string(script), string(law)); len(problems) > 0 {
		return PBTResult{Error: strings.Join(problems, "; ")}, nil
	}
	seed, err := pbtSeed(lawsDir, slug, script)
	if err != nil {
		return PBTResult{}, err
	}
	fcRoot := c.FastCheckRoot
	if fcRoot == "" {
		if fcRoot, _, err = FindFastCheck(c.NodePath); err != nil {
			return PBTResult{}, err
		}
	}
	tmp, err := os.MkdirTemp("", "forge-pbt-")
	if err != nil {
		return PBTResult{}, err
	}
	defer os.RemoveAll(tmp)
	limit, timeout := pbtTryLimit, pbtTimeout
	if broken {
		limit, timeout = brokenTryLimit, brokenTimeout
	}
	lawDir := filepath.Join(tmp, "law")
	if err := os.Mkdir(lawDir, 0o755); err != nil {
		return PBTResult{}, err
	}
	defs, _ := splitLaw(string(law))
	for name, text := range map[string]string{
		"MODEL.bend":                      model,
		filepath.Join("law", "LAWS.bend"): defs,
		"pbt.mjs":                         string(script),
		"model.mjs":                       modelModule,
		"law.mjs":                         lawModule,
		"forge.mjs":                       fmt.Sprintf(pbtModule, c.pbtRuns()),
		"_runner.mjs":                     fmt.Sprintf(pbtRunnerScript, seed, limit.Milliseconds(), broken),
	} {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(text), 0o644); err != nil {
			return PBTResult{}, err
		}
	}
	if code, out := c.run(lawDir, "LAWS.bend", "-o", filepath.Join(tmp, "_bend.mjs")); code != 0 {
		return PBTResult{}, fmt.Errorf("%w: %s", errModelRefused, tailJoined(out, 5))
	}
	if err := os.Symlink(fcRoot, filepath.Join(tmp, "node_modules")); err != nil {
		return PBTResult{}, fmt.Errorf("link fast-check node_modules: %w", err)
	}
	return c.runScript(tmp, timeout)
}

// pbtSeed returns the seed of a run. It comes from the model, the law, and the script: when none of them changed, the
// inputs and the result are the same.
func pbtSeed(lawsDir, slug string, script []byte) (int32, error) {
	h, err := Hashes(lawsDir, slug)
	if err != nil {
		return 0, err
	}
	sum := sha256.Sum256(append([]byte(h.Model+h.Laws), script...))
	return int32(binary.BigEndian.Uint32(sum[:4]) >> 1), nil
}

// runScript runs the runner in dir and reads its result file. A script that hangs, or that ends node, is a fault of
// the script.
func (c Checker) runScript(dir string, timeout time.Duration) (PBTResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, toolBin("node", c.NodePath), "_runner.mjs")
	cmd.Dir = dir
	if c.NodePath != "" {
		cmd.Env = replacePathEnv(os.Environ(), c.NodePath)
	}
	out, runErr := cmd.CombinedOutput()
	if errors.Is(runErr, exec.ErrNotFound) {
		return PBTResult{}, fmt.Errorf("node cannot run pbt.mjs: %w", runErr)
	}
	if ctx.Err() != nil {
		return PBTResult{Error: fmt.Sprintf("pbt.mjs did not end in %s", timeout)}, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pbt-result.json"))
	if err != nil {
		return PBTResult{Error: "pbt.mjs ended node before the end of the check: " + tailJoined(string(out), 5)}, nil
	}
	var res PBTResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return PBTResult{}, fmt.Errorf("the result of pbt.mjs is not JSON: %w", err)
	}
	failed := false
	for _, r := range res.Runs {
		res.NumRuns += r.NumRuns
		failed = failed || r.Failed
	}
	if len(res.Runs) == 0 && res.Error == "" {
		res.Error = "pbt.mjs has no fc.assert call"
	}
	res.Passed = len(res.Runs) > 0 && !failed && res.Error == ""
	return res, nil
}

// runPBT invokes the injected PBT fake when set, otherwise runs the real RunPBT.
func (c Checker) runPBT(lawsDir, slug, model string) (PBTResult, error) {
	if c.PBT != nil {
		return c.PBT(lawsDir, slug, model)
	}
	return c.RunPBT(lawsDir, slug, model)
}

// pbtRuns returns how many inputs a script must try.
func (c Checker) pbtRuns() int {
	if c.PBTRuns > 0 {
		return c.PBTRuns
	}
	return DefaultPBTRuns
}

// pbtMinHits returns how many inputs must reach the condition of the law.
func (c Checker) pbtMinHits() int {
	if c.PBTMinHits > 0 {
		return c.PBTMinHits
	}
	return DefaultPBTMinHits
}

// The results of the PBT of a law.
const (
	// PBTStrong means that the script passes on the model, and that it fails on a broken copy of it.
	PBTStrong = "strong"
	// PBTWeak means that the script shows too little: a pass of it says nothing about the law.
	PBTWeak = "weak"
	// PBTCounterexample means that the script found an input that breaks the law.
	PBTCounterexample = "counterexample"
)

// PBTVerdict is what the program knows about a law after its PBT. Reason says why a script is weak. Caught names the
// broken model on which a strong script fails.
type PBTVerdict struct {
	Result         string `json:"result"`
	Reason         string `json:"reason,omitempty"`
	Caught         string `json:"caught,omitempty"`
	Runs           int    `json:"runs"`
	Hits           int    `json:"hits"`
	Seed           int64  `json:"seed,omitempty"`
	Path           string `json:"path,omitempty"`
	Counterexample string `json:"counterexample,omitempty"`
}

// JudgePBT runs the script of a law on the model, and then on broken copies of it. defs are the defs that keep the
// law: the program breaks only these. A script is strong when it passes on the model, reaches the condition of the law
// often enough, and fails on at least one broken copy.
func (c Checker) JudgePBT(lawsDir, slug string, defs []string) (PBTVerdict, error) {
	res, err := c.runPBT(lawsDir, slug, "")
	if err != nil {
		return PBTVerdict{}, err
	}
	v := PBTVerdict{Result: PBTWeak, Runs: res.NumRuns, Hits: res.Hits}
	if run, found := res.counterexample(); found {
		v.Result = PBTCounterexample
		v.Reason, v.Seed, v.Path, v.Counterexample = run.Message, run.Seed, run.CounterexamplePath, string(run.Counterexample)
		return v, nil
	}
	switch {
	case !res.Passed && res.Error == "":
		v.Reason = "the script skips too many inputs: make inputs that reach the condition of the law"
	case !res.Passed:
		v.Reason = res.Error
	case res.NumRuns < c.pbtRuns():
		v.Reason = fmt.Sprintf("the script tried %d inputs, and it needs %d: use RUNS as numRuns, and make shorter lists when the time limit of %s ends the run", res.NumRuns, c.pbtRuns(), pbtTryLimit)
	case res.Hits < c.pbtMinHits():
		v.Reason = fmt.Sprintf("only %d of %d inputs reach the condition of the law, and %d must: hit() counts them", res.Hits, res.NumRuns, c.pbtMinHits())
	}
	if v.Reason != "" {
		return v, nil
	}
	model, err := os.ReadFile(filepath.Join(lawsDir, "MODEL.bend"))
	if err != nil {
		return PBTVerdict{}, err
	}
	caught, passed, err := c.breakModel(lawsDir, slug, Breakages(string(model), defs))
	switch {
	case err != nil:
		return PBTVerdict{}, err
	case caught != "":
		v.Result, v.Caught = PBTStrong, caught
	case len(passed) == 0:
		v.Reason = fmt.Sprintf("no part of %s can be broken, so nothing shows that the script tests the law", strings.Join(defs, ", "))
	default:
		v.Reason = fmt.Sprintf("the script also passes on all %d broken models, for example with this change: %s", len(passed), strings.Join(passed[:min(3, len(passed))], "; "))
	}
	return v, nil
}

// breakModel runs the script of a law on broken models until it fails on one. It returns the name of that one, and
// the names of the ones on which the script passes. A broken model that Bend refuses, or that never ends, says
// nothing about the script and is left out.
func (c Checker) breakModel(lawsDir, slug string, all []Breakage) (caught string, passed []string, err error) {
	for batch := range slices.Chunk(all, brokenAtOnce) {
		results := make([]PBTResult, len(batch))
		errs := make([]error, len(batch))
		var wg sync.WaitGroup
		for i, b := range batch {
			wg.Go(func() { results[i], errs[i] = c.runPBT(lawsDir, slug, b.Model) })
		}
		wg.Wait()
		for i, b := range batch {
			run, failed := results[i].counterexample()
			switch {
			case errors.Is(errs[i], errModelRefused):
			case errs[i] != nil:
				return "", nil, errs[i]
			case failed && !strings.Contains(run.Message, "RangeError"):
				return b.String(), passed, nil
			case results[i].Passed:
				passed = append(passed, b.String())
			}
		}
	}
	return "", passed, nil
}

// toolBin finds name in pathEnv, falling back to the plain name for the process PATH.
func toolBin(name, pathEnv string) string {
	for _, dir := range filepath.SplitList(pathEnv) {
		if p := filepath.Join(dir, name); dir != "" && exists(p) {
			return p
		}
	}
	return name
}

// replacePathEnv returns a copy of env with PATH set to pathEnv.
func replacePathEnv(env []string, pathEnv string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, "PATH="+pathEnv)
			replaced = true
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, "PATH="+pathEnv)
	}
	return out
}
