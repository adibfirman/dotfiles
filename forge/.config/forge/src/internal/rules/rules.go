// Package rules builds the deny rules, the models, and the PATH that an agent gets.
// An agent runs in bypass mode, so the deny rules are the only guard it has.
package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// outsideWords matches a script or target name that reaches outside the repo or deletes data.
var outsideWords = regexp.MustCompile(`(?i)(dev|prod|staging|stage|deploy|release|publish|delet|drop|destroy|trigger|push|sync|upload|sonar|insert|seed|migrat|onboard)`)

// safeScriptName is the set of names a script file or a package script may have.
var safeScriptName = regexp.MustCompile(`^[A-Za-z0-9:_.-]+$`)

// safeFileName is the set of names a file in script/ or scripts/ may have.
var safeFileName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// makeTarget matches a Makefile target line. A line with := is a variable, not a target.
var makeTarget = regexp.MustCompile(`(?m)^([A-Za-z0-9_.-]+):([^=]|$)`)

// denyLine matches a "- deny:" or "- !deny:" line of a SOURCES.md text.
var denyLine = regexp.MustCompile(`^-\s+(!?)deny:\s*(.*)$`)

// dirLine matches a "- read:" or "- write:" line of a SOURCES.md text.
var dirLine = regexp.MustCompile(`^-\s+(?:read|write):\s*(.*)$`)

// parenthesis matches a parenthesized comment in a SOURCES.md heading.
var parenthesis = regexp.MustCompile(`\([^)]*\)`)

// toolName matches one word that starts with a capital letter, such as a tool name like WebFetch.
var toolName = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)

// modelLine matches a "- role: model" line of a models.md text.
var modelLine = regexp.MustCompile(`(?m)^-\s+([a-z0-9-]+):\s*([A-Za-z0-9.\-]+)\s*$`)

// interpreters are the programs that may run a script file, each with the file as its argument.
var interpreters = []string{"bash", "sh", "zsh", "python", "python3", "node", "bun"}

// packageManagers are the managers whose script commands get a deny rule.
var packageManagers = []string{"pnpm", "yarn", "bun", "pm"}

// Home returns the forge home: $FORGE_HOME, else ~/.config/forge.
func Home() string {
	if h := os.Getenv("FORGE_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil {
		// Without a home folder the relative path is the only choice left.
		return filepath.Join(".config", "forge")
	}
	return filepath.Join(home, ".config", "forge")
}

// Floor returns the permissions.deny list of a deny floor file.
// A missing file or an empty list is an error, because an agent must never start with no floor.
func Floor(file string) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read deny floor %s: %w", file, err)
	}
	var doc struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse deny floor %s: %w", file, err)
	}
	if len(doc.Permissions.Deny) == 0 {
		return nil, fmt.Errorf("deny floor %s has no permissions.deny rules", file)
	}
	return doc.Permissions.Deny, nil
}

// HardDeny returns the git push forms that no agent may run, whatever the floor says.
func HardDeny() []string {
	return []string{
		"Bash(git push --force:*)",
		"Bash(git push -f:*)",
		"Bash(git push --force-with-lease:*)",
	}
}

// sectionLines calls fn with each trimmed line that is below a "## <names>" heading of a SOURCES.md text
// whose names include "all" or the role. A line above the first heading is never passed.
func sectionLines(role string, text string, fn func(trimmed string)) {
	want := strings.ToLower(strings.TrimSpace(role))
	applies := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			applies = sectionApplies(trimmed, want)
			continue
		}
		if applies {
			fn(trimmed)
		}
	}
}

// sectionApplies reports whether a "## <names>" heading names "all" or the role (lower case).
// The names are split on commas, text in parentheses is removed, and each name is trimmed.
func sectionApplies(heading, role string) bool {
	names := parenthesis.ReplaceAllString(strings.TrimPrefix(heading, "## "), "")
	for _, name := range strings.Split(names, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "all" || (role != "" && name == role) {
			return true
		}
	}
	return false
}

// SourceDenies reads the "- deny:" lines of SOURCES.md texts that apply to the role.
// A section applies when its heading names "all" or the role.
// A "- !deny:" line in a later text removes a rule that an earlier text added.
// Lines with other keys are ignored.
func SourceDenies(role string, texts ...string) []string {
	var rules []string
	for _, text := range texts {
		sectionLines(role, text, func(trimmed string) {
			m := denyLine.FindStringSubmatch(trimmed)
			if m == nil {
				return
			}
			for _, value := range strings.Split(m[2], ",") {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				rule := denyRule(value)
				if m[1] == "!" {
					rules = slices.DeleteFunc(rules, func(r string) bool { return r == rule })
				} else if !slices.Contains(rules, rule) {
					rules = append(rules, rule)
				}
			}
		})
	}
	return rules
}

// SourceDirs returns the "- read:" and "- write:" folders of the SOURCES.md texts that apply to the role.
// A leading "~/" becomes the home folder. The list has no duplicates.
func SourceDirs(role string, texts ...string) []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	for _, text := range texts {
		sectionLines(role, text, func(trimmed string) {
			m := dirLine.FindStringSubmatch(trimmed)
			if m == nil {
				return
			}
			dir := strings.TrimSpace(m[1])
			if dir == "" {
				return
			}
			if home != "" && strings.HasPrefix(dir, "~/") {
				dir = home + dir[1:]
			}
			dirs = appendOnce(dirs, dir)
		})
	}
	return dirs
}

// denyRule turns one value of a "- deny:" line into a rule.
// A tool rule stays as written. A single capitalized word, such as WebFetch, is a tool name and stays as written.
// A claude.ai connector name becomes its MCP server rule.
// Any other value is a Bash command prefix.
func denyRule(value string) string {
	switch {
	case strings.Contains(value, "("), strings.HasPrefix(value, "mcp__"):
		return value
	case toolName.MatchString(value):
		return value
	case strings.HasPrefix(value, "claude.ai "):
		name := strings.ReplaceAll(strings.TrimPrefix(value, "claude.ai "), " ", "_")
		return "mcp__claude_ai_" + name
	default:
		return "Bash(" + value + ":*)"
	}
}

// ScriptDenies returns deny rules for the repo's own scripts that reach outside or delete.
// It covers package.json scripts, files in script/ and scripts/, and Makefile targets.
// A missing or broken package.json gives no rule and no error.
func ScriptDenies(worktree string) []string {
	var commands []string
	commands = append(commands, packageScriptCommands(worktree)...)
	commands = append(commands, scriptFileCommands(worktree)...)
	commands = append(commands, makeTargetCommands(worktree)...)
	return bashRules(commands)
}

// packageScriptCommands returns the run commands of the package.json scripts that reach outside.
// The npm form is the only one with no bare form: `npm <script>` is not a script runner.
func packageScriptCommands(worktree string) []string {
	data, err := os.ReadFile(filepath.Join(worktree, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]json.RawMessage `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil
	}
	names := make([]string, 0, len(pkg.Scripts))
	for name := range pkg.Scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	var commands []string
	for _, s := range names {
		if !safeScriptName.MatchString(s) || !outsideWords.MatchString(s) {
			continue
		}
		commands = append(commands, "npm run "+s)
		for _, pm := range packageManagers {
			commands = append(commands, pm+" run "+s, pm+" "+s)
		}
	}
	return commands
}

// scriptFileCommands returns the run commands of the files in script/ and scripts/ that reach outside.
func scriptFileCommands(worktree string) []string {
	var commands []string
	for _, dir := range []string{"script", "scripts"} {
		entries, err := os.ReadDir(filepath.Join(worktree, dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.Type().IsRegular() || !safeFileName.MatchString(e.Name()) || !outsideWords.MatchString(e.Name()) {
				continue
			}
			path := dir + "/" + e.Name()
			commands = append(commands, "./"+path, path)
			for _, interp := range interpreters {
				commands = append(commands, interp+" "+path)
			}
		}
	}
	return commands
}

// makeTargetCommands returns the `make <target>` commands of the Makefile targets that reach outside.
func makeTargetCommands(worktree string) []string {
	data, err := os.ReadFile(filepath.Join(worktree, "Makefile"))
	if err != nil {
		return nil
	}
	var commands []string
	for _, m := range makeTarget.FindAllSubmatch(data, -1) {
		name := string(m[1])
		if outsideWords.MatchString(name) {
			commands = append(commands, "make "+name)
		}
	}
	return commands
}

// bashRules wraps each command as a Bash rule and drops duplicates, keeping the order.
func bashRules(commands []string) []string {
	var rules []string
	for _, c := range commands {
		rule := "Bash(" + c + ":*)"
		if !slices.Contains(rules, rule) {
			rules = append(rules, rule)
		}
	}
	return rules
}

// WithWrappers adds, behind each Bash prefix rule, the same rule for `rtk` and for `rtk proxy`.
// The rtk hook rewrites a command before a rule is checked, and an agent can type the wrapper itself.
func WithWrappers(rules []string) []string {
	var out []string
	for _, r := range rules {
		out = appendOnce(out, r)
		body, ok := bashBody(r)
		if !ok {
			continue
		}
		out = appendOnce(out, "Bash(rtk "+body+":*)")
		out = appendOnce(out, "Bash(rtk proxy "+body+":*)")
	}
	return out
}

// bashBody returns the command of a Bash(<command>:*) rule.
func bashBody(rule string) (string, bool) {
	if !strings.HasPrefix(rule, "Bash(") || !strings.HasSuffix(rule, ":*)") {
		return "", false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ":*)")
	return body, body != ""
}

// CommandDenied reports whether a command is denied by a Bash rule of deny. The command is trimmed first.
// It is denied when it equals the body of a Bash(<body>:*) rule, or starts with "<body> ".
// It returns the rule that denies it.
func CommandDenied(command string, deny []string) (string, bool) {
	cmd := strings.TrimSpace(command)
	for _, rule := range deny {
		body, ok := bashBody(rule)
		if !ok {
			continue
		}
		if cmd == body || strings.HasPrefix(cmd, body+" ") {
			return rule, true
		}
	}
	return "", false
}

// ShellUnsafe reports whether a command has a shell operator or a newline:
// ; & | a backtick $( > < or a line break. Such a command can chain a second command.
func ShellUnsafe(command string) bool {
	return strings.ContainsAny(command, ";&|`><\n") || strings.Contains(command, "$(")
}

// shellOperators are the characters and pairs that let a command chain or redirect another command.
var shellOperators = []string{";", "&", "|", "`", ">", "<", "$(", "\n"}

// CommandParts splits a command at "&&" and checks each part. It returns the trimmed parts, or the reason
// in plain words when a part is empty or has a shell operator. The reason names the exact characters.
func CommandParts(command string) ([]string, string) {
	var parts []string
	for _, p := range strings.Split(command, "&&") {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, "a part next to && is empty"
		}
		var found []string
		for _, op := range shellOperators {
			if strings.Contains(p, op) {
				found = append(found, fmt.Sprintf("%q", op))
			}
		}
		if len(found) > 0 {
			return nil, "the command has " + strings.Join(found, " and ")
		}
		parts = append(parts, p)
	}
	return parts, ""
}

// StateDenies returns edit rules for the state files of a run, so an agent cannot change them.
// The rule paths are absolute, with the first slash doubled as Claude Code expects.
func StateDenies(runDir, main string) []string {
	run := absPath(runDir)
	files := []string{
		filepath.Join(run, "run.json"),
		run + "/**/round.json",
		filepath.Join(run, "laws", "proved.json"),
		filepath.Join(run, "laws", "approved.json"),
		filepath.Join(run, "laws", "proposal.md"),
		// The answers of the user to the questions of mode me: only the chat of the run writes them.
		filepath.Join(run, "explore", "answers.md"),
		filepath.Join(run, "followups.jsonl"),
		filepath.Join(run, "driver.lock"),
		filepath.Join(absPath(main), ".forge", "config.json"),
	}
	rules := make([]string, 0, len(files))
	for _, f := range files {
		rules = append(rules, "Edit(//"+strings.TrimPrefix(f, "/")+")")
	}
	// The references are fetched once and read by every agent: no agent may change them.
	rules = append(rules, "Edit(//"+strings.TrimPrefix(filepath.Join(run, "refs")+"/**", "/")+")")
	// The copies of the conformance tests are what the program puts back into a worktree: only the program writes
	// them. An agent writes a conformance test in the worktree of its repo.
	rules = append(rules, "Edit(//"+strings.TrimPrefix(filepath.Join(run, "conform")+"/**", "/")+")")
	return rules
}

// absPath returns the absolute form of a path. If the working folder cannot be read, the path stays as given.
func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// ToolDenies returns the tools that no agent may use.
// The plan role keeps the read-only Explore agent, so it may use Agent and Task.
// The questions, fact, and explore roles have no subagent: they get the same denies as every other role.
func ToolDenies(role string) []string {
	if role == "plan" {
		return []string{"AskUserQuestion"}
	}
	return []string{"Agent", "Task", "AskUserQuestion"}
}

// DenyInput holds the folders and the role that Deny needs.
type DenyInput struct {
	Home        string
	Main        string
	RunDir      string
	RunWorktree string
	Cwd         string
	Role        string
}

// Deny returns the full deny list for one agent, with no duplicates.
// It joins the floor, the hard rules, the SOURCES rules, and the script rules, each with its
// wrappers. Then it adds the state rules and the tool rules.
func Deny(in DenyInput) ([]string, error) {
	floor, err := Floor(filepath.Join(in.Home, "deny-floor.json"))
	if err != nil {
		return nil, err
	}
	homeSources, err := os.ReadFile(filepath.Join(in.Home, "SOURCES.md"))
	if err != nil {
		return nil, fmt.Errorf("read home SOURCES.md: %w", err)
	}
	projectSources, err := readOptional(filepath.Join(in.Main, ".forge", "SOURCES.md"))
	if err != nil {
		return nil, err
	}
	var base []string
	base = append(base, floor...)
	base = append(base, HardDeny()...)
	base = append(base, SourceDenies(in.Role, string(homeSources), string(projectSources))...)
	base = append(base, ScriptDenies(in.RunWorktree)...)
	base = append(base, ScriptDenies(in.Cwd)...)
	rules := WithWrappers(base)
	rules = append(rules, StateDenies(in.RunDir, in.Main)...)
	rules = append(rules, ToolDenies(in.Role)...)
	return unique(rules), nil
}

// ModelFor returns the model of a role from models.md texts. A later text wins.
// When the role has no line, the "default" line applies. With neither, it is an error.
func ModelFor(role string, texts ...string) (string, error) {
	models := map[string]string{}
	for _, text := range texts {
		for _, m := range modelLine.FindAllStringSubmatch(text, -1) {
			models[m[1]] = m[2]
		}
	}
	if model, ok := models[role]; ok {
		return model, nil
	}
	if model, ok := models["default"]; ok {
		return model, nil
	}
	return "", fmt.Errorf("models.md has no model for role %s and no default", role)
}

// agentRoles returns the roles that have a model in models.md.
func agentRoles() []string {
	return []string{"questions", "fact", "explore", "model", "laws", "proof", "plan", "code", "fix", "review", "commit", "coordinator"}
}

// Models returns the model of every agent role. It reads <home>/models.md, then <main>/.forge/models.md.
// The home file is required. The project file is optional.
func Models(home, main string) (map[string]string, error) {
	homeText, err := os.ReadFile(filepath.Join(home, "models.md"))
	if err != nil {
		return nil, fmt.Errorf("read home models.md: %w", err)
	}
	projectText, err := readOptional(filepath.Join(main, ".forge", "models.md"))
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, role := range agentRoles() {
		model, err := ModelFor(role, string(homeText), string(projectText))
		if err != nil {
			return nil, err
		}
		out[role] = model
	}
	return out, nil
}

// MCPRole reports whether a role loads the MCP servers.
func MCPRole(role string) bool {
	switch role {
	case "questions", "fact", "explore", "plan", "code", "fix":
		return true
	}
	return false
}

// BareRole reports whether a role starts claude in safe mode: no CLAUDE.md, skills, hooks, or user settings.
// Such a role gets the rules of its prompt from roles/_bare.md and roles/<role>.md only.
func BareRole(role string) bool {
	switch role {
	case "model", "laws", "proof", "commit":
		return true
	}
	return false
}

// AgentPath returns the PATH that an agent gets: ~/.bun/bin when it exists, then the login shell PATH,
// then the PATH of this program. It has no duplicates and no empty entry.
func AgentPath(loginPath func() []string) string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		bun := filepath.Join(home, ".bun", "bin")
		if info, err := os.Stat(bun); err == nil && info.IsDir() {
			dirs = append(dirs, bun)
		}
	}
	if loginPath != nil {
		dirs = append(dirs, loginPath()...)
	}
	dirs = append(dirs, strings.Split(os.Getenv("PATH"), ":")...)
	var out []string
	for _, d := range dirs {
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return strings.Join(out, ":")
}

// LoginShellPath returns the PATH of the user's login shell, or nil on any error.
// It returns nil at once when FORGE_NO_SHELL_ENV is set. The shell may print a banner first,
// so the value comes after a marker.
func LoginShellPath() []string {
	if _, off := os.LookupEnv("FORGE_NO_SHELL_ENV"); off {
		return nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-ilc", `printf '\0FORGE-PATH\0%s' "$PATH"`).Output()
	if err != nil {
		return nil
	}
	parts := strings.Split(string(out), "\x00FORGE-PATH\x00")
	if len(parts) < 2 {
		return nil
	}
	var dirs []string
	for _, d := range strings.Split(strings.TrimSpace(parts[1]), ":") {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// OnPath reports whether an executable file named name is in one of the folders of path.
// The path is a colon-separated list, as $PATH is.
func OnPath(name, path string) bool {
	for _, dir := range strings.Split(path, ":") {
		if dir == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return true
		}
	}
	return false
}

// readOptional returns the file text, or nil when the file does not exist.
func readOptional(file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	return data, nil
}

// appendOnce adds an item to a list when the list does not have it yet.
func appendOnce(list []string, item string) []string {
	if slices.Contains(list, item) {
		return list
	}
	return append(list, item)
}

// unique returns the list without duplicates, keeping the first of each item.
func unique(list []string) []string {
	var out []string
	for _, item := range list {
		out = appendOnce(out, item)
	}
	return out
}
