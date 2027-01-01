// Package vault sends the vault note of a run to the decision vault: an Obsidian vault on another hc machine.
// The note holds the decisions of the run that the code cannot show. The agents that write SPEC.md put them in
// the section "Vault note". The program adds the frontmatter and writes the file.
package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"forge/internal/judge"
	"forge/internal/store"
)

const (
	// FileName is the name of the vault setting file in the forge home.
	FileName = "vault.json"
	// SectionTitle is the title of the spec section that holds the vault note.
	SectionTitle = "Vault note"
	// stateFile is the file in the run folder that keeps the path of the note after the first send.
	stateFile = "vault-note.json"
)

// tops lists the top folders of the vault that a note can go in.
var tops = []string{"__WORK__", "__PERSONAL__"}

// ErrNoNote says that a spec has no vault note: the section is missing, or it has no text after the folder line.
var ErrNoNote = errors.New("the spec has no text under ## " + SectionTitle)

var (
	// machineRe is the form of an hc machine name.
	machineRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// folderLine is the first line of the section: the folder of the note.
	folderLine = regexp.MustCompile(`(?i)^folder:\s*(.*)$`)
	// ticketRe is the form of a branch name that is a ticket code, with the number of a follow-up branch or not.
	ticketRe = regexp.MustCompile(`(?i)^([a-z][a-z0-9]*-[0-9]+)(-[0-9]+)?$`)
	// titleTicketRe is the form of a run title that starts with a ticket code in upper case, in square brackets
	// or not.
	titleTicketRe = regexp.MustCompile(`^\s*\[?([A-Z][A-Z0-9]*-[0-9]+)\b`)
	// topHeading is the form of a heading of level 1 or 2. Such a line in a note would end the section of the note.
	topHeading = regexp.MustCompile(`^#{1,2}\s`)
	// tagsLine is the optional line below the folder line: the tags of the note.
	tagsLine = regexp.MustCompile(`(?i)^tags:\s*(.*)$`)
	// tagRe is the form of a tag in the frontmatter: letters, digits, "_" and "-", in parts with "/" between them.
	// It starts with a letter, so it is never a number.
	tagRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(/[A-Za-z0-9_-]+)*$`)
	// repoRe is the form of a repo name in the frontmatter. It starts with a letter, so it is never a number.
	repoRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)
)

// yamlWords lists the plain words that YAML reads as a value that is not text.
var yamlWords = []string{"true", "false", "null", "yes", "no", "on", "off", "y", "n"}

// Config is the vault setting file.
type Config struct {
	// Machine is the hc machine that holds the vault.
	Machine string `json:"machine"`
	// Dir is the vault folder on that machine. A relative path starts in the home folder there.
	Dir string `json:"dir"`
}

// Remote is the set of hc calls on another machine that the vault needs. hc.Remote satisfies it.
type Remote interface {
	// WriteFile writes content as the file on the machine, and makes the missing folders.
	WriteFile(machine, file, content string) error
	// Exec runs one program on the machine, without a shell, and returns what it wrote to stdout.
	Exec(machine string, argv ...string) (string, error)
}

// Note is the vault note of a spec.
type Note struct {
	// Folder is the folder of the note in the vault, for example __WORK__/payment.
	Folder string
	// Tags lists the tags of the note, from the line `Tags:` below the folder line. It is empty with no such line.
	Tags []string
	// Body is the text of the note, without the folder line and the tags line.
	Body string
}

// Result says what Send did.
type Result struct {
	// Text is the text of the note file. It is empty when the run has no note.
	Text string
	// Sent is true when the note file was written to the vault.
	Sent bool
	// Machine is the machine of the written file. It is set when Sent is true.
	Machine string
	// Path is the path of the written file on the machine. It is set when Sent is true.
	Path string
	// Why says why nothing was sent, when Sent is false and Send returned no error.
	Why string
}

// state is the content of the state file of a run.
type state struct {
	// Path is the path of the note file, from the vault folder.
	Path string `json:"path"`
}

// ConfigPath returns the path of the vault setting file of a forge home.
func ConfigPath(home string) string { return filepath.Join(home, FileName) }

// ReadConfig reads the vault setting file of a forge home. on is false when the file is missing: the vault is
// then off. A file that is no JSON, that has an unknown key, or that has a bad machine or folder is an error.
func ReadConfig(home string) (cfg Config, on bool, err error) {
	file := ConfigPath(home)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, fmt.Errorf("read the vault file: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, false, fmt.Errorf("the vault file %s is not valid: %w", file, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Config{}, false, fmt.Errorf("the vault file %s is not valid: it has text after the JSON object", file)
	}
	if !machineRe.MatchString(cfg.Machine) {
		return Config{}, false, fmt.Errorf("the vault file %s is not valid: machine must be the name of an hc machine", file)
	}
	if !validDir(cfg.Dir) {
		return Config{}, false, fmt.Errorf("the vault file %s is not valid: dir must be a folder path with no step up", file)
	}
	return cfg, true, nil
}

// validDir reports whether dir can be the vault folder: it has text, it cannot be read as a flag, and it has no
// step up.
func validDir(dir string) bool {
	if dir == "" || strings.HasPrefix(dir, "-") || strings.ContainsAny(dir, "\\\n\r\t\x00") {
		return false
	}
	return !slices.Contains(strings.Split(dir, "/"), "..")
}

// ParseNote reads the vault note of a spec: the section "Vault note". The first line with text is
// `Folder: <top>/<module>`. The next line with text can be `Tags: <tag>, <tag>`. The rest is the body. It returns
// ErrNoNote when the section is missing or has no body, and another error when the folder line is missing or
// names a folder that is not allowed.
func ParseNote(spec string) (Note, error) {
	text, ok := judge.Section(spec, SectionTitle)
	if !ok || text == "" {
		return Note{}, ErrNoNote
	}
	first, rest, _ := strings.Cut(text, "\n")
	m := folderLine.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return Note{}, fmt.Errorf("the first line under ## %s must be `Folder: <top>/<module>`", SectionTitle)
	}
	tags, body := cutTags(rest)
	if body == "" {
		return Note{}, ErrNoNote
	}
	folder := strings.Trim(strings.TrimSpace(m[1]), "`")
	if err := CheckFolder(folder); err != nil {
		return Note{}, err
	}
	return Note{Folder: folder, Tags: tags, Body: body}, nil
}

// cutTags takes the optional line `Tags: <tag>, <tag>` from the start of the text below the folder line. It
// returns the tags that have the form of a tag, each one time, and the rest of the text as the body. A "#" in
// front of a tag, and brackets, quotes, and backticks around it, are left out.
func cutTags(rest string) (tags []string, body string) {
	body = strings.TrimSpace(rest)
	first, after, _ := strings.Cut(body, "\n")
	m := tagsLine.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return nil, body
	}
	isSep := func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",[]`\"'", r) }
	for _, word := range strings.FieldsFunc(m[1], isSep) {
		tag := strings.TrimPrefix(word, "#")
		same := func(t string) bool { return strings.EqualFold(t, tag) }
		if plainWord(tagRe, tag) && !slices.ContainsFunc(tags, same) {
			tags = append(tags, tag)
		}
	}
	return tags, strings.TrimSpace(after)
}

// plainWord reports whether s can stand in a YAML list with no quotes and stay text: it has the form of re, and
// it is not a word that YAML reads as another value.
func plainWord(re *regexp.Regexp, s string) bool {
	return re.MatchString(s) && !slices.Contains(yamlWords, strings.ToLower(s))
}

// HasSection reports whether the spec has the section "Vault note", with a note or with none. A spec that was
// written before the section existed has none.
func HasSection(spec string) bool {
	_, ok := judge.Section(spec, SectionTitle)
	return ok
}

// AddSection returns the spec with a new section "Vault note" that holds the note, directly after the section
// "Decisions". The first line of the note is `Folder: <top>/<module>`, with a folder that is allowed. A note with
// the folder line only is valid: the spec then has the section, and Send sends nothing. A note with a heading of
// level 1 or 2 is a fault, because that line would start another section of the spec.
func AddSection(spec, note string) (string, error) {
	text := strings.TrimSpace(note)
	first, rest, _ := strings.Cut(text, "\n")
	m := folderLine.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return "", errors.New("the first line of the note must be `Folder: <top>/<module>`")
	}
	if err := CheckFolder(strings.Trim(strings.TrimSpace(m[1]), "`")); err != nil {
		return "", err
	}
	for _, line := range strings.Split(rest, "\n") {
		// The spec reader trims a line before it looks for a heading, so a heading with spaces in front counts too.
		if topHeading.MatchString(strings.TrimSpace(line)) {
			return "", fmt.Errorf("the note has the heading %q: a note has no heading of level 1 or 2", strings.TrimSpace(line))
		}
	}
	return judge.AddSectionAfter(spec, "Decisions", SectionTitle, text), nil
}

// CheckFolder reports why a folder of a vault note is not allowed. The folder is `<top>/<module>`, with more
// levels when needed. The top is __WORK__ or __PERSONAL__, and no part is empty, hidden, or a step up.
func CheckFolder(folder string) error {
	parts := strings.Split(folder, "/")
	if len(parts) < 2 {
		return fmt.Errorf("the vault folder %q must be `<top>/<module>`", folder)
	}
	if !slices.Contains(tops, parts[0]) {
		return fmt.Errorf("the vault folder %q must start with %s", folder, strings.Join(tops, " or "))
	}
	for _, p := range parts {
		if p == "" || p != strings.TrimSpace(p) || strings.HasPrefix(p, ".") || strings.ContainsAny(p, "\\\n\r\t\x00") {
			return fmt.Errorf("the vault folder %q has a part that is not allowed", folder)
		}
	}
	return nil
}

// Ticket returns the ticket code of a branch name, in upper case: the part after the last "/", when it has the
// form of a ticket code. `fix/TEST-571` gives `TEST-571`. It returns "" for a branch with no ticket code.
func Ticket(branch string) string {
	m := ticketRe.FindStringSubmatch(branch[strings.LastIndex(branch, "/")+1:])
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1])
}

// runTicket returns the ticket code of a run: the one of its branch name, or else the one that its title starts
// with. The title `[TEST-84] add the login` gives `TEST-84`. A code in the middle of a title does not count.
func runTicket(run store.Run) string {
	if t := Ticket(run.Branch); t != "" {
		return t
	}
	if m := titleTicketRe.FindStringSubmatch(run.Title); m != nil {
		return m[1]
	}
	return ""
}

// File is what the note file of a run holds.
type File struct {
	// Date is the day of the note, as YYYY-MM-DD.
	Date string
	// Ticket is the ticket code of the run. It is empty for a run with no ticket.
	Ticket string
	// Title is the title of the note.
	Title string
	// Repos lists the repos that the run changes, by folder name.
	Repos []string
	// Tags lists the tags of the note.
	Tags []string
	// Related lists the other notes of the vault that the note links to, by file name without ".md".
	Related []string
	// Body is the text of the note.
	Body string
}

// Render returns the text of the note file: the frontmatter, the title, the line with the related notes, and the
// body. The frontmatter has no ticket line and no repos line when the run has none. The line with the related
// notes is left out when there is none.
func Render(f File) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\ndate: %s\nsource: forge\n", f.Date)
	if f.Ticket != "" {
		fmt.Fprintf(&b, "ticket: %s\n", f.Ticket)
	}
	if len(f.Repos) > 0 {
		fmt.Fprintf(&b, "repos: [%s]\n", strings.Join(f.Repos, ", "))
	}
	fmt.Fprintf(&b, "tags: [%s]\n---\n\n# %s\n\n", strings.Join(f.Tags, ", "), f.Title)
	if len(f.Related) > 0 {
		fmt.Fprintf(&b, "Related: [[%s]]\n\n", strings.Join(f.Related, "]], [["))
	}
	b.WriteString(f.Body + "\n")
	return b.String()
}

// related returns the names of the notes that the note of a run links to: the notes of the vault whose file name
// has the ticket code of the run, without the note itself. A name is the file name without ".md". The names keep
// the order of notes, each one time. A name that would break a link is left out.
func related(notes []string, ticket, self string) []string {
	if ticket == "" {
		return nil
	}
	re := regexp.MustCompile(`(^|[^a-z0-9])` + regexp.QuoteMeta(strings.ToLower(ticket)) + `($|[^0-9])`)
	var out []string
	for _, n := range notes {
		name := strings.TrimSuffix(path.Base(n), ".md")
		if n == self || !re.MatchString(strings.ToLower(name)) || strings.ContainsAny(name, "[]|#^") || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// runRepos returns the folder names of the repos that the run changes, in order, each one time. A name that
// cannot stand in the frontmatter as plain text is left out.
func runRepos(run store.Run) []string {
	var out []string
	for _, r := range run.Repos {
		if name := r.Folder(); plainWord(repoRe, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// Send builds the vault note of the run and writes it to the vault. It writes nothing, and says why in
// Result.Why, when the run has no note or the vault is off. An error means a fault: a setting file or a folder
// that is not valid, or a write that failed. Result.Text has the note file also when it was not sent.
func Send(home string, remote Remote, run store.Run, now time.Time) (Result, error) {
	data, err := os.ReadFile(run.SpecPath())
	if errors.Is(err, fs.ErrNotExist) {
		return Result{Why: "the run has no SPEC.md"}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("read the spec: %w", err)
	}
	note, err := ParseNote(string(data))
	if errors.Is(err, ErrNoNote) {
		return Result{Why: ErrNoNote.Error()}, nil
	}
	if err != nil {
		return Result{}, err
	}
	date := noteDate(run.Created, now)
	doc := File{Date: date, Ticket: runTicket(run), Title: noteTitle(run), Repos: runRepos(run), Tags: note.Tags, Body: note.Body}
	res := Result{Text: Render(doc)}
	cfg, on, err := ReadConfig(home)
	if err != nil {
		return res, err
	}
	if !on || remote == nil {
		res.Why = "the vault is off: no " + FileName + " in the forge home"
		return res, nil
	}
	rel, err := notePath(run, note.Folder, date)
	if err != nil {
		return res, err
	}
	// A list of notes that cannot be read is no fault of the send: the note then has no line with related notes.
	if doc.Ticket != "" {
		if notes, _, err := Notes(home, remote); err == nil {
			doc.Related = related(notes, doc.Ticket, rel)
			res.Text = Render(doc)
		}
	}
	file := path.Join(cfg.Dir, rel)
	if err := remote.WriteFile(cfg.Machine, file, res.Text); err != nil {
		return res, err
	}
	res.Sent, res.Machine, res.Path = true, cfg.Machine, file
	if err := saveNotePath(run, rel); err != nil {
		return res, fmt.Errorf("the note is written, but its path was not saved in the run folder: %w", err)
	}
	return res, nil
}

// Folders lists the folders of the vault that a note can go in, from the vault folder, in order. on is false
// when the vault is off. It runs find on the machine, and it leaves the hidden folders out.
func Folders(home string, remote Remote) (folders []string, on bool, err error) {
	cfg, on, err := ReadConfig(home)
	if err != nil || !on || remote == nil {
		return nil, false, err
	}
	out, err := remote.Exec(cfg.Machine, "find", cfg.Dir, "-type", "d", "-not", "-path", "*/.*")
	if err != nil {
		return nil, true, err
	}
	root := strings.TrimRight(cfg.Dir, "/") + "/"
	for _, line := range strings.Split(out, "\n") {
		rel, ok := strings.CutPrefix(strings.TrimSpace(line), root)
		if ok && CheckFolder(rel) == nil {
			folders = append(folders, rel)
		}
	}
	sort.Strings(folders)
	return folders, true, nil
}

// Notes lists the notes of the vault, from the vault folder, in order: the .md files in the folders that a note
// can go in. on is false when the vault is off. It runs find on the machine, and it leaves the hidden folders out.
func Notes(home string, remote Remote) (notes []string, on bool, err error) {
	cfg, on, err := ReadConfig(home)
	if err != nil || !on || remote == nil {
		return nil, false, err
	}
	out, err := remote.Exec(cfg.Machine, "find", cfg.Dir, "-type", "f", "-name", "*.md", "-not", "-path", "*/.*")
	if err != nil {
		return nil, true, err
	}
	root := strings.TrimRight(cfg.Dir, "/") + "/"
	for _, line := range strings.Split(out, "\n") {
		rel, ok := strings.CutPrefix(strings.TrimSpace(line), root)
		if ok && strings.HasSuffix(rel, ".md") && CheckFolder(path.Dir(rel)) == nil {
			notes = append(notes, rel)
		}
	}
	sort.Strings(notes)
	return notes, true, nil
}

// Unpushed counts the commits of the vault repo that are on no remote yet. The push of the repo is the backup of
// the vault, so a count above 0 is a backup that waits. on is false when the vault is off. It runs git on the
// machine.
func Unpushed(home string, remote Remote) (n int, on bool, err error) {
	cfg, on, err := ReadConfig(home)
	if err != nil || !on || remote == nil {
		return 0, false, err
	}
	out, err := remote.Exec(cfg.Machine, "git", "-C", cfg.Dir, "rev-list", "--count", "HEAD", "--not", "--remotes")
	if err != nil {
		return 0, true, err
	}
	n, err = strconv.Atoi(strings.TrimSpace(out))
	if err != nil || n < 0 {
		return 0, true, fmt.Errorf("the count of the commits that are not pushed cannot be read: %q", strings.TrimSpace(out))
	}
	return n, true, nil
}

// noteDate returns the day that the run started, as YYYY-MM-DD in the time zone of its start time. It takes the
// day of now when the run has no start time that can be read.
func noteDate(created string, now time.Time) string {
	if t, err := time.Parse(time.RFC3339, created); err == nil {
		return t.Format("2006-01-02")
	}
	return now.Format("2006-01-02")
}

// noteTitle returns the title of the note: the title of the run on one line, or the run id when it has no title.
func noteTitle(run store.Run) string {
	if title := strings.Join(strings.Fields(run.Title), " "); title != "" {
		return title
	}
	return run.ID
}

// notePath returns the path of the note file of the run, from the vault folder. The first send fixes it: a later
// spec with another folder writes the same file, so a run never has two notes.
func notePath(run store.Run, folder, date string) (string, error) {
	data, err := os.ReadFile(filepath.Join(run.Dir, stateFile))
	if err == nil {
		var s state
		if err := json.Unmarshal(data, &s); err != nil {
			return "", fmt.Errorf("the file %s of the run is not valid: %w", stateFile, err)
		}
		if CheckFolder(path.Dir(s.Path)) != nil || !strings.HasSuffix(s.Path, ".md") {
			return "", fmt.Errorf("the file %s of the run is not valid: bad path %q", stateFile, s.Path)
		}
		return s.Path, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read the file %s of the run: %w", stateFile, err)
	}
	if run.ID == "" || strings.HasPrefix(run.ID, ".") || strings.ContainsAny(run.ID, "/\\") {
		return "", fmt.Errorf("the run id %q cannot name a note file", run.ID)
	}
	return path.Join(folder, date+"-"+run.ID+".md"), nil
}

// saveNotePath writes the path of the note file in the state file of the run.
func saveNotePath(run store.Run, rel string) error {
	data, err := json.MarshalIndent(state{Path: rel}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(run.Dir, stateFile), append(data, '\n'), 0o644)
}
