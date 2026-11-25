package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"forge/internal/store"
	"forge/internal/view"
)

// TestFollowupOnStoppedRoundPrintsCloseLine checks the line that a follow-up prints when the newest round is stopped.
func TestFollowupOnStoppedRoundPrintsCloseLine(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Stopped run\n")
	run := loadRunFile(t, dir)
	writeFile(t, run.RoundPath(1), `{"n":1,"start":"explore","step":"explore","status":"stopped","stopReason":"needs the user","nodes":[]}`)
	code, out, errOut := runCmd(e, "followup", dir, "Also do the second part")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	want := "round 1 is stopped: this follow-up closes it and starts round 2 at explore"
	if !strings.Contains(out, want) {
		t.Fatalf("stdout = %q, want the line %q", out, want)
	}
}

// TestStatusShowsClosedRoundThenRunningRound checks the status JSON of a run whose stopped round is closed.
func TestStatusShowsClosedRoundThenRunningRound(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Closed run\n")
	run := loadRunFile(t, dir)
	writeFile(t, run.RoundPath(1), `{"n":1,"start":"explore","step":"explore","status":"stopped","stopReason":"closed by a follow-up: needs the user","closed":true,"nodes":[]}`)
	writeFile(t, run.RoundPath(2), `{"n":2,"start":"explore","step":"explore","status":"running","followup":{"id":1,"text":"also do Y","start":"explore"},"nodes":[]}`)
	code, out, errOut := runCmd(e, "status", "--run", dir, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var st view.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status is not JSON: %v\n%s", err, out)
	}
	if len(st.Rounds) != 2 {
		t.Fatalf("rounds = %d, want 2: %s", len(st.Rounds), out)
	}
	if st.Rounds[0].Status != "stopped" || st.Rounds[0].StopReason != "closed by a follow-up: needs the user" {
		t.Fatalf("round 1 = %+v, want stopped with the closed reason", st.Rounds[0])
	}
	if st.Rounds[1].Status != "running" || st.Status != "running" {
		t.Fatalf("round 2 status = %s, run status = %s, want running", st.Rounds[1].Status, st.Status)
	}
}

// TestNeedsUserFalseWhenNewestRoundRuns checks that a closed round does not make the run need the user.
func TestNeedsUserFalseWhenNewestRoundRuns(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Needs run\n")
	run := loadRunFile(t, dir)
	running := store.Round{N: 2, Status: store.RoundRunning}
	if needsUser(run, running, true) {
		t.Fatal("needsUser is true for a run whose newest round runs")
	}
	closed := store.Round{N: 1, Status: store.RoundStopped, Closed: true}
	if !needsUser(run, closed, true) {
		t.Fatal("needsUser is false for a stopped round: the check is too weak")
	}
}
