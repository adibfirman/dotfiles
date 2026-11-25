package judge

import (
	"fmt"
	"strings"
)

// The limits of a laws try. A run may keep more laws, or a bigger model, only when it had more before the try.
const (
	// MaxNewLaws is the most laws that a laws try may keep when the run had fewer laws before it.
	MaxNewLaws = 3
	// MaxEvents is the most constructors of the type Ev in MODEL.bend.
	MaxEvents = 12
	// MaxModelLines is the most lines of MODEL.bend that are not blank and not a comment.
	MaxModelLines = 250
)

// LawCountProblem returns the problem text when a laws try has more laws than it may keep.
// The limit is MaxNewLaws, or the number of laws before the try when that number is higher.
func LawCountProblem(count, before int) string {
	limit := max(MaxNewLaws, before)
	if count <= limit {
		return ""
	}
	return fmt.Sprintf("the spec has %d laws, the limit is %d. Turn the other rules into test lines.", count, limit)
}

// ModelSize is the size of MODEL.bend: the constructors of the type Ev, and the lines that are not blank and not a comment.
type ModelSize struct {
	Events int `json:"events"`
	Lines  int `json:"lines"`
}

// MeasureModel counts the events and the lines of a MODEL.bend text.
// The events are the lines under `type Ev is Data:`, up to the next blank line or top-level line.
func MeasureModel(text string) ModelSize {
	var size ModelSize
	inEv := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			size.Lines++
		}
		if strings.TrimRight(line, " \t") == "type Ev is Data:" {
			inEv = true
			continue
		}
		if !inEv {
			continue
		}
		if trimmed == "" || (line[0] != ' ' && line[0] != '\t') {
			inEv = false
			continue
		}
		if !strings.HasPrefix(trimmed, "#") {
			size.Events++
		}
	}
	return size
}

// ModelProblem returns the problem text when MODEL.bend is too big for a laws try.
// The limits are MaxEvents and MaxModelLines. A count that was over its limit before the try may stay
// at the size it had, and may not grow.
func ModelProblem(now, before ModelSize) string {
	events, lines := MaxEvents, MaxModelLines
	if before.Events > events {
		events = before.Events
	}
	if before.Lines > lines {
		lines = before.Lines
	}
	if now.Events <= events && now.Lines <= lines {
		return ""
	}
	return fmt.Sprintf("the model is too big: %d events (limit %d), %d lines (limit %d). Make fewer laws, or a smaller model: a rule that needs this much state is a test line.", now.Events, events, now.Lines, lines)
}
