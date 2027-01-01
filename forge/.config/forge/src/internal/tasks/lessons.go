package tasks

import "strings"

// WithLessons adds the lessons of the workspace to a task text. With no lessons, the task stays as it is.
func WithLessons(task, lessons string) string {
	lessons = strings.TrimSpace(lessons)
	if lessons == "" {
		return task
	}
	return strings.TrimRight(task, "\n") + "\n\n## Lessons of this workspace\n" +
		"The user keeps these lessons from earlier work. Follow each one that fits your task. A lesson is not a fact about the code: when the two differ, the code is right.\n\n" +
		lessons + "\n"
}
