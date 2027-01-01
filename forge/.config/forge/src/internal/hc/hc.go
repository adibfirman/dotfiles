// Package hc runs the hc CLI, which starts and reads the herdr-app terminals that hold forge agents.
// It is the only package that runs hc, so every other package can test with a Fake.
package hc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Runner runs the hc binary with the given arguments and returns its exit code and output.
// Tests pass a fake Runner so no real terminal starts.
type Runner func(args ...string) (code int, stdout string, stderr string)

// RunOptions describes one terminal that forge starts with hc run.
type RunOptions struct {
	Name     string   // terminal name, at most 32 characters
	Cwd      string   // folder the terminal starts in
	Label    string   // value of the forge= label
	Detached bool     // true starts the terminal without a parent terminal and keeps it alive after the starter ends
	Argv     []string // the command the terminal runs, with its arguments
}

// TabRunOptions describes a terminal started inside a herdr-app tab.
type TabRunOptions struct {
	Space string   // target herdr-app space id (empty = active space)
	Name  string   // tab name shown on desktop and mobile
	Cwd   string   // working folder
	Label string   // value of the forge= label applied via hc label
	Focus bool     // true selects the new tab; false opens it in the background
	Argv  []string // command and arguments
}

// Info is the part of hc get --json that forge reads.
type Info struct {
	State    string // "live" while the terminal runs
	ExitCode *int   // nil while the process runs
	Turn     int    // number of turns the agent has taken; below 1 means it is still starting
	Status   string // status.state, for example "working", "idle", or "done"
	// Cwd is the folder of the program in front, and Program is its file name, for example "claude" or "zsh".
	Cwd     string
	Program string
	// Labels are the labels of the terminal.
	Labels map[string]string
}

// Terminal is one live terminal that hc lists, with the labels that hc get reports.
type Terminal struct {
	Address string
	State   string
	Cwd     string
	Labels  map[string]string
}

// Client is the set of hc calls that forge makes.
type Client interface {
	// Terminals lists the live terminals with their labels and folders.
	Terminals() ([]Terminal, error)
	// Run starts a terminal and returns its address and the raw JSON answer.
	Run(opts RunOptions) (terminal string, raw map[string]any, err error)
	// Read returns the last lines of the terminal screen. Zero lines means the whole screen.
	Read(terminal string, lines int) (string, error)
	// Keys sends key presses to the terminal.
	Keys(terminal string, keys ...string) error
	// Send types text into the terminal.
	Send(terminal, text string) error
	// Get returns the state of the terminal.
	Get(terminal string) (Info, error)
	// Kill ends the terminal.
	Kill(terminal string) error
	// Focus shows the terminal in the herdr-app window and selects it. It runs herdr-app, not hc.
	Focus(terminal string) error
}

// TabRunner is implemented by clients that can start and rename terminals inside herdr-app tabs.
type TabRunner interface {
	RunInTab(opts TabRunOptions) (terminal, tab string, err error)
	RenameTab(tab, name string) error
	Label(terminal, key, value string) error
}

// CLI is the Client that runs the real hc binary through a Runner.
// app runs the herdr-app binary, which Focus uses.
type CLI struct {
	run Runner
	app Runner
}

// New returns a CLI that uses run. A nil run uses the real hc binary.
func New(run Runner) *CLI {
	if run == nil {
		run = execBin("FORGE_HC", "hc")
	}
	return &CLI{run: run, app: execBin("FORGE_HERDR_APP", "herdr-app")}
}

// resolveBin returns bin if it is an explicit path or found on PATH, else checks common install paths
// so GUI-launched processes without ~/.local/bin in PATH still find hc and herdr-app.
func resolveBin(bin string) string {
	if strings.ContainsRune(bin, os.PathSeparator) {
		return bin
	}
	if p, err := exec.LookPath(bin); err == nil {
		return p
	}
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", bin))
	}
	if bin == "herdr-app" {
		candidates = append(candidates,
			"/Applications/Herdr.app/Contents/MacOS/Herdr",
			"/Applications/Agents/Herdr.app/Contents/MacOS/Herdr",
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return c
		}
	}
	return bin
}

// execBin returns a Runner that runs the binary named by envVar, or def when that variable is empty.
// It never uses a shell.
func execBin(envVar, def string) Runner {
	return func(args ...string) (int, string, string) {
		bin := os.Getenv(envVar)
		if bin == "" {
			bin = resolveBin(def)
		}
		cmd := exec.Command(bin, args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			return 0, stdout.String(), stderr.String()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), stdout.String(), stderr.String()
		}
		// The binary did not start, so there is no exit code. Report it as a failure.
		return 1, stdout.String(), stderr.String() + err.Error()
	}
}

// call runs one hc command and turns a non-zero exit into an error with the stderr text.
func (c *CLI) call(args ...string) (string, error) {
	code, stdout, stderr := c.run(args...)
	if code != 0 {
		return "", fmt.Errorf("hc %s: exit %d: %s", args[0], code, strings.TrimSpace(stderr))
	}
	return stdout, nil
}

// Run starts a terminal with hc run and returns its address.
// The address is the first of id, terminal, or address in the JSON answer, else the name.
func (c *CLI) Run(opts RunOptions) (string, map[string]any, error) {
	args := []string{"run", "--bg", "--json", "--name", opts.Name, "--cwd", opts.Cwd, "--label", "forge=" + opts.Label}
	if opts.Detached {
		args = append(args, "--no-parent", "--outlive-parent", "--no-notify")
	}
	args = append(args, opts.Argv...)
	out, err := c.call(args...)
	if err != nil {
		return "", nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return "", nil, fmt.Errorf("hc run: answer is not a JSON object: %w", err)
	}
	for _, key := range []string{"id", "terminal", "address"} {
		if s, ok := raw[key].(string); ok && s != "" {
			return s, raw, nil
		}
	}
	return opts.Name, raw, nil
}

// FirstMessageSent reads first_message.sent from the answer of Run.
// known is false when the answer has no such field.
func FirstMessageSent(raw map[string]any) (sent bool, known bool) {
	first, ok := raw["first_message"].(map[string]any)
	if !ok {
		return false, false
	}
	sent, known = first["sent"].(bool)
	return sent, known
}

// Read returns the last lines of a terminal screen with hc read.
func (c *CLI) Read(terminal string, lines int) (string, error) {
	return c.call("read", "--lines", strconv.Itoa(lines), terminal)
}

// Keys sends key presses to a terminal with hc keys.
func (c *CLI) Keys(terminal string, keys ...string) error {
	_, err := c.call(append([]string{"keys", terminal}, keys...)...)
	return err
}

// Send types text into a terminal with hc send.
func (c *CLI) Send(terminal, text string) error {
	_, err := c.call("send", terminal, text)
	return err
}

// hcGet is the JSON shape of hc get --json. Only the fields forge reads are listed.
type hcGet struct {
	State    string `json:"state"`
	ExitCode *int   `json:"exit_code"`
	Turn     int    `json:"turn"`
	Status   struct {
		State string `json:"state"`
	} `json:"status"`
	Cwd        string            `json:"cwd"`
	Labels     map[string]string `json:"labels"`
	Foreground struct {
		Argv []string `json:"argv"`
		Cwd  string   `json:"cwd"`
	} `json:"foreground"`
}

// Get reads the state of a terminal with hc get --json.
func (c *CLI) Get(terminal string) (Info, error) {
	out, err := c.call("get", terminal, "--json")
	if err != nil {
		return Info{}, err
	}
	var got hcGet
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		return Info{}, fmt.Errorf("hc get: answer is not JSON: %w", err)
	}
	info := Info{
		State: got.State, ExitCode: got.ExitCode, Turn: got.Turn, Status: got.Status.State,
		Cwd: got.Foreground.Cwd, Labels: got.Labels,
	}
	if info.Cwd == "" {
		info.Cwd = got.Cwd
	}
	if argv := got.Foreground.Argv; len(argv) > 0 {
		// A login shell has a "-" in front of its name.
		info.Program = strings.TrimPrefix(filepath.Base(argv[0]), "-")
	}
	return info, nil
}

// hcList is the JSON shape of hc ls --json. Only the fields forge reads are listed.
type hcList struct {
	Terminals []struct {
		Address string `json:"address"`
		Cwd     string `json:"cwd"`
		State   string `json:"state"`
	} `json:"terminals"`
}

// Terminals lists terminals with hc ls --json.
// hc ls has no labels, so each live terminal also runs hc get --json to read them.
// A terminal whose hc get fails is skipped.
func (c *CLI) Terminals() ([]Terminal, error) {
	out, err := c.call("ls", "--json")
	if err != nil {
		return nil, err
	}
	var list hcList
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("hc ls: answer is not JSON: %w", err)
	}
	var terms []Terminal
	for _, t := range list.Terminals {
		if t.State != "live" {
			continue
		}
		got, err := c.call("get", t.Address, "--json")
		if err != nil {
			continue
		}
		var info struct {
			Labels map[string]string `json:"labels"`
		}
		if err := json.Unmarshal([]byte(got), &info); err != nil {
			continue
		}
		terms = append(terms, Terminal{Address: t.Address, State: t.State, Cwd: t.Cwd, Labels: info.Labels})
	}
	return terms, nil
}

// Kill ends a terminal with hc kill.
func (c *CLI) Kill(terminal string) error {
	_, err := c.call("kill", terminal)
	return err
}

// Focus shows a terminal in herdr-app with herdr-app do agent.focus.
func (c *CLI) Focus(terminal string) error {
	code, _, stderr := c.app("do", "agent.focus", "--terminal", terminal)
	if code != 0 {
		return fmt.Errorf("herdr-app do agent.focus: exit %d: %s", code, strings.TrimSpace(stderr))
	}
	return nil
}

// Label sets a key=value label on a terminal with hc label.
func (c *CLI) Label(terminal, key, value string) error {
	_, err := c.call("label", terminal, key+"="+value)
	return err
}

// appDo runs herdr-app do <action> <payload> and returns the parsed JSON answer if non-empty.
func (c *CLI) appDo(action, payload string) (map[string]any, error) {
	code, stdout, stderr := c.app("do", action, payload)
	if code != 0 {
		return nil, fmt.Errorf("herdr-app do %s: exit %d: %s", action, code, strings.TrimSpace(stderr))
	}
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return nil, nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return nil, fmt.Errorf("herdr-app do %s: answer is not JSON: %w", action, err)
	}
	if errVal, ok := raw["error"]; ok && errVal != nil {
		if s, ok := errVal.(string); ok {
			if s != "" {
				return nil, fmt.Errorf("herdr-app do %s: %s", action, s)
			}
		} else if b, ok := errVal.(bool); !ok || b {
			return nil, fmt.Errorf("herdr-app do %s: %v", action, errVal)
		}
	}
	return raw, nil
}

// RenameTab renames a herdr-app tab with herdr-app do tab.rename.
func (c *CLI) RenameTab(tab, name string) error {
	payload, err := json.Marshal(struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}{
		ID:   tab,
		Name: name,
	})
	if err != nil {
		return err
	}
	_, err = c.appDo("tab.rename", string(payload))
	return err
}

type appLSResponse struct {
	Spaces []appSpace `json:"spaces"`
}

type appSpace struct {
	ID   string   `json:"id"`
	Tabs []appTab `json:"tabs"`
}

type appTab struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Terminals []appTerminal `json:"terminals"`
}

type appTerminal struct {
	Terminal string `json:"terminal"`
}

// appLS runs herdr-app ls and parses its JSON output.
func (c *CLI) appLS() (appLSResponse, error) {
	code, stdout, stderr := c.app("ls")
	if code != 0 {
		return appLSResponse{}, fmt.Errorf("herdr-app ls: exit %d: %s", code, strings.TrimSpace(stderr))
	}
	var resp appLSResponse
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil {
		return appLSResponse{}, fmt.Errorf("herdr-app ls: answer is not JSON: %w", err)
	}
	return resp, nil
}

// findNewTab returns the best new tab not in knownTabs that has a non-empty terminal.
// When knownTab or knownTerm is set, only a matching tab/terminal is accepted.
// When space or name is set (without knownTab/knownTerm), a positive match score is required.
func findNewTab(resp appLSResponse, knownTabs map[string]bool, space, name, knownTab, knownTerm string) (tabID, terminal string, ok bool) {
	minScore := 0
	if knownTab == "" && knownTerm == "" && (space != "" || name != "") {
		minScore = 1
	}
	bestScore := minScore - 1
	for _, sp := range resp.Spaces {
		for _, tb := range sp.Tabs {
			if tb.ID == "" || (knownTab == "" && knownTabs[tb.ID]) {
				continue
			}
			if knownTab != "" && tb.ID != knownTab {
				continue
			}
			termID := ""
			for _, tm := range tb.Terminals {
				if tm.Terminal == "" {
					continue
				}
				if knownTerm != "" && tm.Terminal != knownTerm {
					continue
				}
				termID = tm.Terminal
				break
			}
			if termID == "" {
				continue
			}
			score := 0
			if knownTab != "" && tb.ID == knownTab {
				score += 4
			}
			if knownTerm != "" && termID == knownTerm {
				score += 4
			}
			if space != "" && sp.ID == space {
				score += 2
			}
			if name != "" && tb.Name == name {
				score += 1
			}
			if score > bestScore {
				bestScore = score
				tabID = tb.ID
				terminal = termID
				ok = true
			}
		}
	}
	return tabID, terminal, ok
}

// RunInTab starts a terminal inside a herdr-app tab and optionally labels it with forge=<label>.
func (c *CLI) RunInTab(opts TabRunOptions) (string, string, error) {
	before, err := c.appLS()
	if err != nil {
		return "", "", err
	}
	knownTabs := make(map[string]bool)
	for _, sp := range before.Spaces {
		for _, tb := range sp.Tabs {
			knownTabs[tb.ID] = true
		}
	}

	payloadMap := map[string]any{
		"name":   opts.Name,
		"folder": opts.Cwd,
		"argv":   opts.Argv,
		"focus":  opts.Focus,
	}
	if opts.Space != "" {
		payloadMap["space"] = opts.Space
	}
	payload, err := json.Marshal(payloadMap)
	if err != nil {
		return "", "", err
	}

	raw, err := c.appDo("tab.new", string(payload))
	if err != nil {
		return "", "", err
	}

	var tab, terminal string
	if raw != nil {
		tab, _ = raw["tab"].(string)
		terminal, _ = raw["terminal"].(string)
	}

	if tab == "" || terminal == "" {
		for i := 0; i < 10; i++ {
			if i > 0 {
				time.Sleep(200 * time.Millisecond)
			}
			after, lsErr := c.appLS()
			if lsErr != nil {
				continue
			}
			if foundTab, foundTerm, ok := findNewTab(after, knownTabs, opts.Space, opts.Name, tab, terminal); ok {
				tab = foundTab
				terminal = foundTerm
				break
			}
		}
	}

	if terminal == "" {
		return "", "", errors.New("herdr-app do tab.new: no terminal found for new tab")
	}
	if opts.Label != "" {
		if err := c.Label(terminal, "forge", opts.Label); err != nil {
			return "", "", err
		}
	}
	return terminal, tab, nil
}

// nonNameChars matches the runs of characters that hc does not allow in a terminal name.
var nonNameChars = regexp.MustCompile(`[^a-z0-9_-]+`)

// maxNameLen is the longest terminal name hc accepts.
const maxNameLen = 32

// TerminalName builds the hc terminal name of one try of a node.
// A name longer than 32 characters keeps its first 23 characters and adds 8 hex characters of its hash,
// so two long names do not clash.
func TerminalName(runID string, round int, node string, try int) string {
	full := strings.ToLower(fmt.Sprintf("f-%s-%d-%s-t%d", runID, round, node, try))
	full = nonNameChars.ReplaceAllString(full, "-")
	if len(full) <= maxNameLen {
		return full
	}
	sum := sha256.Sum256([]byte(full))
	return full[:23] + "-" + hex.EncodeToString(sum[:])[:8]
}

// State is what forge knows about an agent terminal.
type State string

const (
	// Working means the agent is starting or busy.
	Working State = "working"
	// Idle means the agent has stopped and waits for input.
	Idle State = "idle"
	// Gone means the terminal has ended or cannot be read.
	Gone State = "gone"
	// Limited means the agent waits at a usage-limit screen. Claude continues by itself after the reset.
	Limited State = "limited"
)

// limitWords are the screen texts of Claude when the account hit a usage limit, in lower case.
var limitWords = []string{"usage limit reached"}

// usageLimited reports whether the last lines of the screen show a usage limit. A failed read is no limit.
func usageLimited(c Client, terminal string) bool {
	screen, err := c.Read(terminal, 15)
	if err != nil {
		return false
	}
	low := strings.ToLower(screen)
	for _, w := range limitWords {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// getTries is how often AgentState asks hc get before it gives up.
const getTries = 3

// getPause is the wait between two hc get tries.
const getPause = 200 * time.Millisecond

// AgentState returns the state of an agent terminal.
// It tries hc get up to 3 times, with a pause between tries. A nil sleep uses time.Sleep.
func AgentState(c Client, terminal string, sleep func(time.Duration)) State {
	if sleep == nil {
		sleep = time.Sleep
	}
	info, err := getWithRetry(c, terminal, sleep)
	if err != nil {
		return Gone
	}
	if info.State != "live" || info.ExitCode != nil {
		return Gone
	}
	if info.Turn < 1 {
		return Working
	}
	switch info.Status {
	case "done", "idle", "blocked", "error":
		if usageLimited(c, terminal) {
			return Limited
		}
		return Idle
	}
	return Working
}

// getWithRetry calls Get up to getTries times and returns the first good answer.
func getWithRetry(c Client, terminal string, sleep func(time.Duration)) (Info, error) {
	var err error
	for try := 1; try <= getTries; try++ {
		var info Info
		info, err = c.Get(terminal)
		if err == nil {
			return info, nil
		}
		if try < getTries {
			sleep(getPause)
		}
	}
	return Info{}, fmt.Errorf("get %s: %w", terminal, err)
}

// IsLive reports whether the terminal runs: its state is "live" and it has no exit code.
func IsLive(c Client, terminal string) bool {
	info, err := c.Get(terminal)
	if err != nil {
		return false
	}
	return info.State == "live" && info.ExitCode == nil
}

// Fake is a Client for tests of other packages. It records calls and returns scripted answers.
type Fake struct {
	// Calls lists every call as "<method> <arguments>", in order.
	Calls []string
	// Screens holds the screens that Read returns for each terminal, in order.
	// The last screen repeats once the queue has one entry left.
	Screens map[string][]string
	// Infos holds the answer of Get for each terminal. A terminal with no entry has an empty Info.
	Infos map[string]Info
	// Errs makes a method return the error for it. Keys are "Run", "Read", "Keys", "Send", "Get", "Kill", "Focus", and "Terminals".
	Errs map[string]error
	// RunAnswer is the raw JSON answer that Run returns.
	RunAnswer map[string]any
	// Terms is the list that Terminals returns.
	Terms []Terminal
}

// Terminals records the call and returns the scripted terminals.
func (f *Fake) Terminals() ([]Terminal, error) {
	f.Calls = append(f.Calls, "Terminals")
	if err := f.Errs["Terminals"]; err != nil {
		return nil, err
	}
	return f.Terms, nil
}

// Run records the call and returns the name as the terminal address.
func (f *Fake) Run(opts RunOptions) (string, map[string]any, error) {
	f.Calls = append(f.Calls, "Run "+opts.Name)
	if err := f.Errs["Run"]; err != nil {
		return "", nil, err
	}
	return opts.Name, f.RunAnswer, nil
}

// Read records the call and returns the next scripted screen for the terminal.
func (f *Fake) Read(terminal string, lines int) (string, error) {
	f.Calls = append(f.Calls, fmt.Sprintf("Read %s %d", terminal, lines))
	if err := f.Errs["Read"]; err != nil {
		return "", err
	}
	queue := f.Screens[terminal]
	if len(queue) == 0 {
		return "", nil
	}
	screen := queue[0]
	if len(queue) > 1 {
		f.Screens[terminal] = queue[1:]
	}
	return screen, nil
}

// Keys records the call.
func (f *Fake) Keys(terminal string, keys ...string) error {
	f.Calls = append(f.Calls, strings.Join(append([]string{"Keys", terminal}, keys...), " "))
	return f.Errs["Keys"]
}

// Send records the call.
func (f *Fake) Send(terminal, text string) error {
	f.Calls = append(f.Calls, "Send "+terminal+" "+text)
	return f.Errs["Send"]
}

// Get records the call and returns the scripted Info for the terminal.
func (f *Fake) Get(terminal string) (Info, error) {
	f.Calls = append(f.Calls, "Get "+terminal)
	if err := f.Errs["Get"]; err != nil {
		return Info{}, err
	}
	return f.Infos[terminal], nil
}

// Kill records the call.
func (f *Fake) Kill(terminal string) error {
	f.Calls = append(f.Calls, "Kill "+terminal)
	return f.Errs["Kill"]
}

// Focus records the call.
func (f *Fake) Focus(terminal string) error {
	f.Calls = append(f.Calls, "Focus "+terminal)
	return f.Errs["Focus"]
}
