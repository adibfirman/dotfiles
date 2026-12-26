package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"forge/internal/hc"
	"forge/internal/store"
)

// maxTitle is the longest run title, in characters. The earlier program kept 120 characters too.
const maxTitle = 120

// cmdRename changes the title that the run lists show. A new run gets the title in run.json and a new
// registry line. An old run gets only a new registry line, because its folder is read-only for forge.
func cmdRename(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(endFlags(args), []string{"run", "title"}, nil)
	if err != nil {
		return err
	}
	runArg, text, err := renameArgs(f)
	if err != nil {
		return err
	}
	title, err := cleanTitle(text)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(runArg)
	if err != nil {
		return err
	}
	if old {
		if err := store.Rename(run.Dir, title); err != nil {
			return refusef("%v", err)
		}
	} else {
		run.Title = title
		if err := store.SaveRun(run); err != nil {
			return err
		}
		if err := store.Register(run); err != nil {
			return err
		}
		if chat, err := readChatFile(run.Dir); err == nil && chat.Tab != "" {
			if tr, ok := e.Hc.(hc.TabRunner); ok {
				_ = tr.RenameTab(chat.Tab, chatTabTitle(run))
			}
		}
	}
	fmt.Fprintf(out, "renamed: %s\n", title)
	return nil
}

// renameArgs reads the run and the title from the plain arguments. The run comes from --run, or from the
// first plain argument when there is no --run. With no run given, the run is the one of the working folder.
func renameArgs(f flagSet) (string, string, error) {
	run := f.get("run")
	if title := f.get("title"); title != "" {
		switch {
		case len(f.pos) == 0:
			return run, title, nil
		case run == "" && len(f.pos) == 1:
			return f.pos[0], title, nil
		}
		return "", "", usagef(`forge rename [--run <dir>] --title "<title>"`)
	}
	switch {
	case run != "" && len(f.pos) == 1:
		return run, f.pos[0], nil
	case run == "" && len(f.pos) == 1:
		return "", f.pos[0], nil
	case run == "" && len(f.pos) == 2:
		return f.pos[0], f.pos[1], nil
	}
	return "", "", usagef(`forge rename [--run <dir>] "<title>"`)
}

// endFlags puts "--" before a last argument that starts with "--" and is a title, not a flag.
// A flag that needs a value keeps its value: "--title --x" gives the title "--x".
func endFlags(args []string) []string {
	n := len(args)
	if n == 0 {
		return args
	}
	last := args[n-1]
	if !strings.HasPrefix(last, "--") || last == "--run" || last == "--title" ||
		strings.HasPrefix(last, "--run=") || strings.HasPrefix(last, "--title=") {
		return args
	}
	if n >= 2 && (args[n-2] == "--run" || args[n-2] == "--title") {
		return args
	}
	out := append([]string{}, args[:n-1]...)
	return append(append(out, "--"), last)
}

// cleanTitle joins the words of text with one space each, and cuts it to maxTitle characters.
// An empty title is refused.
func cleanTitle(text string) (string, error) {
	t := strings.Join(strings.Fields(text), " ")
	if t == "" {
		return "", refusef("the title is empty")
	}
	if utf8.RuneCountInString(t) > maxTitle {
		t = strings.TrimSpace(string([]rune(t)[:maxTitle]))
	}
	return t, nil
}
