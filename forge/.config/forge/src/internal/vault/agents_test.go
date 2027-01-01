package vault

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

// TestLessons checks which file of the vault holds the lessons of a workspace, and that a vault with no skills and
// a machine that does not answer are an error.
func TestLessons(t *testing.T) {
	const list = "vault/agents/skills/upstream.json\nvault/agents/lessons/shop.md\n"
	home := t.TempDir()
	writeFile(t, filepath.Join(home, FileName), onFile)

	f := &fakeRemote{execOut: list}
	if _, err := Lessons(home, f, "shop"); err != nil {
		t.Fatal(err)
	}
	want := []string{"homelab", "cat", "vault/agents/lessons/shop.md"}
	if len(f.execArgv) != 2 || !slices.Equal(f.execArgv[1], want) {
		t.Errorf("calls = %q, want the last one to be %q", f.execArgv, want)
	}

	f = &fakeRemote{execOut: list}
	if text, err := Lessons(home, f, "other"); err != nil || text != "" || len(f.execArgv) != 1 {
		t.Errorf("a workspace with no lessons: text %q, error %v, calls %q", text, err, f.execArgv)
	}
	if _, err := Lessons(home, &fakeRemote{execOut: "vault/agents/lessons/shop.md\n"}, "shop"); err == nil {
		t.Error("a vault with no skills gives no error")
	}
	if _, err := Lessons(home, &fakeRemote{execErr: errors.New("no answer")}, "shop"); err == nil {
		t.Error("a machine that does not answer gives no error")
	}
	f = &fakeRemote{execOut: list}
	if text, err := Lessons(t.TempDir(), f, "shop"); err != nil || text != "" || len(f.execArgv) != 0 {
		t.Errorf("the vault off: text %q, error %v, calls %q", text, err, f.execArgv)
	}
}

// TestSkill checks the path of a skill in the vault.
func TestSkill(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, FileName), onFile)
	f := &fakeRemote{execOut: "skill text"}
	text, err := Skill(home, f, "handoff")
	if err != nil || text != "skill text" {
		t.Fatalf("text %q, error %v", text, err)
	}
	if want := []string{"homelab", "cat", "vault/agents/skills/handoff/SKILL.md"}; !slices.Equal(f.execArgv[0], want) {
		t.Errorf("call = %q, want %q", f.execArgv[0], want)
	}
}
