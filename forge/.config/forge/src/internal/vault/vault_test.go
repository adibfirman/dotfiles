package vault

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"forge/internal/store"
)

// sent is one file write that the fake remote got.
type sent struct{ machine, file, content string }

// fakeRemote records the file writes and the programs, and answers with fixed values.
type fakeRemote struct {
	writes   []sent
	writeErr error
	execOut  string
	execErr  error
	execArgv [][]string
}

// WriteFile records the write, or returns the fixed error.
func (f *fakeRemote) WriteFile(machine, file, content string) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.writes = append(f.writes, sent{machine, file, content})
	return nil
}

// Exec records the machine and the argv, and returns the fixed answer.
func (f *fakeRemote) Exec(machine string, argv ...string) (string, error) {
	f.execArgv = append(f.execArgv, append([]string{machine}, argv...))
	return f.execOut, f.execErr
}

// onFile is a vault setting file that turns the vault on.
const onFile = `{"machine":"homelab","dir":"vault"}`

// noteBody is the body of the note in noteSpec.
const noteBody = "- One charge per order, because a double tap made two.\n- Open risk: the bank can still send two callbacks."

// noteSpec is a spec with a vault note between two other sections.
const noteSpec = "# Pay once\n\n## Decisions\nD1: one charge per order. (user)\n\n## Vault note\nFolder: __WORK__/payment\n" + noteBody + "\n\n## Out of scope\n- refunds\n"

// noteFile is the note file that newRun and noteSpec give.
const noteFile = "---\ndate: 2026-12-29\nsource: forge\nticket: TEST-571\ntags: []\n---\n\n# [TEST-571] Pay once\n\n" + noteBody + "\n"

// notePathWant is the path of that note file on the machine.
const notePathWant = "vault/__WORK__/payment/2026-12-29-fix-test-571.md"

// testNow is a day after the start of the test run, so a test can tell the two days apart.
var testNow = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

// writeFile writes text to file and fails the test on an error.
func writeFile(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRun returns a run with its own folder. A spec that is not empty is written as its SPEC.md.
func newRun(t *testing.T, spec string) store.Run {
	t.Helper()
	run := store.Run{ID: "fix-test-571", Title: "[TEST-571]  Pay once", Branch: "fix/TEST-571", Created: "2026-12-29T12:27:35+07:00", Dir: t.TempDir()}
	if spec != "" {
		writeFile(t, run.SpecPath(), spec)
	}
	return run
}

// newHome returns a forge home. A vault file that is not empty is written as its vault.json.
func newHome(t *testing.T, vaultFile string) string {
	t.Helper()
	home := t.TempDir()
	if vaultFile != "" {
		writeFile(t, ConfigPath(home), vaultFile)
	}
	return home
}

// TestTicket checks the ticket code that a branch name gives.
func TestTicket(t *testing.T) {
	cases := map[string]string{
		"fix/TEST-571":              "TEST-571",
		"feat/test-84":              "TEST-84",
		"fix/TEST-571-2":            "TEST-571",
		"TEST-9":                    "TEST-9",
		"feat/login-and-ui-and-api": "",
		"main":                      "",
		"":                          "",
	}
	for branch, want := range cases {
		if got := Ticket(branch); got != want {
			t.Errorf("Ticket(%q) = %q, want %q", branch, got, want)
		}
	}
}

// TestRunTicket checks that the branch gives the ticket code first, and that the start of the title gives it when
// the branch has none.
func TestRunTicket(t *testing.T) {
	cases := []struct{ branch, title, want string }{
		{"fix/TEST-571", "[TEST-84] add the login", "TEST-571"},
		{"feat/login-and-ui-and-api", "[TEST-84] add the login", "TEST-84"},
		{"feat/login-and-ui-and-api", "  TEST-84: add the login", "TEST-84"},
		{"feat/login-and-ui-and-api", "add the login for TEST-84", ""},
		{"feat/login-and-ui-and-api", "fix the utf-8 names", ""},
		{"main", "", ""},
	}
	for _, c := range cases {
		if got := runTicket(store.Run{Branch: c.branch, Title: c.title}); got != c.want {
			t.Errorf("runTicket(branch %q, title %q) = %q, want %q", c.branch, c.title, got, c.want)
		}
	}
}

// TestParseNote checks the folder and the body that a spec gives, and the specs that have no note.
func TestParseNote(t *testing.T) {
	note, err := ParseNote(noteSpec)
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if note.Folder != "__WORK__/payment" || note.Body != noteBody {
		t.Errorf("note = %+v, want folder __WORK__/payment and the body of the section", note)
	}
	note, err = ParseNote("## Vault note\n\nFolder: `__PERSONAL__/home/lab`\n- Keep the lab on one machine.\n")
	if err != nil || note.Folder != "__PERSONAL__/home/lab" {
		t.Errorf("a folder in backticks with 3 levels: got %+v, %v", note, err)
	}
	for name, spec := range map[string]string{
		"no section":       "# T\n\n## Rules\nR1: x.\n",
		"heading only":     "## Vault note\n\n## Rules\nR1: x.\n",
		"folder line only": "## Vault note\nFolder: __WORK__/payment\n\n## Rules\nR1: x.\n",
	} {
		if _, err := ParseNote(spec); !errors.Is(err, ErrNoNote) {
			t.Errorf("%s: err = %v, want ErrNoNote", name, err)
		}
	}
	for _, folder := range []string{"", "payment", "notes/payment", "__WORK__/", "__WORK__/../x", "__WORK__/.obsidian", "/__WORK__/x", "__WORK__/ x"} {
		_, err := ParseNote("## Vault note\nFolder: " + folder + "\n- A decision.\n")
		if err == nil || errors.Is(err, ErrNoNote) {
			t.Errorf("folder %q: err = %v, want a folder fault", folder, err)
		}
	}
	if _, err := ParseNote("## Vault note\n- A decision with no folder line.\n- A second one.\n"); err == nil || errors.Is(err, ErrNoNote) {
		t.Errorf("a missing folder line: err = %v, want a fault", err)
	}
}

// TestRender checks the note file text: with a ticket and with none, and with repos and tags.
func TestRender(t *testing.T) {
	if got := Render(File{Date: "2026-12-29", Ticket: "TEST-571", Title: "[TEST-571] Pay once", Body: noteBody}); got != noteFile {
		t.Errorf("Render with a ticket =\n%s\nwant\n%s", got, noteFile)
	}
	want := "---\ndate: 2026-12-29\nsource: forge\ntags: []\n---\n\n# Pay once\n\n- A decision.\n"
	if got := Render(File{Date: "2026-12-29", Title: "Pay once", Body: "- A decision."}); got != want {
		t.Errorf("Render with no ticket =\n%s\nwant\n%s", got, want)
	}
	want = "---\ndate: 2026-12-29\nsource: forge\nticket: TEST-571\nrepos: [shop-app, pay-service]\ntags: [payment/midtrans, mobile-app]\n---\n\n# Pay once\n\n- A decision.\n"
	got := Render(File{Date: "2026-12-29", Ticket: "TEST-571", Title: "Pay once", Repos: []string{"shop-app", "pay-service"}, Tags: []string{"payment/midtrans", "mobile-app"}, Body: "- A decision."})
	if got != want {
		t.Errorf("Render with repos and tags =\n%s\nwant\n%s", got, want)
	}
}

// TestReadConfig checks the setting file: missing, good, and each fault.
func TestReadConfig(t *testing.T) {
	if _, on, err := ReadConfig(newHome(t, "")); on || err != nil {
		t.Errorf("a missing file: on = %v, err = %v, want off and no error", on, err)
	}
	cfg, on, err := ReadConfig(newHome(t, onFile))
	if err != nil || !on || cfg != (Config{Machine: "homelab", Dir: "vault"}) {
		t.Errorf("a good file: cfg = %+v, on = %v, err = %v", cfg, on, err)
	}
	for name, text := range map[string]string{
		"no JSON":       "machine: homelab",
		"unknown key":   `{"machine":"homelab","dir":"vault","login":"x"}`,
		"second object": onFile + onFile,
		"empty machine": `{"machine":"","dir":"vault"}`,
		"flag machine":  `{"machine":"--on","dir":"vault"}`,
		"empty dir":     `{"machine":"homelab","dir":""}`,
		"flag dir":      `{"machine":"homelab","dir":"-rf"}`,
		"step up":       `{"machine":"homelab","dir":"vault/../x"}`,
	} {
		if _, on, err := ReadConfig(newHome(t, text)); err == nil || on {
			t.Errorf("%s: on = %v, err = %v, want a fault", name, on, err)
		}
	}
}

// TestSendWritesTheNote checks the machine, the path, and the text of the note file, and the result.
func TestSendWritesTheNote(t *testing.T) {
	remote := &fakeRemote{}
	res, err := Send(newHome(t, onFile), remote, newRun(t, noteSpec), testNow)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := []sent{{"homelab", notePathWant, noteFile}}
	if !slices.Equal(remote.writes, want) {
		t.Fatalf("writes = %+v, want %+v", remote.writes, want)
	}
	if !res.Sent || res.Machine != "homelab" || res.Path != notePathWant || res.Text != noteFile || res.Why != "" {
		t.Errorf("result = %+v", res)
	}
}

// TestSendKeepsTheFirstFolder checks that a later spec with another folder writes the same file.
func TestSendKeepsTheFirstFolder(t *testing.T) {
	remote := &fakeRemote{}
	home, run := newHome(t, onFile), newRun(t, noteSpec)
	if _, err := Send(home, remote, run, testNow); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	writeFile(t, run.SpecPath(), strings.Replace(noteSpec, "__WORK__/payment", "__WORK__/checkout", 1))
	res, err := Send(home, remote, run, testNow)
	if err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if len(remote.writes) != 2 || remote.writes[1].file != notePathWant || res.Path != notePathWant {
		t.Errorf("second write = %+v, result path %q, want the first path %q", remote.writes, res.Path, notePathWant)
	}
}

// TestSendWithTheVaultOff checks that the note text comes back and nothing is written, with no setting file and
// with no remote.
func TestSendWithTheVaultOff(t *testing.T) {
	remote := &fakeRemote{}
	res, err := Send(newHome(t, ""), remote, newRun(t, noteSpec), testNow)
	if err != nil || res.Sent || res.Text != noteFile || !strings.Contains(res.Why, FileName) || len(remote.writes) != 0 {
		t.Errorf("no setting file: result = %+v, err = %v, writes = %d", res, err, len(remote.writes))
	}
	res, err = Send(newHome(t, onFile), nil, newRun(t, noteSpec), testNow)
	if err != nil || res.Sent || res.Text != noteFile || res.Why == "" {
		t.Errorf("no remote: result = %+v, err = %v", res, err)
	}
}

// TestSendWithNoNote checks that a run with no spec, and a spec with no note, send nothing and give no text.
func TestSendWithNoNote(t *testing.T) {
	for name, spec := range map[string]string{
		"no spec":          "",
		"no section":       "# T\n\n## Rules\nR1: x.\n",
		"folder line only": "## Vault note\nFolder: __WORK__/payment\n",
	} {
		remote := &fakeRemote{}
		res, err := Send(newHome(t, onFile), remote, newRun(t, spec), testNow)
		if err != nil || res.Sent || res.Text != "" || res.Why == "" || len(remote.writes) != 0 {
			t.Errorf("%s: result = %+v, err = %v, writes = %d", name, res, err, len(remote.writes))
		}
	}
}

// TestSendWithABadFolder checks that a folder outside the allowed tops is a fault and writes nothing.
func TestSendWithABadFolder(t *testing.T) {
	remote := &fakeRemote{}
	spec := strings.Replace(noteSpec, "__WORK__/payment", "notes/payment", 1)
	res, err := Send(newHome(t, onFile), remote, newRun(t, spec), testNow)
	if err == nil || res.Sent || len(remote.writes) != 0 {
		t.Errorf("result = %+v, err = %v, writes = %d, want a fault and no write", res, err, len(remote.writes))
	}
}

// TestSendAfterAFailedWrite checks that a failed write is an error with the note text, and that it does not fix
// the folder: the next send takes the folder of the spec.
func TestSendAfterAFailedWrite(t *testing.T) {
	remote := &fakeRemote{writeErr: errors.New("unknown machine")}
	home, run := newHome(t, onFile), newRun(t, noteSpec)
	res, err := Send(home, remote, run, testNow)
	if err == nil || res.Sent || res.Text != noteFile {
		t.Fatalf("failed write: result = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(run.Dir, stateFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the state file exists after a failed write: %v", err)
	}
	remote.writeErr = nil
	writeFile(t, run.SpecPath(), strings.Replace(noteSpec, "__WORK__/payment", "__WORK__/checkout", 1))
	res, err = Send(home, remote, run, testNow)
	want := "vault/__WORK__/checkout/2026-12-29-fix-test-571.md"
	if err != nil || res.Path != want {
		t.Errorf("send after the fault: path = %q, err = %v, want %q", res.Path, err, want)
	}
}

// TestSendTakesTheDayOfNow checks that a run with no start time gets the day of now.
func TestSendTakesTheDayOfNow(t *testing.T) {
	remote := &fakeRemote{}
	run := newRun(t, noteSpec)
	run.Created = ""
	res, err := Send(newHome(t, onFile), remote, run, testNow)
	want := "vault/__WORK__/payment/2026-12-30-fix-test-571.md"
	if err != nil || res.Path != want || !strings.Contains(res.Text, "date: 2026-12-30\n") {
		t.Errorf("path = %q, err = %v, text =\n%s", res.Path, err, res.Text)
	}
}

// TestFolders checks the find command, and that only the folders under the allowed tops come back, in order.
func TestFolders(t *testing.T) {
	remote := &fakeRemote{execOut: "vault\nvault/notes\nvault/__WORK__\nvault/__WORK__/payment\nvault/__PERSONAL__/home\nvault/__WORK__/auth\n"}
	folders, on, err := Folders(newHome(t, onFile), remote)
	want := []string{"__PERSONAL__/home", "__WORK__/auth", "__WORK__/payment"}
	if err != nil || !on || !slices.Equal(folders, want) {
		t.Errorf("folders = %v, on = %v, err = %v, want %v", folders, on, err, want)
	}
	argv := []string{"homelab", "find", "vault", "-type", "d", "-not", "-path", "*/.*"}
	if len(remote.execArgv) != 1 || !slices.Equal(remote.execArgv[0], argv) {
		t.Errorf("argv = %q, want %q", remote.execArgv, argv)
	}

	off := &fakeRemote{}
	if folders, on, err := Folders(newHome(t, ""), off); on || err != nil || folders != nil || len(off.execArgv) != 0 {
		t.Errorf("the vault off: folders = %v, on = %v, err = %v, calls = %d", folders, on, err, len(off.execArgv))
	}
	if _, on, err := Folders(newHome(t, onFile), &fakeRemote{execErr: errors.New("no answer")}); !on || err == nil {
		t.Errorf("a failed find: on = %v, err = %v, want on and a fault", on, err)
	}
}

// TestNotes checks the find command, and that only the .md files in the folders under the allowed tops come back,
// in order.
func TestNotes(t *testing.T) {
	remote := &fakeRemote{execOut: "vault/notes/idea.md\nvault/__WORK__/payment/2026-12-29-pay-once.md\nvault/__WORK__/top.md\n" +
		"vault/__PERSONAL__/home/lab/2026-12-30-backup.md\nvault/__WORK__/auth/2026-12-01-login.md\nvault/__WORK__/auth/logo.png\n"}
	notes, on, err := Notes(newHome(t, onFile), remote)
	want := []string{"__PERSONAL__/home/lab/2026-12-30-backup.md", "__WORK__/auth/2026-12-01-login.md", "__WORK__/payment/2026-12-29-pay-once.md"}
	if err != nil || !on || !slices.Equal(notes, want) {
		t.Errorf("notes = %v, on = %v, err = %v, want %v", notes, on, err, want)
	}
	argv := []string{"homelab", "find", "vault", "-type", "f", "-name", "*.md", "-not", "-path", "*/.*"}
	if len(remote.execArgv) != 1 || !slices.Equal(remote.execArgv[0], argv) {
		t.Errorf("argv = %q, want %q", remote.execArgv, argv)
	}

	off := &fakeRemote{}
	if notes, on, err := Notes(newHome(t, ""), off); on || err != nil || notes != nil || len(off.execArgv) != 0 {
		t.Errorf("the vault off: notes = %v, on = %v, err = %v, calls = %d", notes, on, err, len(off.execArgv))
	}
	if _, on, err := Notes(newHome(t, onFile), &fakeRemote{execErr: errors.New("no answer")}); !on || err == nil {
		t.Errorf("a failed find: on = %v, err = %v, want on and a fault", on, err)
	}
}

// TestUnpushed checks the git command, the count that comes back, and the fault for an answer that is no count.
func TestUnpushed(t *testing.T) {
	remote := &fakeRemote{execOut: "3\n"}
	n, on, err := Unpushed(newHome(t, onFile), remote)
	if err != nil || !on || n != 3 {
		t.Errorf("n = %d, on = %v, err = %v, want 3", n, on, err)
	}
	argv := []string{"homelab", "git", "-C", "vault", "rev-list", "--count", "HEAD", "--not", "--remotes"}
	if len(remote.execArgv) != 1 || !slices.Equal(remote.execArgv[0], argv) {
		t.Errorf("argv = %q, want %q", remote.execArgv, argv)
	}

	off := &fakeRemote{}
	if n, on, err := Unpushed(newHome(t, ""), off); on || err != nil || n != 0 || len(off.execArgv) != 0 {
		t.Errorf("the vault off: n = %d, on = %v, err = %v, calls = %d", n, on, err, len(off.execArgv))
	}
	if _, on, err := Unpushed(newHome(t, onFile), &fakeRemote{execOut: "fatal: bad revision\n"}); !on || err == nil {
		t.Errorf("an answer that is no count: on = %v, err = %v, want on and a fault", on, err)
	}
	if _, on, err := Unpushed(newHome(t, onFile), &fakeRemote{execErr: errors.New("no answer")}); !on || err == nil {
		t.Errorf("a failed git: on = %v, err = %v, want on and a fault", on, err)
	}
}

// TestHasSection checks that a spec has the section when its heading is there, with a note or with none.
func TestHasSection(t *testing.T) {
	cases := map[string]bool{
		noteSpec:                              true,
		"## Vault note\n\n## Rules\nR1: x.\n": true,
		"# T\n\n## Rules\nR1: x.\n":           false,
		"":                                    false,
	}
	for spec, want := range cases {
		if got := HasSection(spec); got != want {
			t.Errorf("HasSection(%q) = %v, want %v", spec, got, want)
		}
	}
}

// oldSpec is a spec that was written before the section "Vault note" existed.
const oldSpec = "# Pay once\n\n## Decisions\nD1: one charge per order. (user)\n\n## Out of scope\n- refunds\n"

// TestAddSection checks that the note of an old spec goes into a new section after the decisions, that ParseNote
// reads it back, and that a note with the folder line only gives a section with no note.
func TestAddSection(t *testing.T) {
	got, err := AddSection(oldSpec, "\nFolder: __WORK__/payment\n"+noteBody+"\n\n")
	if err != nil {
		t.Fatalf("AddSection: %v", err)
	}
	want := "# Pay once\n\n## Decisions\nD1: one charge per order. (user)\n\n## Vault note\n\nFolder: __WORK__/payment\n" + noteBody + "\n\n## Out of scope\n- refunds\n"
	if got != want {
		t.Errorf("AddSection =\n%q\nwant\n%q", got, want)
	}
	if note, err := ParseNote(got); err != nil || note.Folder != "__WORK__/payment" || note.Body != noteBody {
		t.Errorf("ParseNote of the new spec = %+v, %v, want the folder and the body of the note", note, err)
	}
	got, err = AddSection(oldSpec, "Folder: __WORK__/payment\n")
	if err != nil || !HasSection(got) {
		t.Fatalf("a note with the folder line only: err = %v, section = %v, want no fault and the section", err, HasSection(got))
	}
	if _, err := ParseNote(got); !errors.Is(err, ErrNoNote) {
		t.Errorf("ParseNote of a section with the folder line only: err = %v, want ErrNoNote", err)
	}
}

// TestAddSectionRefusesABadNote checks the notes that must not go into a spec, and that a heading of level 3 in a
// note is allowed.
func TestAddSectionRefusesABadNote(t *testing.T) {
	for name, note := range map[string]string{
		"no text":              "",
		"no folder line":       "- A decision with no folder line.\n",
		"the section title":    "## Vault note\nFolder: __WORK__/payment\n- A decision.\n",
		"a folder not allowed": "Folder: notes/payment\n- A decision.\n",
		"a hidden folder":      "Folder: __WORK__/.obsidian\n- A decision.\n",
		"a heading of level 2": "Folder: __WORK__/payment\n- A decision.\n\n## Rules\nR9: more.\n",
		"a heading of level 1": "Folder: __WORK__/payment\n# New title\n- A decision.\n",
		"an indented heading":  "Folder: __WORK__/payment\n- A decision.\n\n  ## Rules\nR9: more.\n",
	} {
		if got, err := AddSection(oldSpec, note); err == nil {
			t.Errorf("%s: no fault, and the spec is\n%s", name, got)
		}
	}
	if _, err := AddSection(oldSpec, "Folder: __WORK__/payment\n### Why\n- A decision.\n"); err != nil {
		t.Errorf("a heading of level 3 in the note: err = %v, want no fault", err)
	}
}

// TestParseNoteTags checks the tags line below the folder line: the tags that come back, the tags that are left
// out, and the body with no tags line in it.
func TestParseNoteTags(t *testing.T) {
	spec := "## Vault note\nFolder: __WORK__/payment\n\nTags: payment/midtrans, #mobile-app, 1984, true, Payment/Midtrans, bad!tag, a//b\n\n### Context\n- Two taps made two charges.\n"
	note, err := ParseNote(spec)
	if err != nil {
		t.Fatalf("ParseNote: %v", err)
	}
	if want := []string{"payment/midtrans", "mobile-app"}; !slices.Equal(note.Tags, want) {
		t.Errorf("tags = %q, want %q", note.Tags, want)
	}
	if want := "### Context\n- Two taps made two charges."; note.Body != want {
		t.Errorf("body = %q, want %q", note.Body, want)
	}
	note, err = ParseNote("## Vault note\nFolder: __WORK__/payment\nTags: [`auth`, \"login\"]\n- A decision.\n")
	if want := []string{"auth", "login"}; err != nil || !slices.Equal(note.Tags, want) || note.Body != "- A decision." {
		t.Errorf("tags in brackets: note = %+v, err = %v, want the tags %q", note, err, want)
	}
	note, err = ParseNote(noteSpec)
	if err != nil || len(note.Tags) != 0 || note.Body != noteBody {
		t.Errorf("no tags line: note = %+v, err = %v, want no tags and the whole body", note, err)
	}
	if _, err := ParseNote("## Vault note\nFolder: __WORK__/payment\nTags: payment\n\n## Rules\nR1: x.\n"); !errors.Is(err, ErrNoNote) {
		t.Errorf("a folder line and a tags line only: err = %v, want ErrNoNote", err)
	}
}

// TestRunRepos checks the repo names of a run: the folder name of each repo, each one time, and no name that
// cannot stand in the frontmatter as plain text.
func TestRunRepos(t *testing.T) {
	run := store.Run{Repos: []store.Repo{
		{Name: "shop-app", Path: "/work/shop-app"},
		{Name: "pay-service"},
		{Name: "shop-app-pr-7", Path: "/work/shop-app"},
		{Name: "001", Path: "/tmp/001"},
		{Name: "true"},
		{Name: "a b"},
	}}
	if got, want := runRepos(run), []string{"shop-app", "pay-service"}; !slices.Equal(got, want) {
		t.Errorf("runRepos = %q, want %q", got, want)
	}
	if got := runRepos(store.Run{}); len(got) != 0 {
		t.Errorf("runRepos of a run with no repo = %q, want none", got)
	}
}

// TestSendWritesTheTagsAndTheRepos checks that the tags of the spec and the repos of the run go into the
// frontmatter of the note file, and that the tags line is not in the body.
func TestSendWritesTheTagsAndTheRepos(t *testing.T) {
	remote := &fakeRemote{}
	spec := strings.Replace(noteSpec, "Folder: __WORK__/payment\n", "Folder: __WORK__/payment\nTags: payment/midtrans, mobile-app\n", 1)
	run := newRun(t, spec)
	run.Repos = []store.Repo{{Name: "shop-app", Path: "/work/shop-app"}}
	res, err := Send(newHome(t, onFile), remote, run, testNow)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := "---\ndate: 2026-12-29\nsource: forge\nticket: TEST-571\nrepos: [shop-app]\ntags: [payment/midtrans, mobile-app]\n---\n\n# [TEST-571] Pay once\n\n" + noteBody + "\n"
	if len(remote.writes) != 1 || remote.writes[0].content != want || res.Text != want {
		t.Errorf("note file =\n%s\nwant\n%s", res.Text, want)
	}
}

// TestRelated checks which notes of the vault the note of a run links to: the ones with the ticket code in the
// file name, in any folder, without the note itself.
func TestRelated(t *testing.T) {
	notes := []string{
		"__WORK__/analytics/2026-11-01-TEST-571-plan.md",
		"__WORK__/payment/2026-12-29-fix-test-571.md",
		"__WORK__/payment/2026-12-29-test-571-double-tap-recap.md",
		"__WORK__/payment/2026-12-29-test-5710-other.md",
		"__WORK__/payment/2026-12-29-latest-571.md",
		"__WORK__/payment/2026-12-29-test-571-a|b.md",
		"__PERSONAL__/home/2026-12-29-test-571-double-tap-recap.md",
		"__WORK__/payment/2026-12-30-fix-test-571-2.md",
	}
	got := related(notes, "TEST-571", "__WORK__/payment/2026-12-29-fix-test-571.md")
	want := []string{"2026-11-01-TEST-571-plan", "2026-12-29-test-571-double-tap-recap", "2026-12-30-fix-test-571-2"}
	if !slices.Equal(got, want) {
		t.Errorf("related = %q, want %q", got, want)
	}
	if got := related(notes, "", "x.md"); len(got) != 0 {
		t.Errorf("related with no ticket = %q, want none", got)
	}
}

// TestSendAddsTheRelatedNotes checks that the note file links to the other notes of the same ticket, that the
// program reads the note list with one find, and that a list that cannot be read still sends the note.
func TestSendAddsTheRelatedNotes(t *testing.T) {
	remote := &fakeRemote{execOut: "vault/__WORK__/payment/2026-12-29-test-571-double-tap-recap.md\nvault/__WORK__/payment/2026-12-29-fix-test-571.md\nvault/__WORK__/auth/2026-12-01-login.md\n"}
	res, err := Send(newHome(t, onFile), remote, newRun(t, noteSpec), testNow)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := strings.Replace(noteFile, "# [TEST-571] Pay once\n\n", "# [TEST-571] Pay once\n\nRelated: [[2026-12-29-test-571-double-tap-recap]]\n\n", 1)
	if len(remote.writes) != 1 || remote.writes[0].content != want || res.Text != want {
		t.Errorf("note file =\n%s\nwant\n%s", res.Text, want)
	}
	argv := []string{"homelab", "find", "vault", "-type", "f", "-name", "*.md", "-not", "-path", "*/.*"}
	if len(remote.execArgv) != 1 || !slices.Equal(remote.execArgv[0], argv) {
		t.Errorf("argv = %q, want %q", remote.execArgv, argv)
	}

	failed := &fakeRemote{execErr: errors.New("no answer")}
	res, err = Send(newHome(t, onFile), failed, newRun(t, noteSpec), testNow)
	if err != nil || !res.Sent || len(failed.writes) != 1 || failed.writes[0].content != noteFile {
		t.Errorf("a note list that cannot be read: result = %+v, err = %v, want the note with no related line", res, err)
	}
}
