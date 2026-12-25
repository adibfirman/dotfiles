package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forge/internal/agent"
	"forge/internal/hc"
	"forge/internal/judge"
	"forge/internal/refs"
	"forge/internal/rules"
	"forge/internal/tasks"
)

const (
	specTimeout = 5 * time.Minute
	specPoll    = 500 * time.Millisecond
)

// cmdSpec generates a standalone SPEC.md directly from a request file or text without creating a run or worktree.
func cmdSpec(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"out", "ref"}, []string{"force"})
	if err != nil {
		return err
	}
	if len(f.pos) == 0 {
		return usagef("forge spec needs a file or text: forge spec <file | text> [--out <path>] [--ref <reference>]... [--force]")
	}
	text, err := e.readRequest(f.pos)
	if err != nil {
		return err
	}
	if strings.TrimSpace(stripFrontMatter(text)) == "" {
		return refusef("the request is empty")
	}
	outPath := filepath.Join(e.Cwd, "SPEC.md")
	if v := f.get("out"); v != "" {
		outPath = e.absPath(v)
	}
	if exists(outPath) && !f.flag("force") {
		return refusef("%s already exists: pass --force to overwrite or --out <path>", outPath)
	}
	tmpDir, err := os.MkdirTemp("", "forge-spec-*")
	if err != nil {
		return fmt.Errorf("create spec temp folder: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	reqDir := e.Cwd
	if p := e.absPath(f.pos[0]); isFile(p) {
		reqDir = filepath.Dir(p)
	}
	reqPath := filepath.Join(tmpDir, "request.md")
	if err := os.WriteFile(reqPath, []byte(text), 0o644); err != nil {
		return fmt.Errorf("write request: %w", err)
	}
	if _, err := e.fetchRefs(tmpDir, []refReq{{refs: frontList(text, "refs"), cwd: reqDir}, {refs: f.all("ref"), cwd: e.Cwd}}); err != nil {
		return err
	}
	refsIndex, _ := refs.IndexPath(tmpDir)
	specTmp := filepath.Join(tmpDir, "SPEC.md")

	runner := e.SpecRunner
	if runner == nil {
		runner = e.runSpecAgent
	}
	if err := runner(e.Cwd, reqPath, specTmp, refsIndex); err != nil {
		return err
	}
	data, err := os.ReadFile(specTmp)
	if err != nil {
		return refusef("spec agent did not write %s: %v", specTmp, err)
	}
	if problems := judge.CheckSpec("", string(data)); len(problems) > 0 {
		return refusef("generated spec is not valid: %s", strings.Join(problems, "; "))
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("create output folder: %w", err)
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	fmt.Fprintln(out, outPath)
	return nil
}

// runSpecAgent launches one spec agent through hc, waits for its output file, and closes its terminal.
func (e Env) runSpecAgent(cwd, requestPath, specPath, refsIndexPath string) error {
	roleFile := filepath.Join(e.Home, "roles", "spec.md")
	roleBytes, err := os.ReadFile(roleFile)
	if err != nil {
		return fmt.Errorf("read spec role %s: %w", roleFile, err)
	}
	choice, err := rules.ModelFor(e.Home, "spec")
	if err != nil {
		choice = rules.ModelChoice{}
	}
	_, profile, err := rules.AgentFor(e.Home, "spec")
	if err != nil || profile.Command == "" {
		profile = rules.DefaultAgents().Agents[rules.DefaultAgentName]
	}
	tmpDir := filepath.Dir(specPath)
	outPath := filepath.Join(tmpDir, "out.md")
	briefPath := filepath.Join(tmpDir, "brief.md")
	task := tasks.Spec(tasks.SpecInput{
		RequestPath:   requestPath,
		SpecPath:      specPath,
		OutputPath:    outPath,
		Worktree:      cwd,
		RefsIndexPath: refsIndexPath,
	})
	brief := strings.TrimSpace(string(roleBytes)) + "\n\n---\n\n" + task
	if err := os.WriteFile(briefPath, []byte(brief), 0o644); err != nil {
		return fmt.Errorf("write spec brief: %w", err)
	}

	argv := specArgv(rules.AgentPath(e.loginPath), profile, choice)

	term, _, err := e.Hc.Run(hc.RunOptions{
		Name:  hc.TerminalName("spec", 0, filepath.Base(tmpDir), 1),
		Cwd:   cwd,
		Label: "spec",
		Argv:  argv,
	})
	if err != nil {
		return fmt.Errorf("launch spec agent: %w", err)
	}
	defer func() { _ = e.Hc.Kill(term) }()

	if err := agent.New(e.Hc).DeliverBrief(term, briefPath); err != nil {
		return fmt.Errorf("send spec brief: %w", err)
	}
	deadline := time.Now().Add(specTimeout)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(outPath); err == nil {
			if done, reason, ok := judge.Status(string(data)); ok {
				if !done {
					return refusef("spec agent failed: %s", reason)
				}
				return nil
			}
		}
		if hc.AgentState(e.Hc, term, nil) == hc.Gone {
			return refusef("spec agent exited without writing its output")
		}
		time.Sleep(specPoll)
	}
	return refusef("spec agent timed out after %s", specTimeout)
}

// specArgv builds the argv for the standalone spec agent with FORGE_NODE=spec so guardAgent applies.
func specArgv(pathEnv string, profile rules.AgentProfile, choice rules.ModelChoice) []string {
	workerArgs := profile.WorkerArgs(choice.Model, choice.Effort)
	argv := make([]string, 0, len(workerArgs)+4)
	argv = append(argv, "env", "FORGE_NODE=spec")
	if pathEnv != "" {
		argv = append(argv, "PATH="+pathEnv)
	}
	argv = append(argv, profile.Command)
	argv = append(argv, workerArgs...)
	return argv
}
