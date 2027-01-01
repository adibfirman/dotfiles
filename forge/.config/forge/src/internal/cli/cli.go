// Package cli is the command layer of forge. It reads the flags, calls the other packages,
// and turns each result into text and an exit code. The user and the herdr-app windows call it.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"forge/internal/coord"
	"forge/internal/drive"
	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/refs"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/vault"
	"forge/internal/view"
)

// Exit codes of the program.
const (
	exitOK      = 0 // success
	exitRefused = 1 // a refusal or an error
	exitUsage   = 2 // a usage error
)

// Asker answers a status question for the coordinator. coord.Coordinator satisfies it.
type Asker interface {
	// Ask answers a question from the status and the log tail of a run.
	Ask(ctx context.Context, in coord.AskInput) (string, error)
}

// Env holds what the commands get from outside. Tests replace these fields with fakes.
// The zero value of an optional field means the real value.
type Env struct {
	// Cwd is the folder that the command runs in.
	Cwd string
	// Getenv reads one environment variable.
	Getenv func(string) string
	// Executable is the path of this program. The driver starts it again.
	Executable string
	// Home is the forge home folder.
	Home string
	// Hc starts and reads the herdr-app terminals.
	Hc hc.Client
	// SpecRunner generates SPEC.md for `forge spec`. Nil runs the configured spec agent through hc.
	SpecRunner func(cwd, requestPath, specPath, refsIndexPath string) error
	// NoteRunner writes the vault note of a spec that has none, for `forge recap`: it gets the run, the text of its
	// spec, and the folders of the vault, and it returns the note. Nil runs the configured spec agent through hc.
	NoteRunner func(run store.Run, spec string, folders []string) (string, error)
	// HandoffRunner runs the chat agent headless for `forge handoff`: it resumes session in cwd with prompt and
	// returns what the agent printed. Nil runs the real agent command.
	HandoffRunner func(cwd string, profile rules.AgentProfile, session, prompt string) (string, error)
	// NewDeps builds the outside parts of the driver. Nil uses drive.Defaults.
	NewDeps func(home string) drive.Deps
	// Coord answers `forge ask`. Nil uses the claude coordinator.
	Coord Asker
	// Gh runs gh in a folder, for forge pr. Nil runs the real binary.
	Gh func(dir string, args ...string) (string, error)
	// Refs makes the outside calls of the references. Nil uses refs.DefaultDeps.
	Refs *refs.Deps
	// LoginPath reads the login shell PATH. Nil uses rules.LoginShellPath.
	LoginPath func() []string
	// Stdin is where the commands read an answer. Nil means no input.
	Stdin io.Reader
	// IsTerminal tells if Stdin is a terminal. Nil means it is not.
	IsTerminal func() bool
	// Vault writes the vault note of a run on another hc machine, for forge recap. Nil uses the real hc binary.
	Vault vault.Remote
}

// exitError ends a command with an exit code. An empty message prints nothing.
type exitError struct {
	code int
	msg  string
}

// Error returns the message of the exit.
func (e exitError) Error() string { return e.msg }

// usagef returns a usage error with exit code 2.
func usagef(format string, a ...any) error {
	return exitError{code: exitUsage, msg: fmt.Sprintf(format, a...)}
}

// refusef returns a refusal with exit code 1.
func refusef(format string, a ...any) error {
	return exitError{code: exitRefused, msg: fmt.Sprintf(format, a...)}
}

// handler runs one command with its arguments and writes its output.
type handler func(e Env, args []string, out io.Writer) error

// commands maps each command name to its handler.
var commands map[string]handler

func init() {
	commands = map[string]handler{
		"start":        cmdStart,
		"spec":         cmdSpec,
		"drive":        cmdDrive,
		"status":       cmdStatus,
		"runs":         cmdRuns,
		"followup":     cmdFollowup,
		"ask":          cmdAsk,
		"chat":         cmdChat,
		"chat-session": cmdChatSession,
		"grid":         cmdGrid,
		"handoff":      cmdHandoff,
		"recap":        cmdRecap,
		"rename":       cmdRename,
		"stop":         cmdStop,
		"resume":       cmdResume,
		"remove":       cmdRemove,
		"bend":         cmdBend,
		"pbt":          cmdPBT,
		"doctor":       cmdDoctor,
		"models":       cmdModels,
		"loops":        cmdLoops,
		"settings":     cmdSettings,
		"approve":      cmdApprove,
		"answer":       cmdAnswer,
		"conform":      cmdConform,
		"build":        cmdBuild,
		"help":         cmdHelp,
		"refs":         cmdRefs,
		"pr":           cmdPr,
		"slot":         cmdSlot,
	}
}

// agentDenied lists the commands that only the user may run. An agent gets a refusal for them.
var agentDenied = map[string]bool{
	"start": true, "spec": true, "followup": true, "chat": true, "chat-session": true, "grid": true, "handoff": true, "rename": true, "stop": true, "resume": true, "remove": true, "approve": true, "answer": true, "conform": true, "build": true, "drive": true, "pr": true, "recap": true,
}

// usage is the command list. It is the command list of SPEC.md.
const usage = `forge start <file | text> [--config <file.json>] [--here | --branch <name>] [--base <ref>] [--repo <name[@base]>]... [--explore auto|me|skip] [--until explore|prove|plan|execute] [--space <id>] [--title <text>] [--ref <reference>]... [--no-drive] [--json]   start a run. --config sets the agent, the model, and the effort for the run (the front matter key config: does the same; the flag wins)
forge spec <file | text> [--out <path>] [--ref <reference>]... [--force]   generate SPEC.md directly from a request without creating a run or worktree
forge drive --run <dir>            the driver loop (started by forge, in its own terminal)
forge status [--run <dir>] [--round <n>] [--json]
forge runs [--space <id>] [--json]   every run on this machine. --space lists only the runs that the sidebar shows in that herdr-app space, with their folders
forge followup <run> "<text>" [--start plan] [--target <repo>]... [--explore me|skip] [--until explore|prove|plan|execute] [--ref <reference>]...   a follow-up starts a new round at explore. --start plan is for a change of the plan only: the round starts at plan when the spec and the laws are whole. A run with two entries of one repo needs --target: the repo entries that the follow-up changes
forge refs add <reference>... [--run <dir>]   fetch references into the run (GitHub, Confluence, Jira, https, files, images, or a plain text note)
forge refs list [--run <dir>] [--json]        the references of the run
forge refs refresh <n> [--run <dir>]          fetch one reference again; the new copy gets a new number
forge ask [--run <dir>] "<question>"      the coordinator answers from the state and the log
forge chat [--run <dir>] [--open] [--focus] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]   your own agent in a terminal, with the run as context. The parameters go to the agent, and the chat keeps them for its next start
forge chat-session [--dir <dir>] [--from-env]   the SessionStart hook of the chat: it saves the session of the agent in chat.json. Agents call it, not you. --from-env reads FORGE_CHAT_DIR and FORGE_CHAT_PROMPT, and does nothing outside a forge chat
forge grid [--space <id>] [--here | --json] [--open] [--focus] [--cwd <dir>] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]   the one chat of a herdr-app space that has all its runs as context. A live grid is shown again. --here makes the agent in this terminal the grid. --json prints the state and starts nothing. --cwd is the start folder when the space has no run
forge handoff [--run <dir> | --space <id>] [--reset] [--json] [focus text]   with --space, the same for the grid of a space. ask the chat agent for a handoff recap, save it in the references of the run, then clear the chat session so the next forge chat can use another agent. --reset clears the chat state with no recap
forge recap [--run <dir>]          print the vault note of the run (the section "Vault note" of SPEC.md, with its frontmatter), and send it to the decision vault when vault.json is in the forge home. When the spec has no such section and the vault is on, one agent writes the section first
forge rename [--run <dir>] "<title>"   change the title of a run (or --title "<title>")
forge stop [--run <dir>]           stop the driver and the agents of the run. The state stays.
forge resume [--run <dir>] [--note "<text>"] [--raise <F1,F2>] [--accept <N1,N2>] [--fix <N3>] [--until explore|prove|plan|execute]   start the driver again. A stopped round continues, or a round finished early at --until continues to the next step. With --note, the model node and the laws node run again with the note. With --raise, the label of these facts goes from own to outside, and the same nodes run again. With --accept and --fix, you decide each risk of the review: accept it as it is, or make it a new rule that the code must keep.
forge pr add <pull request url>... [--run <dir>]   add a pull request that exists already to a workspace run. The run gets the worktree of its branch, so a later round can commit there and push to that pull request
forge pr remove <pull request url> [--run <dir>] [--force]   take the pull request out of the run and delete its worktree. The pull request and the branch stay
forge pr clean [--run <dir>] [--plan] [--yes] [--force]   delete the worktrees of the merged pull requests of the run and take their entries out of it. The run stays, and each one gets a note in the references. --plan prints the plan as JSON; without --yes nothing is deleted; --force also deletes worktrees with uncommitted changes
forge approve [--run <dir>]        approve the proposed laws of a round that waits for the approval. The round continues.
forge answer [--run <dir>]         continue a round that waits for your answers to the questions of mode me. Write the answers file first.
forge conform [--run <dir>]        run the conformance tests of the run on the code as it is now, for example after a rebase. It starts no round and changes no code. Exit code 1 when a repo does not pass.
forge remove [--run <dir>] [--yes] [--force] [--plan]   stop the run, delete the worktrees forge made for it and the worktrees of its added pull requests, then delete the run folder. A worktree that stays loses its conformance tests. Branches stay. Asks y/N on a terminal; --yes skips the question; --force also deletes worktrees with uncommitted changes; --plan prints the plan as JSON and changes nothing.
forge bend <dir> | forge bend --laws <dir>
forge pbt <law-dir>                run laws/<slug>/pbt.mjs on MODEL.bend and on broken copies of it, and say whether the test is strong
forge doctor                       check hc, configured agents, bend, fast-check, git, whether the decision vault answers, and its backup
forge models [--run <dir>]         the model and the effort of each role, from models.json in the forge home (or for one run)
forge models set [--run <dir>] <role | default> [--agent <name | default | global>] [--model <name | default | global>] [--effort <level | default | global>]   change one row of agents.json, models.json, or per-run overrides
forge models reset --run <dir> [role | default]   remove per-run overrides from a run
forge loops                        the limit of each loop, from loops.json in the forge home
forge loops set <key> <number>     change one number of loops.json. It holds for every run, from its next use
forge settings [--main <dir>] [--run <dir>] [--json]   the explore default, the models, the loop limits, the test command, and the vault setting
forge slot run [--class light|medium|heavy|ci | --tool <name>] [--label <text>] [--max-wait <duration>] -- <command>...   run a heavy command in the machine-wide queue
forge slot report                  the peak memory of each class, and why jobs waited
forge build                        rebuild the forge program (run ~/.local/bin/forge build yourself)
forge help                         this list
`

// Main runs the command with the real outside parts and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	env, err := DefaultEnv()
	if err != nil {
		fmt.Fprintf(stderr, "forge: %v\n", err)
		return exitRefused
	}
	return env.Run(args, stdout, stderr)
}

// DefaultEnv returns the Env of a real run.
func DefaultEnv() (Env, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Env{}, fmt.Errorf("find the working folder: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return Env{}, fmt.Errorf("find the forge program: %w", err)
	}
	return Env{
		Cwd:        cwd,
		Getenv:     os.Getenv,
		Executable: exe,
		Home:       rules.Home(),
		Hc:         hc.New(nil),
		Stdin:      os.Stdin,
		IsTerminal: stdinIsTerminal,
	}, nil
}

// stdinIsTerminal reports whether the standard input is a terminal.
func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// Run runs one command and returns its exit code.
func (e Env) Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return exitOK
	}
	name, rest := args[0], args[1:]
	h, ok := commands[name]
	if !ok {
		fmt.Fprintf(stderr, "forge: unknown command %q. Run forge help for the list.\n", name)
		return exitUsage
	}
	err := e.guardAgent(name)
	if err == nil {
		err = h(e, rest, stdout)
	}
	return report(err, stderr)
}

// report prints the message of an error and returns its exit code.
func report(err error, stderr io.Writer) int {
	if err == nil {
		return exitOK
	}
	var ee exitError
	if errors.As(err, &ee) {
		if ee.msg != "" {
			fmt.Fprintf(stderr, "forge: %s\n", ee.msg)
		}
		return ee.code
	}
	fmt.Fprintf(stderr, "forge: %v\n", err)
	return exitRefused
}

// guardAgent refuses a command that changes a run when an agent runs it.
// The driver is allowed, because forge started it.
func (e Env) guardAgent(name string) error {
	node := e.env("FORGE_NODE")
	if node == "" || node == "drive" || !agentDenied[name] {
		return nil
	}
	return refusef("this command is for the user, not for an agent")
}

// env reads one environment variable, or "" when Getenv is not set.
func (e Env) env(name string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(name)
}

// deps returns the outside parts of the driver.
func (e Env) deps() drive.Deps {
	if e.NewDeps != nil {
		return e.NewDeps(e.Home)
	}
	return drive.Defaults(e.Home)
}

// loginPath returns the login shell PATH.
func (e Env) loginPath() []string {
	if e.LoginPath != nil {
		return e.LoginPath()
	}
	return rules.LoginShellPath()
}

// absPath returns p as an absolute path, relative to the working folder.
func (e Env) absPath(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(e.Cwd, p)
}

// mainOf returns the main folder: the flag value, else the main checkout of the working folder,
// else the working folder itself.
func (e Env) mainOf(flagged string) string {
	if flagged != "" {
		return e.absPath(flagged)
	}
	if gitx.IsRepo(e.Cwd) {
		if m, err := gitx.MainCheckout(e.Cwd); err == nil {
			return m
		}
	}
	return e.Cwd
}

// findRun returns the run that arg names, or the run of the working folder when arg is "".
// The bool is true for a run of the earlier program.
func (e Env) findRun(arg string) (store.Run, bool, error) {
	if arg != "" {
		if dir := e.absPath(arg); isDir(dir) && view.IsOldRun(dir) {
			return store.Run{Dir: dir}, true, nil
		}
	}
	run, err := store.FindRun(arg, e.Cwd)
	if err != nil {
		return store.Run{}, false, refusef("%v", err)
	}
	return run, view.IsOldRun(run.Dir), nil
}

// stopRun signals the driver of the run when one is alive, then stops the open nodes of the run.
func (e Env) stopRun(run store.Run, out io.Writer) error {
	if pid, alive := store.DriverPID(run); alive {
		proc, err := os.FindProcess(pid)
		if err != nil {
			return fmt.Errorf("find driver %d: %w", pid, err)
		}
		if err := proc.Signal(syscall.SIGTERM); err != nil {
			return fmt.Errorf("signal driver %d: %w", pid, err)
		}
		fmt.Fprintf(out, "sent stop to driver %d\n", pid)
	}
	deps := e.deps()
	return drive.Stop(run, &deps, "stopped by the user")
}

// writeDriverLine says whether this call started the driver or found it alive.
func writeDriverLine(out io.Writer, started bool) {
	if started {
		fmt.Fprintln(out, "driver started")
		return
	}
	fmt.Fprintln(out, "driver already running")
}

// writeJSON prints v as indented JSON with a final newline.
func writeJSON(out io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	fmt.Fprintf(out, "%s\n", data)
	return nil
}

// projectConfig is the part of <main>/.forge/config.json that the commands read.
type projectConfig struct {
	Explore string
	Test    string
}

// readProjectConfig reads <main>/.forge/config.json. A missing file gives the zero value.
func readProjectConfig(main string) (projectConfig, error) {
	data, err := os.ReadFile(filepath.Join(main, ".forge", "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return projectConfig{}, nil
	}
	if err != nil {
		return projectConfig{}, fmt.Errorf("read config.json: %w", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return projectConfig{}, refusef("config.json is not valid JSON: %v", err)
	}
	var cfg projectConfig
	if v, ok := raw["explore"]; ok {
		if err := json.Unmarshal(v, &cfg.Explore); err != nil {
			return projectConfig{}, refusef("explore in config.json must be text")
		}
	}
	if v, ok := raw["test"]; ok {
		cfg.Test = testCommand(v)
	}
	return cfg, nil
}

// testCommand reads the test key. It is either text, or an object with a command.
func testCommand(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var obj struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Command
	}
	return ""
}

// firstOf returns the first value that is not blank, trimmed. It returns "" when all are blank.
func firstOf(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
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

// exists reports whether anything is at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
