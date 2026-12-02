package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"forge/internal/refs"
	"forge/internal/store"
)

// png is a small image body for the tests.
var pngBytes = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3}

// noNetRefs returns outside calls that fail at once. A test that reaches the network gets an error, never a reply.
func noNetRefs() *refs.Deps {
	return &refs.Deps{
		HTTP: func(req *http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp: lookup " + req.URL.Host + ": no such host")
		},
		Gh:     func(args ...string) (string, error) { return "", errors.New("gh is not faked in this test") },
		Getenv: func(string) string { return "" },
		Now:    func() time.Time { return time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC) },
		Sleep:  func(time.Duration) {},
	}
}

// writeBytes writes a file with its folders, for binary test data.
func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStartWithRefsWritesFilesAndIndex checks that refs: in the front matter and --ref both reach refs/ before the driver starts.
func TestStartWithRefsWritesFilesAndIndex(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	src := t.TempDir()
	notes := filepath.Join(src, "notes.md")
	pic := filepath.Join(src, "pic.png")
	writeFile(t, notes, "Keep it small.\n")
	writeBytes(t, pic, pngBytes)
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "---\nrefs:\n  - "+notes+"\n---\n# Show refs\n\nBody\n")

	code, out, errOut := runCmd(e, "start", req, "--here", "--no-drive", "--ref", pic)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	dir := lastLine(out)
	if _, err := os.Stat(filepath.Join(dir, "refs", "01-notes-md.md")); err != nil {
		t.Errorf("front matter ref not stored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "refs", "02-pic-png.png")); err != nil {
		t.Errorf("--ref file not stored: %v", err)
	}
	index, err := os.ReadFile(filepath.Join(dir, "refs", "INDEX.md"))
	if err != nil || !strings.Contains(string(index), "pic.png") || !strings.Contains(string(index), "notes.md") {
		t.Errorf("INDEX.md = %q, %v", index, err)
	}
	request, err := os.ReadFile(filepath.Join(dir, "request.md"))
	if err != nil || strings.Contains(string(request), "New references") {
		t.Errorf("start must not add the New references line: %q, %v", request, err)
	}
}

// TestStartWithFailedRefStillStarts checks that a reference that forge cannot fetch does not stop the start:
// the run exists, and the reference is a note with the link and the cause.
func TestStartWithFailedRefStillStarts(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "# Failed ref\n")

	code, _, errOut := runCmd(e, "start", req, "--here", "--no-drive", "--ref", "https://docs.invalid/page")
	if code != 0 {
		t.Fatalf("exit %d, want 0: %s", code, errOut)
	}
	dir := filepath.Join(repo, ".forge", "runs", "local-failed-ref")
	items, err := refs.List(dir)
	if err != nil || len(items) != 1 || items[0].Kind != refs.KindNote {
		t.Fatalf("refs = %+v, %v, want one note", items, err)
	}
	note, err := os.ReadFile(filepath.Join(dir, "refs", items[0].File))
	if err != nil || !strings.Contains(string(note), "https://docs.invalid/page\n\nnot fetched: ") || !strings.Contains(string(note), "no such host") {
		t.Errorf("note = %q, %v", note, err)
	}
}

// TestRefsAddThenListJSON checks refs add and refs list --json on a run.
func TestRefsAddThenListJSON(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	dir := startNoDrive(t, e, "# Refs list\n")
	notes := filepath.Join(t.TempDir(), "notes.md")
	writeFile(t, notes, "alpha\n")

	code, out, errOut := runCmd(e, "refs", "add", notes, "--run", dir)
	if code != 0 {
		t.Fatalf("refs add exit %d: %s", code, errOut)
	}
	var added []map[string]any
	if err := json.Unmarshal([]byte(out), &added); err != nil || len(added) != 1 {
		t.Fatalf("refs add printed %q, %v", out, err)
	}

	code, out, errOut = runCmd(e, "refs", "list", "--run", dir, "--json")
	if code != 0 {
		t.Fatalf("refs list exit %d: %s", code, errOut)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("refs list --json: %v: %q", err, out)
	}
	if len(list) != 1 {
		t.Fatalf("list = %q, want one ref", out)
	}
	row := list[0]
	want := map[string]any{"ref": notes, "kind": "file", "title": "notes.md", "file": "01-notes-md.md"}
	for k, v := range want {
		if !reflect.DeepEqual(row[k], v) {
			t.Errorf("row[%q] = %v, want %v", k, row[k], v)
		}
	}
	if _, ok := row["source"]; !ok {
		t.Errorf("row lacks the source field the old list printed: %v", row)
	}
}

// TestFollowupWithRefsNamesNewReferences checks that the follow-up text names the new files.
func TestFollowupWithRefsNamesNewReferences(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	dir := startNoDrive(t, e, "# Follow with refs\n")
	pic := filepath.Join(t.TempDir(), "qa.png")
	writeBytes(t, pic, pngBytes)

	code, out, errOut := runCmd(e, "followup", dir, "Check the screenshot", "--start", "explore", "--ref", pic)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "follow-up 1 saved") {
		t.Fatalf("stdout = %q", out)
	}
	fus, err := store.ReadFollowups(loadRunFile(t, dir))
	if err != nil || len(fus) != 1 {
		t.Fatalf("followups = %+v, %v", fus, err)
	}
	want := "Check the screenshot\n\nNew references: refs/01-qa-png.png"
	if fus[0].Text != want {
		t.Errorf("follow-up text = %q, want %q", fus[0].Text, want)
	}
}

// TestAgentCannotAddRefs checks that an agent is refused refs add and may still list the references.
func TestAgentCannotAddRefs(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	dir := startNoDrive(t, e, "# Agent refs\n")
	notes := filepath.Join(t.TempDir(), "notes.md")
	writeFile(t, notes, "x\n")

	agent := e
	agent.Getenv = func(k string) string {
		if k == "FORGE_NODE" {
			return "code"
		}
		return ""
	}
	code, _, errOut := runCmd(agent, "refs", "add", notes, "--run", dir)
	if code != 1 || !strings.Contains(errOut, "not for an agent") {
		t.Fatalf("agent refs add: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "refs")); !os.IsNotExist(err) {
		t.Errorf("a refused add still made the refs folder")
	}
	if code, _, errOut := runCmd(agent, "refs", "list", "--run", dir, "--json"); code != 0 {
		t.Errorf("agent refs list: exit %d: %s", code, errOut)
	}
}

// TestFrontListReadsRefs checks the "- item" lines under a key of the front matter.
func TestFrontListReadsRefs(t *testing.T) {
	got := frontList("---\nticket: none\nrefs:\n  - https://a\n  - ./b.png\nbase: main\n---\nx", "refs")
	if !reflect.DeepEqual(got, []string{"https://a", "./b.png"}) {
		t.Errorf("frontList = %q", got)
	}
	if got := frontList("---\nticket: none\n---\nx", "refs"); len(got) != 0 {
		t.Errorf("frontList without refs = %q, want none", got)
	}
	if got := frontList("---\nother:\n  - not-a-ref\n---\nx", "refs"); len(got) != 0 {
		t.Errorf("frontList read items of another key: %q", got)
	}
}
