package slot

import (
	"path/filepath"
	"strings"
)

// packageTools are the package managers that run installs, scripts, and tool binaries.
var packageTools = map[string]bool{"pnpm": true, "npm": true, "yarn": true, "bun": true}

// installWords are the subcommands of a package manager that install or change packages.
var installWords = map[string]bool{
	"install": true, "i": true, "ci": true, "add": true, "update": true, "up": true, "upgrade": true,
	"remove": true, "rm": true, "uninstall": true, "un": true, "dedupe": true, "rebuild": true,
}

// valueFlags are the package manager flags that take the next argument as their value.
var valueFlags = map[string]bool{"--filter": true, "-F": true, "-C": true, "--dir": true, "--prefix": true, "--workspace": true, "--cwd": true}

// neverEndWords mark a script that may never exit, such as a dev server or a watcher.
var neverEndWords = []string{"dev", "start", "serve", "preview", "watch", "storybook"}

// neverEndArgs are arguments that make a test runner, a type checker, or a build tool keep running.
// A short -w is not here: npm and pnpm use it for a workspace (see shortWatch).
var neverEndArgs = map[string]bool{"--watch": true, "--watchAll": true, "--watch-all": true, "watch": true, "show-report": true, "--ui": true}

// shortWatch reports whether a -w means watch. For a package manager it means watch only when the package
// manager runs a tool binary (exec, x, dlx), because npm and pnpm use -w for a workspace.
func shortWatch(tool string, args []string) bool {
	has := false
	for _, a := range args {
		if a == "-w" {
			has = true
			break
		}
	}
	if !has {
		return false
	}
	if !packageTools[tool] {
		return true
	}
	words := plainWords(args)
	return len(words) > 0 && (words[0] == "exec" || words[0] == "x" || words[0] == "dlx")
}

// hasNeverEndArg reports whether an argument makes the command keep running, so it must never hold a slot.
func hasNeverEndArg(args []string) bool {
	for _, a := range args {
		if neverEndArgs[a] {
			return true
		}
	}
	return false
}

// checkWords mark a script that tests or checks the code.
var checkWords = []string{"test", "lint", "check", "tsc", "typecheck", "vet", "e2e"}

// Classify returns the class of a command from its tool name and its arguments.
// A command that may never exit, such as a dev server, gets ClassNone, so it never holds a slot.
func Classify(tool string, args []string) Class {
	tool = filepath.Base(tool)
	if hasNeverEndArg(args) || shortWatch(tool, args) {
		return ClassNone
	}
	if tool == "yarn" && len(args) == 0 {
		// A bare yarn installs the packages. A yarn with only flags, such as yarn --version, does not.
		return ClassHeavy
	}
	words := plainWords(args)
	switch {
	case packageTools[tool]:
		return classifyPackageTool(tool, words)
	case tool == "npx" || tool == "bunx":
		return classifyBinary(words)
	case tool == "go":
		return classifyGo(words)
	case tool == "docker":
		return classifyDocker(words)
	}
	return ClassNone
}

// plainWords returns the arguments that are not flags. A flag that takes a value drops that value too.
func plainWords(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			if valueFlags[a] {
				i++
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

// classifyPackageTool returns the class of a pnpm, npm, yarn, or bun command.
func classifyPackageTool(tool string, words []string) Class {
	if len(words) == 0 {
		return ClassNone
	}
	sub := words[0]
	switch {
	case installWords[sub]:
		return ClassHeavy
	case sub == "test" || sub == "t":
		return ClassMedium
	case sub == "run" || sub == "run-script":
		if len(words) < 2 {
			return ClassNone
		}
		return classifyScript(words[1])
	case sub == "exec" || sub == "x" || sub == "dlx":
		return classifyBinary(words[1:])
	}
	// pnpm, yarn, and bun run a script with no "run" word, and bun build is the bundler.
	return classifyScript(sub)
}

// classifyScript returns the class of a package script by its name.
func classifyScript(name string) Class {
	n := strings.ToLower(name)
	for _, w := range neverEndWords {
		if strings.Contains(n, w) {
			return ClassNone
		}
	}
	if strings.Contains(n, "build") {
		return ClassHeavy
	}
	for _, w := range checkWords {
		if strings.Contains(n, w) {
			return ClassMedium
		}
	}
	return ClassNone
}

// classifyBinary returns the class of a tool binary that npx, bunx, or exec runs.
func classifyBinary(words []string) Class {
	if len(words) == 0 {
		return ClassNone
	}
	name := filepath.Base(words[0])
	if i := strings.LastIndex(name, "@"); i > 0 {
		name = name[:i]
	}
	switch name {
	case "vitest", "jest", "tsc", "vue-tsc", "eslint", "playwright", "mocha", "ava":
		return ClassMedium
	case "next", "vite", "webpack", "rollup", "turbo", "nx", "tsup", "astro", "nuxt":
		for _, w := range words[1:] {
			if w == "build" {
				return ClassHeavy
			}
		}
	}
	return ClassNone
}

// classifyGo returns the class of a go command. go run gets no slot, because it can start a server.
func classifyGo(words []string) Class {
	if len(words) == 0 {
		return ClassNone
	}
	switch words[0] {
	case "build", "install", "test", "vet", "generate":
		return ClassLight
	case "mod":
		if len(words) > 1 && (words[1] == "download" || words[1] == "tidy") {
			return ClassLight
		}
	}
	return ClassNone
}

// classifyDocker returns the class of a docker command. Only an image build is heavy.
func classifyDocker(words []string) Class {
	if len(words) == 0 {
		return ClassNone
	}
	if words[0] == "build" {
		return ClassHeavy
	}
	if words[0] == "buildx" || words[0] == "compose" || words[0] == "image" {
		for _, w := range words[1:] {
			if w == "build" {
				return ClassHeavy
			}
		}
	}
	return ClassNone
}
