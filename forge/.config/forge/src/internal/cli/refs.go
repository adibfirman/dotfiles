package cli

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"forge/internal/refs"
)

// refNumRe matches the number of a reference: digits only.
var refNumRe = regexp.MustCompile(`^\d+$`)

// refReq is one list of references, with the folder that a relative file path starts from.
type refReq struct {
	refs []string
	cwd  string
}

// refDeps returns the outside calls of the references: the fake of a test, or the real ones.
func (e Env) refDeps() refs.Deps {
	if e.Refs != nil {
		return *e.Refs
	}
	return refs.DefaultDeps()
}

// fetchRefs fetches each list into the run folder, in order. A source that fails is stored as a note,
// so the error here is a failed write, not a failed fetch.
func (e Env) fetchRefs(runDir string, reqs []refReq) ([]refs.Item, error) {
	added := []refs.Item{}
	for _, r := range reqs {
		got, err := refs.AddFrom(runDir, r.refs, r.cwd, e.refDeps())
		if err != nil {
			return nil, err
		}
		added = append(added, got...)
	}
	return added, nil
}

// newRefLine is the follow-up line that names the new references: "New references: refs/<file>, ...".
func newRefLine(added []refs.Item) string {
	files := make([]string, 0, len(added))
	for _, it := range added {
		files = append(files, "refs/"+it.File)
	}
	return "New references: " + strings.Join(files, ", ")
}

// addRefsTo fetches references into a run folder. It returns the follow-up text, with the line that names them.
func (e Env) addRefsTo(runDir, text string, list []string) (string, error) {
	added, err := e.fetchRefs(runDir, []refReq{{refs: list, cwd: e.Cwd}})
	if err != nil {
		return "", err
	}
	if len(added) == 0 {
		return text, nil
	}
	return text + "\n\n" + newRefLine(added), nil
}

// frontList returns the "- item" lines under key in the front matter, for example one reference per line under refs:.
func frontList(text, key string) []string {
	m := frontMatterRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	keyLine := regexp.MustCompile(`^` + regexp.QuoteMeta(key) + `:\s*$`)
	item := regexp.MustCompile(`^\s*-\s+(.+?)\s*$`)
	lines := strings.Split(m[1], "\n")
	at := -1
	for i, l := range lines {
		if keyLine.MatchString(strings.TrimSpace(l)) {
			at = i
			break
		}
	}
	if at < 0 {
		return nil
	}
	var out []string
	for _, l := range lines[at+1:] {
		kv := item.FindStringSubmatch(l)
		if kv == nil {
			break
		}
		out = append(out, kv[1])
	}
	return out
}

// cmdRefs lists the references of a run, or adds some to it.
// forge refs add <reference>... [--run <dir>], forge refs list [--run <dir>] [--json],
// and forge refs refresh <n> [--run <dir>].
func cmdRefs(e Env, args []string, out io.Writer) error {
	const use = "forge refs add <reference>... [--run <dir>] | forge refs list [--run <dir>] [--json] | forge refs refresh <n> [--run <dir>]"
	if len(args) == 0 {
		return usagef("%s", use)
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "add":
		f, err := parseArgs(rest, []string{"run"}, nil)
		if err != nil {
			return err
		}
		if len(f.pos) == 0 {
			return usagef("%s", use)
		}
		if node := e.env("FORGE_NODE"); node != "" && node != "drive" {
			return refusef("this command is for the user, not for an agent")
		}
		run, old, err := e.findRun(f.get("run"))
		if err != nil {
			return err
		}
		if old {
			return refusef("an old run is read-only")
		}
		added, err := e.fetchRefs(run.Dir, []refReq{{refs: f.pos, cwd: e.Cwd}})
		if err != nil {
			return err
		}
		return writeJSON(out, added)
	case "list":
		f, err := parseArgs(rest, []string{"run"}, []string{"json"})
		if err != nil {
			return err
		}
		if len(f.pos) > 0 {
			return usagef("%s", use)
		}
		run, _, err := e.findRun(f.get("run"))
		if err != nil {
			return err
		}
		items, err := refs.List(run.Dir)
		if err != nil {
			return err
		}
		if f.flag("json") {
			return writeJSON(out, items)
		}
		for _, it := range items {
			fmt.Fprintf(out, "%d. %s: %s (%s)\n", it.N, it.File, it.Title, it.Kind)
		}
		return nil
	case "refresh":
		f, err := parseArgs(rest, []string{"run"}, nil)
		if err != nil {
			return err
		}
		if len(f.pos) != 1 || !refNumRe.MatchString(f.pos[0]) {
			return usagef("%s", use)
		}
		if node := e.env("FORGE_NODE"); node != "" && node != "drive" {
			return refusef("this command is for the user, not for an agent")
		}
		run, old, err := e.findRun(f.get("run"))
		if err != nil {
			return err
		}
		if old {
			return refusef("an old run is read-only")
		}
		n, err := strconv.Atoi(f.pos[0])
		if err != nil {
			return usagef("%s", use)
		}
		item, err := refs.Refresh(run.Dir, n, e.refDeps())
		if err != nil {
			return err
		}
		return writeJSON(out, item)
	}
	return usagef("%s", use)
}
