package judge

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The question lines allow a list mark, bold or code marks, and any case for the Q and the kind.
var (
	questionStartRe = regexp.MustCompile("(?i)^(?:[-*+]\\s+|\\d+\\.\\s+)?[*_`]*Q\\d+")
	questionRe      = regexp.MustCompile("(?i)^(?:[-*+]\\s+|\\d+\\.\\s+)?[*_`]*Q(\\d+)[*_`]*\\s*\\[[*_`]*([A-Za-z]+)[*_`]*\\][*_`]*:[*_`]*\\s*(.*)$")
)

// Question is one line of a questions file: Q<n> [fact] or Q<n> [choice].
// Kind is "fact" or "choice".
type Question struct {
	N    int
	Kind string
	Text string
}

// Fact is the parsed form of one facts file: the ANSWER line and every REF line.
type Fact struct {
	Answer string
	Refs   []string
}

// ParseQuestions reads the questions of a questions file.
// A line with Q<n> and a valid kind is a question. A line that starts with Q<n> and is not
// valid is a problem. Lines in a code fence do not count. An empty list is not a problem.
func ParseQuestions(text string) ([]Question, []string) {
	var out []Question
	var problems []string
	seen := map[int]bool{}
	for _, line := range maskedLines(text) {
		s := strings.TrimSpace(line)
		if s == "" || !questionStartRe.MatchString(s) {
			continue
		}
		m := questionRe.FindStringSubmatch(s)
		if m == nil {
			problems = append(problems, "bad question line: "+s)
			continue
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			problems = append(problems, "bad question number in: "+s)
			continue
		}
		kind := strings.ToLower(m[2])
		qtext := strings.TrimSpace(m[3])
		switch {
		case seen[n]:
			problems = append(problems, fmt.Sprintf("duplicate question Q%d", n))
		case kind != "fact" && kind != "choice":
			problems = append(problems, fmt.Sprintf("question Q%d has kind %q; use fact or choice", n, m[2]))
		case qtext == "":
			problems = append(problems, fmt.Sprintf("question Q%d has no text", n))
		default:
			out = append(out, Question{N: n, Kind: kind, Text: qtext})
		}
		seen[n] = true
	}
	return out, problems
}

// ParseFact reads the answer of one fact file: the first ANSWER line and every REF line.
// It returns a problem when the file has no ANSWER or no REF. Fences are ignored.
func ParseFact(text string) (Fact, []string) {
	var f Fact
	var problems []string
	answer, ok := FirstLabel(text, "ANSWER")
	if !ok || answer == "" {
		problems = append(problems, "the fact has no ANSWER line")
	}
	f.Answer = answer
	refRe := labelPattern("REF")
	for _, line := range maskedLines(text) {
		if v, ok := labelValue(line, refRe); ok && v != "" {
			f.Refs = append(f.Refs, v)
		}
	}
	if len(f.Refs) == 0 {
		problems = append(problems, "the fact has no REF line")
	}
	return f, problems
}

// SkillProblems returns the problems of the SKILLS line of a review output.
// A review has no problem only when the SKILLS line names code-review.
// ParseReview does not report these problems: the caller decides when a review must name its skills.
func SkillProblems(text string) []string {
	v, ok := LastLabel(text, "SKILLS")
	if !ok {
		return []string{"the review has no SKILLS line"}
	}
	if !slices.Contains(splitSkills(v), "code-review") {
		return []string{"SKILLS must name code-review, got: " + v}
	}
	return nil
}

// WantsMoreFacts reports whether the output has the line MORE: facts, in any case.
func WantsMoreFacts(text string) bool {
	return wantsMore(text, "facts")
}

// WantsAnswers reports whether the output has the line MORE: answers, in any case.
func WantsAnswers(text string) bool {
	return wantsMore(text, "answers")
}

// wantsMore reports whether the output has the line MORE: <what>, in any case.
func wantsMore(text, what string) bool {
	re := labelPattern("MORE")
	for _, line := range maskedLines(text) {
		if v, ok := labelValue(line, re); ok && strings.EqualFold(v, what) {
			return true
		}
	}
	return false
}

// ShortTitle returns the first maxWords words of text, joined by single spaces.
// It adds " …" when it cut the text. Backticks stay. A maxWords below 1 gives "".
func ShortTitle(text string, maxWords int) string {
	if maxWords < 1 {
		return ""
	}
	words := strings.Fields(text)
	if len(words) <= maxWords {
		return strings.Join(words, " ")
	}
	return strings.Join(words[:maxWords], " ") + " …"
}

// splitIDs splits a comma list of task ids, such as "T1, t2". It upper-cases each id and drops
// empty values and "none".
func splitIDs(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		p := strings.Trim(strings.TrimSpace(part), "` *_")
		if p == "" || strings.EqualFold(p, "none") {
			continue
		}
		out = append(out, strings.ToUpper(p))
	}
	return out
}

// splitSkills splits a comma list of skill names. It lower-cases each name and drops empty values.
func splitSkills(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		p := strings.ToLower(strings.Trim(strings.TrimSpace(part), "` *_"))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
