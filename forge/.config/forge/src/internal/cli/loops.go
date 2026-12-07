package cli

import (
	"fmt"
	"io"
	"strconv"

	"forge/internal/rules"
)

// loopsUse is the usage line of forge loops.
const loopsUse = "forge loops | forge loops set <key> <number>"

// cmdLoops prints the limit of each loop, or changes one number of the loops file. The file is <home>/loops.json,
// and it holds for every run: a running driver takes a change at its next use of the number.
func cmdLoops(e Env, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "set" {
		return e.loopsSet(args[1:], out)
	}
	f, err := parseArgs(args, nil, nil)
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("%s", loopsUse)
	}
	file, err := rules.ReadLoops(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	for _, key := range rules.LoopKeys() {
		v, _ := file.Value(key)
		fmt.Fprintf(out, "%s: %d\n", key, v)
	}
	return nil
}

// loopsSet changes one number of the loops file. Only the user runs it: the file holds for every run, so an agent
// gets a refusal.
func (e Env) loopsSet(args []string, out io.Writer) error {
	f, err := parseArgs(args, nil, nil)
	if err != nil {
		return err
	}
	if len(f.pos) != 2 {
		return usagef("%s", loopsUse)
	}
	if node := e.env("FORGE_NODE"); node != "" && node != "drive" {
		return refusef("this command is for the user, not for an agent")
	}
	key := f.pos[0]
	value, err := strconv.Atoi(f.pos[1])
	if err != nil {
		return refusef("%q is not a whole number", f.pos[1])
	}
	file, err := rules.SetLoop(e.Home, key, value)
	if err != nil {
		return refusef("%v", err)
	}
	v, _ := file.Value(key)
	fmt.Fprintf(out, "%s: %d\n", key, v)
	return nil
}
