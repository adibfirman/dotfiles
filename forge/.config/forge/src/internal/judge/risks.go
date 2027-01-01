package judge

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ReviewRisk is one risk that a review found and that the user did not accept: no rule and no law covers it.
type ReviewRisk struct {
	// Path is the place in the code, as <path>:<line>.
	Path string `json:"path"`
	// What says what goes wrong.
	What string `json:"what"`
	// Question is the question of the review that found it: 1, 2, or 3. See RiskQuestions.
	Question int `json:"question"`
	// Steps are the concrete steps that show the risk.
	Steps string `json:"steps"`
}

// RiskQuestions are the 3 questions of the review, by their number.
var RiskQuestions = map[int]string{
	1: "a failure becomes invisible",
	2: "a step fails in the middle, and something stays wrong",
	3: "a part depends on a guess about an outside system",
}

// KnownRisk is one risk that a review found and that the user accepted already.
type KnownRisk struct {
	// ID is the line of the spec that accepts it: a decision D<n> of the user, or an accepted risk F<n> or A<n>.
	ID   string
	Path string
	What string
}

// userMentionRe matches another decision that a text names with its mark, for example "Replaced by D96 (user)".
var userMentionRe = regexp.MustCompile("(?i)\\bD\\d+[\\s*_`]*\\(user\\)")

// HasUserMark reports whether a decision has the mark (user) of its own, at the start or the end of its text. In any
// other place the mark can belong to another decision. Spec.UserDecisions is wider on purpose: it only protects texts.
func HasUserMark(d Item) bool {
	text := strings.ToLower(strings.Trim(userMentionRe.ReplaceAllString(d.Text, ""), " \t*_`."))
	return strings.HasPrefix(text, "(user)") || strings.HasSuffix(text, "(user)")
}

// placeRe reads "<path>:<line>: <text>". The line can be a range, and the place can have code marks.
var placeRe = regexp.MustCompile("^`?(.+?):(\\d+)(?:-\\d+)?`?:\\s+(.+)$")

// knownRiskRe reads the id of a line under "## Accepted risks" of a review.
var knownRiskRe = regexp.MustCompile("^[*`]*([DFA]\\d+)[*`]*:\\s+(.+)$")

// ParseReviewRisks reads the sections "## Risks" and "## Accepted risks" of a review. The first one must be there. Each
// risk needs its place, its question, and its steps: a risk with no concrete steps is no finding.
func ParseReviewRisks(text string) ([]ReviewRisk, []KnownRisk, []string) {
	var risks []ReviewRisk
	var known []KnownRisk
	var problems []string
	body, ok := maskedSection(text, "Risks")
	if !ok {
		problems = append(problems, "the review has no ## Risks section: write one line for each risk, or - none")
	}
	for _, line := range riskItems(body) {
		risk, problem := parseRisk(line)
		if problem != "" {
			problems = append(problems, fmt.Sprintf("bad line under ## Risks, %s: %s", problem, line))
			continue
		}
		risks = append(risks, risk)
	}
	body, _ = maskedSection(text, acceptedRisksTitle)
	for _, line := range riskItems(body) {
		m := knownRiskRe.FindStringSubmatch(line)
		if m == nil {
			problems = append(problems, "bad line under ## Accepted risks (write it as `- <D<n>, F<n>, or A<n>>: <path>:<line>: <what>`): "+line)
			continue
		}
		place := placeRe.FindStringSubmatch(m[2])
		if place == nil {
			problems = append(problems, "a line under ## Accepted risks has no <path>:<line>: "+line)
			continue
		}
		known = append(known, KnownRisk{ID: m[1], Path: place[1] + ":" + place[2], What: strings.TrimSpace(place[3])})
	}
	return risks, known, problems
}

// riskItems returns the list lines of a section of a review, without the last lines of the output such as STATUS, which
// can be in the body of the last section.
func riskItems(body string) []string {
	var out []string
	for _, line := range listLines(body) {
		label, _, _ := strings.Cut(line, ":")
		if !reviewLabels[strings.ToUpper(plainTitle(label))] {
			out = append(out, line)
		}
	}
	return out
}

// parseRisk reads "<path>:<line>: <what> | Question: <1, 2, or 3> | Steps: <steps>". The second value says what is wrong.
func parseRisk(line string) (ReviewRisk, string) {
	parts := strings.SplitN(line, " | ", 3)
	place := placeRe.FindStringSubmatch(parts[0])
	if place == nil {
		return ReviewRisk{}, "it has no <path>:<line>"
	}
	risk := ReviewRisk{Path: place[1] + ":" + place[2], What: strings.TrimSpace(place[3])}
	if len(parts) < 3 {
		return risk, "it needs `| Question: <1, 2, or 3> | Steps: <concrete steps>`"
	}
	question, ok := cutLabel(parts[1], "Question")
	number, err := strconv.Atoi(question)
	if !ok || err != nil || RiskQuestions[number] == "" {
		return risk, "its question is not 1, 2, or 3"
	}
	steps, ok := cutLabel(parts[2], "Steps")
	if !ok || steps == "" || strings.EqualFold(strings.Trim(steps, "."), "none") {
		return risk, "it has no steps, and a risk with no concrete steps is not a finding"
	}
	risk.Question, risk.Steps = number, steps
	return risk, ""
}

// cutLabel returns the text after "<label>:" at the start of s, in any case.
func cutLabel(s, label string) (string, bool) {
	key, value, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok || !strings.EqualFold(strings.Trim(key, " *_`"), label) {
		return "", false
	}
	return strings.TrimSpace(value), true
}

// ReviewRisksOf returns the risks of a review that the user accepted: the lines A<n> of "## Accepted risks" of a spec.
func ReviewRisksOf(spec string) []Item {
	return sectionItems(spec, acceptedRisksTitle, "A")
}

// AcceptReviewRisks adds these risks to "## Accepted risks" of the spec, each as a line with the next free id A<n>.
func AcceptReviewRisks(spec string, risks []ReviewRisk) string {
	items := ReviewRisksOf(spec)
	last := 0
	for _, it := range items {
		if n, err := strconv.Atoi(strings.TrimPrefix(it.ID, "A")); err == nil {
			last = max(last, n)
		}
	}
	for _, r := range risks {
		last++
		items = append(items, Item{ID: fmt.Sprintf("A%d", last), Text: fmt.Sprintf("%s: %s Steps: %s", r.Path, sentence(r.What), r.Steps)})
	}
	return WithReviewRisks(spec, items)
}

// sentence returns a text that ends with a period or another end mark.
func sentence(s string) string {
	if s = strings.TrimSpace(s); s == "" || strings.ContainsAny(s[len(s)-1:], ".!?") {
		return s
	}
	return s + "."
}

// reviewRiskLineRe matches a line A<n> of "## Accepted risks".
var reviewRiskLineRe = regexp.MustCompile("^[-*+]?\\s*[*_`]*A\\d+[:.\\-\\s]")

// WithReviewRisks returns the spec with exactly these risks as the lines A<n> of "## Accepted risks". Other lines of the
// section stay. A section with no line is left out.
func WithReviewRisks(spec string, risks []Item) string {
	return withRisks(spec, reviewRiskLineRe, risks)
}

// AcceptedRiskLines returns every line of "## Accepted risks" of a spec, as "<id>: <text>": the risks about facts, and
// the risks of the reviews.
func AcceptedRiskLines(spec string) []string {
	var out []string
	for _, it := range append(AcceptedRisks(spec), ReviewRisksOf(spec)...) {
		out = append(out, it.ID+": "+it.Text)
	}
	return out
}
