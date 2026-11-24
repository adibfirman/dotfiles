package judge

import (
	"fmt"
	"path"
	"strings"
)

// PlanOrderProblems returns the problems of the After: lines of a plan.
// An After: id that is not a task, a task that names itself, and a circle are problems.
// A circle is checked on the deps of CodeDeps, which hold the After: edges and the file edges.
func PlanOrderProblems(p Plan) []string {
	var problems []string
	ids := map[string]bool{}
	for _, t := range p.Tasks {
		ids[t.ID] = true
	}
	for _, t := range p.Tasks {
		for _, a := range t.After {
			switch {
			case a == t.ID:
				problems = append(problems, fmt.Sprintf("task %s names itself in After:", t.ID))
			case !ids[a]:
				problems = append(problems, fmt.Sprintf("task %s has After: %s, which is not a task of the plan", t.ID, a))
			}
		}
	}
	deps := CodeDeps(p)
	const (
		unvisited = iota
		open
		closed
	)
	state := map[string]int{}
	var stack []string
	var visit func(id string)
	visit = func(id string) {
		state[id] = open
		stack = append(stack, id)
		for _, d := range deps[id] {
			switch state[d] {
			case unvisited:
				visit(d)
			case open:
				problems = append(problems, "the tasks wait for each other in a circle: "+cyclePath(stack, d))
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = closed
	}
	for _, t := range p.Tasks {
		if state[t.ID] == unvisited {
			visit(t.ID)
		}
	}
	return problems
}

// cyclePath returns the ids from start to the end of stack, then start again.
func cyclePath(stack []string, start string) string {
	i := 0
	for j, id := range stack {
		if id == start {
			i = j
			break
		}
	}
	parts := append(append([]string{}, stack[i:]...), start)
	return strings.Join(parts, " -> ")
}

// CodeDeps returns, for each task id, the ids that the task must wait for.
// These are its After: tasks, and every earlier task of the same repo that shares at least one
// path in Files. An After: id that is not another task of the plan is left out here; PlanOrderProblems
// reports it. The ids keep the plan order and each id is listed once.
func CodeDeps(p Plan) map[string][]string {
	index := map[string]int{}
	for i, t := range p.Tasks {
		index[t.ID] = i
	}
	out := map[string][]string{}
	for i, t := range p.Tasks {
		after := map[string]bool{}
		for _, a := range t.After {
			if j, ok := index[a]; ok && j != i {
				after[a] = true
			}
		}
		deps := []string{}
		for j, u := range p.Tasks {
			if j == i {
				continue
			}
			if after[u.ID] || (j < i && strings.EqualFold(u.Repo, t.Repo) && sharesPath(t.Files, u.Files)) {
				deps = append(deps, u.ID)
			}
		}
		out[t.ID] = deps
	}
	return out
}

// sharesPath reports whether two lists of file entries can touch one file. An entry is a file, a folder, or a glob.
// See pathsOverlap.
func sharesPath(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if pathsOverlap(x, y) {
				return true
			}
		}
	}
	return false
}

// pathsOverlap reports whether two Files entries can name the same file. A folder entry holds every path under it,
// so "internal/x/" and "internal/x" hold "internal/x/a.go". A glob entry (*, ?, or [) is compared by the part before
// its first glob character, as a prefix. The comparison is textual on that part, so it may say yes when no file
// matches. A yes only makes two tasks run one after the other.
func pathsOverlap(x, y string) bool {
	px, gx := entryPrefix(x)
	py, gy := entryPrefix(y)
	if gx || gy {
		return strings.HasPrefix(px, py) || strings.HasPrefix(py, px)
	}
	return px == py || strings.HasPrefix(py, px+"/") || strings.HasPrefix(px, py+"/")
}

// entryPrefix returns the path of a Files entry without a leading "./" and without a trailing slash, and whether
// the entry is a glob. For a glob, the path is the part before the first glob character. An empty entry is "".
func entryPrefix(f string) (string, bool) {
	f = strings.TrimPrefix(strings.TrimSpace(f), "./")
	if f == "" {
		return "", false
	}
	if i := strings.IndexAny(f, "*?["); i >= 0 {
		return f[:i], true
	}
	return strings.TrimSuffix(path.Clean(f), "/"), false
}
