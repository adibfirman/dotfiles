package cli

import (
	"slices"
	"strings"
)

// flagSet holds the flags and the plain arguments of one command.
type flagSet struct {
	values map[string][]string
	bools  map[string]bool
	pos    []string
}

// parseArgs splits args into flags and plain arguments. A flag may come before or after the plain
// arguments. valued lists the flags that take a value, and boolean lists the flags that take none.
// Anything else that starts with "--" is a usage error.
func parseArgs(args []string, valued, boolean []string) (flagSet, error) {
	f := flagSet{values: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.pos = append(f.pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "--") {
			f.pos = append(f.pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		switch {
		case slices.Contains(boolean, name):
			if hasVal {
				return f, usagef("--%s takes no value", name)
			}
			f.bools[name] = true
		case slices.Contains(valued, name):
			if !hasVal {
				if i+1 >= len(args) {
					return f, usagef("--%s needs a value", name)
				}
				i++
				val = args[i]
			}
			f.values[name] = append(f.values[name], val)
		default:
			return f, usagef("unknown flag --%s", name)
		}
	}
	return f, nil
}

// get returns the last value of a flag, or "" when it is not given.
func (f flagSet) get(name string) string {
	v := f.values[name]
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// all returns every value of a flag that may repeat.
func (f flagSet) all(name string) []string {
	return f.values[name]
}

// flag reports whether a boolean flag is given.
func (f flagSet) flag(name string) bool {
	return f.bools[name]
}
