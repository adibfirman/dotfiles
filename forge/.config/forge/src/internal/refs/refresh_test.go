package refs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRefreshAddsSecondItemWithSameSource checks that a refresh stores a new copy with a new number and the same source.
func TestRefreshAddsSecondItemWithSameSource(t *testing.T) {
	run := newRun(t)
	const src = "https://docs.example.com/doc"
	net := &fakeNet{hits: map[string]int{}, routes: map[string]route{
		src: {status: 200, ctype: "text/html", body: []byte("<html><head><title>Guide</title></head><body><p>version one</p></body></html>")},
	}}
	d, _ := testDeps(t, net, nil)
	_, err := AddFrom(run, []string{src}, t.TempDir(), d)
	must(t, err)

	net.routes[src] = route{status: 200, ctype: "text/html", body: []byte("<html><head><title>Guide</title></head><body><p>version two</p></body></html>")}
	item, err := Refresh(run, 1, d)
	must(t, err)
	if item.N != 2 || item.Source != src {
		t.Fatalf("refresh item = %+v, want N 2 with source %s", item, src)
	}

	list, err := List(run)
	must(t, err)
	if len(list) != 2 || list[0].N != 1 || list[1].N != 2 || list[0].Source != src || list[1].Source != src {
		t.Fatalf("list = %+v, want two items with the same source", list)
	}
	oldCopy, err := os.ReadFile(filepath.Join(run, "refs", list[0].File))
	must(t, err)
	newCopy, err := os.ReadFile(filepath.Join(run, "refs", list[1].File))
	must(t, err)
	if !strings.Contains(string(oldCopy), "version one") || !strings.Contains(string(newCopy), "version two") {
		t.Errorf("old copy = %q, new copy = %q", oldCopy, newCopy)
	}
	index, err := os.ReadFile(filepath.Join(run, "refs", "INDEX.md"))
	must(t, err)
	if !strings.Contains(string(index), "2. `"+list[1].File+"`") {
		t.Errorf("INDEX.md lacks the new item: %q", index)
	}
}

// TestRefreshFailedFetchChangesNothing checks that a failed fetch leaves the list and the index as they were.
func TestRefreshFailedFetchChangesNothing(t *testing.T) {
	run := newRun(t)
	const src = "https://docs.example.com/gone"
	net := &fakeNet{hits: map[string]int{}, routes: map[string]route{
		src: {status: 200, ctype: "text/html", body: []byte("<html><head><title>Gone</title></head><body><p>here</p></body></html>")},
	}}
	d, _ := testDeps(t, net, nil)
	_, err := AddFrom(run, []string{src}, t.TempDir(), d)
	must(t, err)
	before, err := List(run)
	must(t, err)
	indexBefore, err := os.ReadFile(filepath.Join(run, "refs", "INDEX.md"))
	must(t, err)

	net.routes[src] = route{status: 404, ctype: "text/html", body: []byte("not found")}
	if _, err := Refresh(run, 1, d); err == nil {
		t.Fatal("refresh of a 404 source must fail")
	}

	after, err := List(run)
	must(t, err)
	if len(after) != len(before) || len(after) != 1 {
		t.Fatalf("list after failed refresh = %+v, want the same single item", after)
	}
	indexAfter, err := os.ReadFile(filepath.Join(run, "refs", "INDEX.md"))
	must(t, err)
	if string(indexAfter) != string(indexBefore) {
		t.Errorf("INDEX.md changed after a failed refresh")
	}
}

// TestRefreshUnknownNumberIsRefused checks that an unknown number is an error that names it, and that nothing is fetched.
func TestRefreshUnknownNumberIsRefused(t *testing.T) {
	run := newRun(t)
	net := &fakeNet{hits: map[string]int{}, routes: map[string]route{}}
	d, _ := testDeps(t, net, nil)
	_, err := Refresh(run, 9, d)
	if err == nil || !strings.Contains(err.Error(), "no reference 9") {
		t.Fatalf("err = %v, want an error that names reference 9", err)
	}
	if len(net.hits) != 0 {
		t.Errorf("an unknown number must not fetch anything, hits = %v", net.hits)
	}
}

func TestRefreshOfNoteAddsNewNote(t *testing.T) {
	run := newRun(t)
	const text = "remember the milk"
	d, _ := testDeps(t, &fakeNet{hits: map[string]int{}}, nil)
	_, err := AddFrom(run, []string{text}, t.TempDir(), d)
	must(t, err)

	item, err := Refresh(run, 1, d)
	must(t, err)
	if item.N != 2 || item.Kind != KindNote || item.Source != text {
		t.Fatalf("refresh item = %+v, want N 2, kind note, source %q", item, text)
	}

	list, err := List(run)
	must(t, err)
	if len(list) != 2 {
		t.Fatalf("list = %+v, want 2 items", list)
	}
	body, err := os.ReadFile(filepath.Join(run, "refs", item.File))
	must(t, err)
	if !strings.Contains(string(body), text) {
		t.Errorf("new note file = %q, want it to contain %q", body, text)
	}
}
