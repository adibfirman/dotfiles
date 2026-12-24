package bendx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// FastCheckVersion is the pinned fast-check version installed globally by check-prerequisites.sh.
const FastCheckVersion = "5.0.1"

// MinPBTRuns is the minimum number of passing fast-check runs required before a law may become a proof gap.
const MinPBTRuns = 1000

// pbtTimeout bounds a single node run of pbt.mjs.
const pbtTimeout = 2 * time.Minute

// PBTRun is the recorded outcome of one fc.assert() call inside pbt.mjs.
type PBTRun struct {
	Failed             bool            `json:"failed"`
	NumRuns            int             `json:"numRuns"`
	Seed               int64           `json:"seed"`
	CounterexamplePath string          `json:"counterexamplePath,omitempty"`
	Counterexample     json.RawMessage `json:"counterexample,omitempty"`
}

// PBTResult is the result of running laws/<slug>/pbt.mjs against the compiled MODEL.bend.
type PBTResult struct {
	Passed  bool     `json:"passed"`
	NumRuns int      `json:"numRuns"`
	Runs    []PBTRun `json:"runs"`
	Error   string   `json:"error,omitempty"`
}

// pbtRunnerScript installs a fast-check v5 global plugin before importing pbt.mjs so every fc.assert() call
// reports its real RunDetails to pbt-result.json.
const pbtRunnerScript = `import * as fc from "fast-check";
import { writeFileSync } from "node:fs";

const runs = [];
fc.installGlobalPlugin(() => ({
  onAllRunsComplete(d) {
    runs.push({
      failed: Boolean(d.failed),
      numRuns: Number(d.numRuns) || 0,
      seed: Number(d.seed) || 0,
      counterexamplePath: d.counterexamplePath || "",
      counterexample: d.counterexample ?? null,
    });
  },
}));

let error = "";
try {
  await import("./pbt.mjs");
} catch (e) {
  error = e && e.message ? String(e.message) : String(e);
}
writeFileSync("./pbt-result.json", JSON.stringify({ runs, error }, (_, v) => (typeof v === "bigint" ? v.toString() : v)));
`

var (
	modelImportRe    = regexp.MustCompile(`import\s+(?:\*\s+as\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s+from\s+["']\.\/model\.mjs["']`)
	noGlobalPlugRe   = regexp.MustCompile(`\bnoGlobalPlugins\b`)
	taggedBoolCtorRe = regexp.MustCompile(`\{\s*["']?\$["']?\s*:\s*["'](?:True|False)["']\s*\}`)
	taggedBoolCmpRe  = regexp.MustCompile(`\.\$\s*[!=]==?\s*["'](?:True|False)["']|["'](?:True|False)["']\s*[!=]==?\s*[A-Za-z0-9_$.?)[\]]+\.\$`)
	lineCommentRe    = regexp.MustCompile(`(?m)//.*$`)
	blockCommentRe   = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

// PBTScriptProblems checks a pbt.mjs script before running it: it must import ./model.mjs, call a def of that
// imported model, never disable global plugins (which record the real fast-check run count), and never treat
// Bend Bool values as tagged objects ({$: "True"} / .$ === "True").
func PBTScriptProblems(script string) []string {
	clean := blockCommentRe.ReplaceAllString(script, "")
	clean = lineCommentRe.ReplaceAllString(clean, "")
	var problems []string
	if noGlobalPlugRe.MatchString(clean) {
		problems = append(problems, "pbt.mjs must not set noGlobalPlugins")
	}
	if taggedBoolCtorRe.MatchString(clean) || taggedBoolCmpRe.MatchString(clean) {
		problems = append(problems, `pbt.mjs treats Bool as a tagged object ({$: "True"} or .$ === "True"): Bend compiles Bool to JS true/false`)
	}
	m := modelImportRe.FindStringSubmatch(clean)
	if m == nil {
		problems = append(problems, `pbt.mjs must import the compiled model from "./model.mjs"`)
		return problems
	}
	ident := m[1]
	useRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(ident) + `(?:\.[A-Za-z_$][A-Za-z0-9_$]*|\[)`)
	if !useRe.MatchString(clean) {
		problems = append(problems, fmt.Sprintf("pbt.mjs imports %s from ./model.mjs but never calls a def of it", ident))
	}
	return problems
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

// RunPBT compiles laws/MODEL.bend to JavaScript, links the global fast-check package into a temp directory, and
// runs laws/<slug>/pbt.mjs through the runner hook.
func (c Checker) RunPBT(lawsDir, slug, pathEnv string) (PBTResult, error) {
	modelPath := filepath.Join(lawsDir, "MODEL.bend")
	modelBytes, err := os.ReadFile(modelPath)
	if err != nil {
		return PBTResult{}, fmt.Errorf("MODEL.bend is missing: %w", err)
	}
	if problems := ModelProblems(string(modelBytes)); len(problems) > 0 {
		return PBTResult{}, fmt.Errorf("MODEL.bend is refused: %s", strings.Join(problems, "; "))
	}
	pbtPath := filepath.Join(lawsDir, slug, "pbt.mjs")
	scriptBytes, err := os.ReadFile(pbtPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PBTResult{}, fmt.Errorf("pbt.mjs is missing in laws/%s", slug)
		}
		return PBTResult{}, fmt.Errorf("read pbt.mjs: %w", err)
	}
	if problems := PBTScriptProblems(string(scriptBytes)); len(problems) > 0 {
		return PBTResult{}, errors.New(strings.Join(problems, "; "))
	}
	fcRoot := c.FastCheckRoot
	if fcRoot == "" {
		fcRoot, _, err = FindFastCheck(pathEnv)
		if err != nil {
			return PBTResult{}, err
		}
	}
	tmp, err := os.MkdirTemp("", "forge-pbt-")
	if err != nil {
		return PBTResult{}, err
	}
	defer os.RemoveAll(tmp)
	if code, out := c.run(lawsDir, "MODEL.bend", "-o", filepath.Join(tmp, "model.mjs")); code != 0 {
		return PBTResult{}, fmt.Errorf("Bend cannot compile MODEL.bend to JavaScript: %s", tailJoined(out, 5))
	}
	if err := os.Symlink(fcRoot, filepath.Join(tmp, "node_modules")); err != nil {
		return PBTResult{}, fmt.Errorf("link fast-check node_modules: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "pbt.mjs"), scriptBytes, 0o644); err != nil {
		return PBTResult{}, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "_runner.mjs"), []byte(pbtRunnerScript), 0o644); err != nil {
		return PBTResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), pbtTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, toolBin("node", pathEnv), "_runner.mjs")
	cmd.Dir = tmp
	if pathEnv != "" {
		cmd.Env = replacePathEnv(os.Environ(), pathEnv)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if runErr := cmd.Run(); runErr != nil {
		return PBTResult{}, fmt.Errorf("node cannot run pbt.mjs: %v: %s", runErr, tailJoined(stderr.String()+stdout.String(), 5))
	}
	raw, err := os.ReadFile(filepath.Join(tmp, "pbt-result.json"))
	if err != nil {
		return PBTResult{}, fmt.Errorf("pbt runner wrote no result: %w", err)
	}
	var parsed struct {
		Runs  []PBTRun `json:"runs"`
		Error string   `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return PBTResult{}, fmt.Errorf("pbt result is not JSON: %w", err)
	}
	res := PBTResult{Runs: parsed.Runs, Error: parsed.Error}
	anyFailed := false
	for _, r := range parsed.Runs {
		res.NumRuns += r.NumRuns
		if r.Failed {
			anyFailed = true
		}
	}
	if len(parsed.Runs) == 0 && res.Error == "" {
		res.Error = "pbt.mjs ran zero fc.assert calls"
	}
	res.Passed = len(parsed.Runs) > 0 && !anyFailed && res.Error == ""
	return res, nil
}

// runPBT invokes the injected PBT fake when set, otherwise runs the real RunPBT.
func (c Checker) runPBT(lawsDir, slug string) (PBTResult, error) {
	if c.PBT != nil {
		return c.PBT(lawsDir, slug)
	}
	return c.RunPBT(lawsDir, slug, c.NodePath)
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
