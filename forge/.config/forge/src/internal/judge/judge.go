// Package judge reads the text that agents write and reports what it says.
// It works on text only: no file access and no other forge package.
// Agents make small form errors, so the readers accept the common forms.
// They never guess content: a missing or unclear part is reported as missing.
package judge

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	headingRe  = regexp.MustCompile(`^(#{1,4})\s+(.*)$`)
	taskHeadRe = regexp.MustCompile(`^(T\d+)\s*[:.\-]\s*(.*)$`)
	listMarkRe = regexp.MustCompile(`^(?:[-*+](?:\s+|$)|\d+\.\s+)`)
	itemRe     = regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+(.*)$`)
	slugRe     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	taskLikeRe = regexp.MustCompile(`^T\d`)
	markRep    = strings.NewReplacer("*", "", "_", "", "`", "")
)

// Law is one law of the spec: a slug, a title, the rules it proves, and its class.
// Class is SEC, RACE, SYNC, STATE, or USER (empty for old 3-field law lines).
// Sec is true when Class is SEC.
type Law struct {
	Slug  string
	Title string
	Rules []string
	Class string
	Sec   bool
}

// lawClasses lists the allowed 4th-field class tags of a law line in laws.md.
var lawClasses = map[string]bool{
	"SEC": true, "RACE": true, "SYNC": true, "STATE": true, "USER": true,
}

// TestLine is one line of "## Tests" of laws.md: what a test must show. Rule is the first field as it is written: the
// id of a rule that has no law, the id of a fact, or a comma list of such ids.
type TestLine struct {
	Rule string
	Text string
}

// IDs returns the ids of rules and facts that the test line names.
func (t TestLine) IDs() []string {
	return splitRules(t.Rule)
}

// Item is one numbered line of a spec section, such as R1 or D2.
type Item struct {
	ID   string
	Text string
}

// Spec is the parsed form of a SPEC.md file.
type Spec struct {
	Title         string
	Rules         []Item
	Decisions     []Item
	UserDecisions []Item
	HasSections   map[string]bool
}

// Task is one task of a plan, with the full text of the task in Body.
// After lists the ids of the tasks that this task needs, from its After: line.
type Task struct {
	ID    string
	Title string
	Repo  string
	Files []string
	After []string
	Body  string
}

// Plan is the parsed form of plan.impl.md.
type Plan struct {
	Tasks        []Task
	TestCommands map[string]string
	Conformance  []ConformLine
}

// ConformLine is one line under "## Conformance" of a plan: the def of the model, the repo, and the path of the
// test file that reads the table of the def. The table itself is only in the run folder.
//
// A line can also be a conformance gap: `- def | repo | none: reason`. Then no test can reach the code of the def
// with no change of the repo. Test is "" and Gap holds the reason.
type ConformLine struct {
	Def  string
	Repo string
	Test string
	Gap  string
}

// Review is the parsed form of a review output.
// Skills lists the skill names of the SKILLS: line, in lower case.
// HasLaws is true when the output has the section ## Laws in the code. Laws holds its lines by slug.
type Review struct {
	Verdict  string
	MustFix  string
	Compare  string
	Mismatch string
	Skills   []string
	HasLaws  bool
	Laws     map[string]LawSite
}

// reviewLabels are the labels of a review output that the readers of a section skip.
var reviewLabels = map[string]bool{"VERDICT": true, "COMPARE": true, "SKILLS": true, "SUMMARY": true, "STATUS": true}

// LawSite is where a review says the code keeps one law.
// None is true when the review says that no code keeps the law. Then File and Line are empty.
// KeptBy lists the decision ids of a none line that says "kept by D<n>": a decision keeps the law, not code.
type LawSite struct {
	File   string
	Line   int
	None   bool
	KeptBy []string
}

// keptByRe finds the words "kept by" in a law line, in any case.
var keptByRe = regexp.MustCompile(`(?i)kept by\s+`)

// decisionIDRe is one decision id, such as D7, in any case.
var decisionIDRe = regexp.MustCompile(`^[Dd]\d+$`)

// Label returns the value of a `LABEL: value` line.
// It accepts a list mark, bold or code marks, and spaces before the label.
// The label matches without case. The value loses its markdown marks and its ends.
func Label(line, label string) (string, bool) {
	return labelValue(line, labelPattern(label))
}

// LastLabel returns the value of the last line of text that has the label.
func LastLabel(text, label string) (string, bool) {
	re := labelPattern(label)
	lines := maskedLines(text)
	for i := len(lines) - 1; i >= 0; i-- {
		if v, ok := labelValue(lines[i], re); ok {
			return v, true
		}
	}
	return "", false
}

// FirstLabel returns the value of the first line of text that has the label.
func FirstLabel(text, label string) (string, bool) {
	re := labelPattern(label)
	for _, line := range maskedLines(text) {
		if v, ok := labelValue(line, re); ok {
			return v, true
		}
	}
	return "", false
}

// Status reads the last STATUS line of an agent output.
// done is true for "done". A "failed" value gives its reason in failReason.
// ok is false when the text has no STATUS line.
func Status(text string) (done bool, failReason string, ok bool) {
	v, found := LastLabel(text, "STATUS")
	if !found {
		return false, "", false
	}
	if v == "done" {
		return true, "", true
	}
	if v == "failed" || strings.HasPrefix(v, "failed:") {
		reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "failed"), ":"))
		if reason == "" {
			reason = "the agent gave no reason"
		}
		return false, reason, true
	}
	return false, "STATUS must be done or failed: <reason>, got: " + v, true
}

// Summary returns the last SUMMARY value that is not empty, or "(no summary)".
func Summary(text string) string {
	re := labelPattern("SUMMARY")
	lines := maskedLines(text)
	for i := len(lines) - 1; i >= 0; i-- {
		if v, ok := labelValue(lines[i], re); ok && v != "" {
			return v
		}
	}
	return "(no summary)"
}

// Section returns the text under the heading with the given title.
// The body ends at the next heading of the same or a higher level.
// Headings of level 1 to 4 count. The title matches without case.
func Section(text, title string) (string, bool) {
	lines := strings.Split(text, "\n")
	start := findHeading(lines, title)
	if start < 0 {
		return "", false
	}
	level, _, _ := heading(lines[start])
	end := sectionEnd(lines, start, level)
	return strings.TrimSpace(strings.Join(lines[start+1:end], "\n")), true
}

// ParseSpec reads the title, the rules, and the decisions of a spec.
// A decision with the mark (user) is a user decision.
func ParseSpec(text string) Spec {
	spec := Spec{HasSections: map[string]bool{}}
	for _, line := range strings.Split(text, "\n") {
		level, title, ok := heading(line)
		if !ok {
			continue
		}
		spec.HasSections[cleanTitle(title)] = true
		if level == 1 && spec.Title == "" {
			spec.Title = cleanTitle(title)
		}
	}
	spec.Rules = sectionItems(text, "Rules", "R")
	spec.Decisions = sectionItems(text, "Decisions", "D")
	for _, d := range spec.Decisions {
		if strings.Contains(strings.ToLower(d.Text), "(user)") {
			spec.UserDecisions = append(spec.UserDecisions, d)
		}
	}
	return spec
}

// CheckSpec returns the problems of a new spec when compared with the old one.
// Each user decision of old must still be in new with the same text.
// The old text can be empty.
func CheckSpec(old, new string) []string {
	var problems []string
	if _, ok := Section(new, "Rules"); !ok {
		problems = append(problems, "the spec has no ## Rules section")
	}
	newSpec := ParseSpec(new)
	if len(newSpec.Rules) == 0 {
		problems = append(problems, "the spec has no rule")
	}
	newByID := map[string]Item{}
	for _, d := range newSpec.Decisions {
		newByID[d.ID] = d
	}
	for _, d := range ParseSpec(old).UserDecisions {
		n, ok := newByID[d.ID]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("user decision %s is missing", d.ID))
		case collapse(n.Text) != collapse(d.Text):
			problems = append(problems, fmt.Sprintf("user decision %s changed", d.ID))
		}
	}
	return problems
}

// AddFollowupNote adds a dated note under ## Follow-ups.
// It creates the section at the end of the spec when the section is missing.
func AddFollowupNote(spec, date, text string) string {
	note := fmt.Sprintf("- %s: %s", date, oneLine(text))
	lines := strings.Split(spec, "\n")
	if start := findHeading(lines, "Follow-ups"); start >= 0 {
		level, _, _ := heading(lines[start])
		end := sectionEnd(lines, start, level)
		insertAt := start + 1
		for j := start + 1; j < end; j++ {
			if strings.TrimSpace(lines[j]) != "" {
				insertAt = j + 1
			}
		}
		out := append([]string{}, lines[:insertAt]...)
		out = append(out, note)
		return strings.Join(append(out, lines[insertAt:]...), "\n")
	}
	base := strings.TrimRight(spec, "\n")
	section := "## Follow-ups\n" + note + "\n"
	if base == "" {
		return section
	}
	return base + "\n\n" + section
}

// AddSectionAfter adds the section ## <title> with the body to the spec, directly after the section with the
// title after. It adds the section at the end of the spec when that section is missing.
func AddSectionAfter(spec, after, title, body string) string {
	section := []string{"## " + title, "", strings.TrimSpace(body), ""}
	lines := strings.Split(spec, "\n")
	if start := findHeading(lines, after); start >= 0 {
		level, _, _ := heading(lines[start])
		end := sectionEnd(lines, start, level)
		out := append([]string{}, lines[:end]...)
		if strings.TrimSpace(lines[end-1]) != "" {
			out = append(out, "")
		}
		out = append(out, section...)
		return strings.Join(append(out, lines[end:]...), "\n")
	}
	base := strings.TrimRight(spec, "\n")
	text := strings.Join(section, "\n")
	if base == "" {
		return text
	}
	return base + "\n\n" + text
}

// ParseLaws reads the laws and the test lines of a laws.md file.
// It returns a problem for each bad line, a bad slug, a duplicate slug, a bad 4th-field class tag, and a law
// with no title.
// A 4th field names the law's class: SEC, RACE, SYNC, STATE, or USER. Old 3-field lines parse with an empty Class.
// The number of laws has no limit.
func ParseLaws(text string) ([]Law, []TestLine, []string) {
	var laws []Law
	var tests []TestLine
	var problems []string
	seen := map[string]bool{}
	body, ok := maskedSection(text, "Laws")
	if !ok {
		problems = append(problems, "laws.md has no ## Laws section")
	} else {
		for _, line := range listLines(body) {
			parts := strings.SplitN(line, "|", 4)
			if len(parts) < 3 {
				problems = append(problems, "bad law line: "+line)
				continue
			}
			class := ""
			if len(parts) == 4 {
				class = strings.ToUpper(strings.TrimSpace(parts[3]))
				if !lawClasses[class] {
					problems = append(problems, "bad law class, the 4th field must be SEC, RACE, SYNC, STATE, or USER: "+line)
					continue
				}
			}
			slug, title := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			switch {
			case len(slug) > 40 || !slugRe.MatchString(slug):
				problems = append(problems, fmt.Sprintf("bad law slug: %q", slug))
			case seen[slug]:
				problems = append(problems, "duplicate law slug: "+slug)
			case title == "":
				problems = append(problems, "law "+slug+" has no title")
			default:
				seen[slug] = true
				laws = append(laws, Law{Slug: slug, Title: title, Rules: splitRules(parts[2]), Class: class, Sec: class == "SEC"})
			}
		}
	}
	if body, ok := maskedSection(text, "Tests"); ok {
		for _, line := range listLines(body) {
			parts := strings.SplitN(line, "|", 2)
			rule := ""
			if len(parts) == 2 {
				rule = strings.TrimSpace(parts[0])
			}
			if rule == "" {
				problems = append(problems, "bad test line: "+line)
				continue
			}
			tests = append(tests, TestLine{Rule: rule, Text: strings.TrimSpace(parts[1])})
		}
	}
	return laws, tests, problems
}

// ParsePlan reads the tasks, the test commands, and the conformance lines of plan.impl.md.
// A task is a heading of level 2 to 4 that starts with T<n>.
func ParsePlan(text string) (Plan, []string) {
	plan := Plan{TestCommands: map[string]string{}}
	var problems []string
	lines := strings.Split(text, "\n")
	masked := maskedLines(text)
	seen := map[string]bool{}
	for i, line := range masked {
		level, title, ok := heading(line)
		if !ok || level < 2 || level > 4 {
			continue
		}
		m := taskHeadRe.FindStringSubmatch(plainTitle(title))
		if m == nil {
			if taskLikeRe.MatchString(plainTitle(title)) {
				problems = append(problems, fmt.Sprintf("heading %q is not a task heading; use T<n>: <title>", strings.TrimSpace(title)))
			}
			continue
		}
		if seen[m[1]] {
			problems = append(problems, "duplicate task "+m[1])
			continue
		}
		seen[m[1]] = true
		end := sectionEnd(masked, i, level)
		body := strings.TrimSpace(strings.Join(lines[i:end], "\n"))
		task := Task{ID: m[1], Title: strings.TrimSpace(m[2]), Body: body}
		repo, hasRepo := FirstLabel(body, "Repo")
		if !hasRepo || repo == "" {
			problems = append(problems, "task "+task.ID+" has no Repo:")
		}
		files, hasFiles := FirstLabel(body, "Files")
		if !hasFiles || files == "" {
			problems = append(problems, "task "+task.ID+" has no Files:")
		}
		task.Repo = repo
		task.Files = splitFiles(files)
		if after, ok := FirstLabel(body, "After"); ok {
			task.After = splitIDs(after)
		}
		plan.Tasks = append(plan.Tasks, task)
	}
	if len(plan.Tasks) == 0 {
		problems = append([]string{"the plan has no task"}, problems...)
	}
	if body, ok := Section(text, "Test commands"); ok {
		for _, line := range listLines(body) {
			repo, cmd, found := strings.Cut(line, ":")
			repo, cmd = strings.TrimSpace(repo), strings.TrimSpace(strings.Trim(cmd, "` \t"))
			if !found || repo == "" || cmd == "" {
				continue
			}
			plan.TestCommands[repo] = cmd
		}
	}
	if body, ok := Section(text, "Conformance"); ok {
		for _, line := range listLines(body) {
			// The third field of a gap is free text, so the line is cut only at its first two bars.
			parts := strings.SplitN(line, "|", 3)
			third := ""
			if len(parts) == 3 {
				third = strings.TrimSpace(parts[2])
			}
			for i := range parts {
				parts[i] = strings.Trim(parts[i], "` \t")
			}
			if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
				problems = append(problems, badConformLine(line))
				continue
			}
			// A reason can end with a name in backticks. Only a field that is in backticks as a whole loses them.
			if strings.HasPrefix(third, "`") {
				third = parts[2]
			}
			reason, gap := conformGapReason(third)
			switch {
			case gap && reason == "":
				problems = append(problems, "a conformance gap needs a reason: "+line+" (write it as `- def | repo | none: why no test can reach the code with no change of the repo`)")
			case gap:
				plan.Conformance = append(plan.Conformance, ConformLine{Def: parts[0], Repo: parts[1], Gap: reason})
			case strings.Contains(parts[2], "|"):
				problems = append(problems, badConformLine(line))
			default:
				plan.Conformance = append(plan.Conformance, ConformLine{Def: parts[0], Repo: parts[1], Test: parts[2]})
			}
		}
	}
	return plan, problems
}

// badConformLine is the problem text of a conformance line with the wrong number of fields.
func badConformLine(line string) string {
	return "bad line under Conformance: " + line + " (write it as `- def | repo | path of the test file`; the line names no table file)"
}

// conformGapReason reads the third field of a conformance line. A field that is `none`, or that starts with
// `none:`, is a conformance gap, and the text after the colon is its reason. Any other field is a test path.
func conformGapReason(field string) (reason string, gap bool) {
	rest, ok := strings.CutPrefix(field, "none")
	if !ok {
		return "", false
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", true
	}
	if rest, ok = strings.CutPrefix(rest, ":"); ok {
		return strings.TrimSpace(rest), true
	}
	return "", false
}

// ParseReview reads the verdict, the compare result, and the two sections of a review.
// VERDICT is pass or fix. COMPARE is match or mismatch. Both match without case.
func ParseReview(text string) (Review, []string) {
	var r Review
	var problems []string
	if v, ok := LastLabel(text, "VERDICT"); !ok {
		problems = append(problems, "the review has no VERDICT line")
	} else if lv := strings.ToLower(v); lv == "pass" || lv == "fix" {
		r.Verdict = lv
	} else {
		problems = append(problems, "VERDICT must be pass or fix, got: "+v)
	}
	if v, ok := LastLabel(text, "COMPARE"); !ok {
		problems = append(problems, "the review has no COMPARE line")
	} else if lv := strings.ToLower(v); lv == "match" || lv == "mismatch" {
		r.Compare = lv
	} else {
		problems = append(problems, "COMPARE must be match or mismatch, got: "+v)
	}
	r.MustFix, _ = maskedSection(text, "Must fix")
	r.Mismatch, _ = maskedSection(text, "Mismatch")
	if r.Verdict == "fix" && r.MustFix == "" {
		problems = append(problems, "VERDICT is fix but ## Must fix is empty")
	}
	if r.Compare == "mismatch" && r.Mismatch == "" {
		problems = append(problems, "COMPARE is mismatch but ## Mismatch is empty")
	}
	if r.Verdict == "pass" && hasItems(r.MustFix) {
		problems = append(problems, "VERDICT is pass but ## Must fix has items")
	}
	if r.Compare == "match" && hasItems(r.Mismatch) {
		problems = append(problems, "COMPARE is match but ## Mismatch has items")
	}
	if v, ok := LastLabel(text, "SKILLS"); ok {
		r.Skills = splitSkills(v)
	}
	r.Laws = map[string]LawSite{}
	body, hasLaws := maskedSection(text, "Laws in the code")
	r.HasLaws = hasLaws
	for _, line := range listLines(body) {
		// Only the slug loses its markdown marks. The rest keeps them, because "_" is part of many file names.
		rawSlug, rawRest, found := strings.Cut(line, ":")
		slug := plainTitle(rawSlug)
		rest := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(rawRest), "*"))
		// The last lines SUMMARY and STATUS come after the last section, so they can sit in its body.
		if reviewLabels[strings.ToUpper(slug)] {
			continue
		}
		site, ok := parseLawSite(rest)
		if !found || !slugRe.MatchString(slug) || !ok {
			problems = append(problems, "bad line under ## Laws in the code: "+line)
			continue
		}
		if _, dup := r.Laws[slug]; dup {
			problems = append(problems, "## Laws in the code has two lines for law "+slug)
			continue
		}
		r.Laws[slug] = site
	}
	return r, problems
}

// parseLawSite reads the value after the colon of a law line: none, none with "kept by D<n>", or file:line with
// a text after it. It returns false when the line has none of these forms, or when the line number is not above 0.
func parseLawSite(rest string) (LawSite, bool) {
	if w := strings.Fields(rest); len(w) > 0 && strings.EqualFold(strings.Trim(w[0], ".,*`_"), "none") {
		return LawSite{None: true, KeptBy: keptBy(rest)}, true
	}
	ref := rest
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		ref = rest[:i]
	}
	ref = strings.Trim(ref, "`*")
	i := strings.LastIndex(ref, ":")
	if i <= 0 || i == len(ref)-1 {
		return LawSite{}, false
	}
	// A range such as 28-56 counts as its first line.
	lineText, _, _ := strings.Cut(ref[i+1:], "-")
	n, err := strconv.Atoi(lineText)
	if err != nil || n <= 0 {
		return LawSite{}, false
	}
	return LawSite{File: ref[:i], Line: n}, true
}

// keptBy returns the decision ids after the words "kept by" in a none line, such as D7 or D7 and D8.
// The ids end at the first word that is not an id, "and", "or", or "&". A line with no "kept by" has none.
func keptBy(rest string) []string {
	loc := keptByRe.FindStringIndex(rest)
	if loc == nil {
		return nil
	}
	var ids []string
	for _, w := range strings.Fields(rest[loc[1]:]) {
		word := strings.Trim(w, ".,;:*`_")
		if decisionIDRe.MatchString(word) {
			ids = append(ids, strings.ToUpper(word))
			continue
		}
		if strings.EqualFold(word, "and") || strings.EqualFold(word, "or") || word == "&" {
			continue
		}
		break
	}
	return ids
}

// CheckLawLines returns the problems of the section ## Laws in the code, for the slugs of the laws.
// A line for a name that is not a law is a problem, also with no law.
// With no law, the section is not needed. With a law, the section must have one line for each law.
// A law with the plain line none needs the verdict fix. A law with none and kept by a decision does not.
func CheckLawLines(r Review, slugs []string) []string {
	var problems []string
	known := map[string]bool{}
	for _, s := range slugs {
		known[s] = true
	}
	var names []string
	for name := range r.Laws {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !known[name] {
			problems = append(problems, "## Laws in the code names a law that is not in laws.md: "+name)
		}
	}
	if len(slugs) == 0 {
		return problems
	}
	if !r.HasLaws {
		return append(problems, "the review has no ## Laws in the code section")
	}
	noCode := false
	for _, s := range slugs {
		site, ok := r.Laws[s]
		if !ok {
			problems = append(problems, "## Laws in the code has no line for law "+s)
			continue
		}
		if site.None && len(site.KeptBy) == 0 {
			noCode = true
		}
	}
	if noCode && r.Verdict != "fix" {
		problems = append(problems, "a law has no code, so the verdict must be fix")
	}
	return problems
}

// hasItems reports whether a section body has an item other than none.
// A list mark, a trailing period, and any case do not count.
// The VERDICT and COMPARE lines do not count: a section runs on until the next heading.
func hasItems(body string) bool {
	verdict, compare := labelPattern("VERDICT"), labelPattern("COMPARE")
	for _, line := range strings.Split(body, "\n") {
		if _, ok := labelValue(line, verdict); ok {
			continue
		}
		if _, ok := labelValue(line, compare); ok {
			continue
		}
		s := strings.TrimSpace(listMarkRe.ReplaceAllString(strings.TrimSpace(line), ""))
		s = strings.TrimSpace(strings.TrimSuffix(s, "."))
		if s != "" && !strings.EqualFold(s, "none") {
			return true
		}
	}
	return false
}

// StepsForYou returns the list items under ## Steps for you.
// The items "none" and "-" are dropped.
func StepsForYou(text string) []string {
	body, ok := Section(text, "Steps for you")
	if !ok {
		return nil
	}
	var out []string
	for _, line := range strings.Split(body, "\n") {
		m := itemRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		item := strings.TrimSpace(m[1])
		if item == "" || item == "none" || item == "-" {
			continue
		}
		out = append(out, item)
	}
	return out
}

// Tail returns the last lines lines of text.
func Tail(text string, lines int) string {
	if lines <= 0 {
		return ""
	}
	all := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}

// labelPattern matches a line that starts with the label and a colon, in any case.
func labelPattern(label string) *regexp.Regexp {
	marks := "[*_`]*"
	return regexp.MustCompile(`(?i)^(?:[-*+]\s+)?` + marks + regexp.QuoteMeta(label) + marks + `:` + marks + `\s*(.*)$`)
}

// labelValue returns the cleaned value of a line that matches the label pattern.
func labelValue(line string, re *regexp.Regexp) (string, bool) {
	m := re.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return "", false
	}
	v := strings.Trim(m[1], " \t\r*_`")
	v = strings.TrimSuffix(v, ".")
	return strings.TrimSpace(v), true
}

// maskedLines returns the lines of text with every line of a fenced code block, and every quote
// line that starts with ">", replaced by an empty line. A label or a heading there is not read.
func maskedLines(text string) []string {
	lines := strings.Split(text, "\n")
	fence := ""
	for i, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case fence != "":
			if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
				fence = ""
			}
			lines[i] = ""
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			fence = t[:3]
			lines[i] = ""
		case strings.HasPrefix(t, ">"):
			lines[i] = ""
		}
	}
	return lines
}

// maskedSection is Section on the masked lines, so a heading in a fence or a quote does not count.
func maskedSection(text, title string) (string, bool) {
	lines := maskedLines(text)
	start := findHeading(lines, title)
	if start < 0 {
		return "", false
	}
	level, _, _ := heading(lines[start])
	end := sectionEnd(lines, start, level)
	return strings.TrimSpace(strings.Join(lines[start+1:end], "\n")), true
}

// heading reads a Markdown heading of level 1 to 4.
func heading(line string) (level int, title string, ok bool) {
	m := headingRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return 0, "", false
	}
	return len(m[1]), m[2], true
}

// findHeading returns the index of the first heading whose title matches, or -1.
func findHeading(lines []string, title string) int {
	want := cleanTitle(title)
	for i, line := range lines {
		if _, t, ok := heading(line); ok && strings.EqualFold(cleanTitle(t), want) {
			return i
		}
	}
	return -1
}

// sectionEnd returns the index of the first line after the section that starts at start.
func sectionEnd(lines []string, start, level int) int {
	for j := start + 1; j < len(lines); j++ {
		if lv, _, ok := heading(lines[j]); ok && lv <= level {
			return j
		}
	}
	return len(lines)
}

// sectionItems returns the lines of a section that start with the prefix and a number, such as R1.
func sectionItems(text, title, prefix string) []Item {
	body, ok := Section(text, title)
	if !ok {
		return nil
	}
	re := regexp.MustCompile(`^` + prefix + `(\d+)[:.\-\s]\s*(.*)$`)
	var items []Item
	for _, line := range strings.Split(body, "\n") {
		s := listMarkRe.ReplaceAllString(strings.TrimSpace(line), "")
		s = strings.TrimLeft(s, "*_`")
		m := re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		items = append(items, Item{ID: prefix + m[1], Text: strings.Trim(m[2], " \t*_`")})
	}
	return items
}

// listLines returns the lines of a body without list marks. Empty lines and "none" are dropped.
func listLines(body string) []string {
	var out []string
	for _, line := range strings.Split(body, "\n") {
		s := strings.TrimSpace(listMarkRe.ReplaceAllString(strings.TrimSpace(line), ""))
		if s == "" || strings.EqualFold(s, "none") {
			continue
		}
		out = append(out, s)
	}
	return out
}

// cleanTitle removes the markdown marks and a trailing colon from a title.
func cleanTitle(title string) string {
	return strings.TrimSpace(strings.TrimSuffix(plainTitle(title), ":"))
}

// plainTitle removes the markdown marks from a title and trims its ends.
func plainTitle(title string) string {
	return strings.TrimSpace(markRep.Replace(title))
}

// splitRules splits a comma list of rule IDs.
func splitRules(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// splitFiles splits a comma list of file paths and removes the backticks around each one.
func splitFiles(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.Trim(strings.TrimSpace(part), "` "); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// collapse joins the words of a text with single spaces.
func collapse(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// oneLine turns the line breaks of a text into spaces.
func oneLine(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s))
}
