package gitx

import "testing"

// TestFingerprintFollowsUncommittedState checks that the fingerprint is the same while nothing changes, and that it
// changes with a tracked change, an untracked file, and the content of an untracked file.
func TestFingerprintFollowsUncommittedState(t *testing.T) {
	dir := newRepo(t)
	first, err := Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again != first {
		t.Fatal("the fingerprint changed with no change in the worktree")
	}
	writeFile(t, dir, "new.txt", "one\n")
	withNew, err := Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if withNew == first {
		t.Fatal("the fingerprint did not change with a new untracked file")
	}
	writeFile(t, dir, "new.txt", "two\n")
	editedNew, err := Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if editedNew == withNew {
		t.Fatal("the fingerprint did not change with the content of an untracked file")
	}
	writeFile(t, dir, "README.md", "changed\n")
	editedTracked, err := Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if editedTracked == editedNew {
		t.Fatal("the fingerprint did not change with a tracked change")
	}
}
