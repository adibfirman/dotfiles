package refs

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// sent is one outside call: the host it went to, and the Authorization header it carried.
type sent struct {
	host string
	auth string
}

// recording wraps the fake network and keeps every call, so a test can see where credentials went.
func recording(net *fakeNet, log *[]sent) func(*http.Request) (*http.Response, error) {
	return func(req *http.Request) (*http.Response, error) {
		*log = append(*log, sent{host: req.URL.Host, auth: req.Header.Get("Authorization")})
		return net.do(req)
	}
}

// countingReader serves bytes without end. It fails the test when a caller asks for more than the ceiling.
type countingReader struct {
	read    int64
	ceiling int64
	over    bool
}

// Read returns zero bytes and marks the reader as over-read when a caller reads past the ceiling.
func (c *countingReader) Read(p []byte) (int, error) {
	if c.read >= c.ceiling {
		c.over = true
		return 0, io.EOF
	}
	n := int64(len(p))
	if c.read+n > c.ceiling {
		n = c.ceiling - c.read
	}
	for i := int64(0); i < n; i++ {
		p[i] = 'a'
	}
	c.read += n
	return int(n), nil
}

// TestConfluenceWithoutHostIsRefusedWithoutRequest checks that no Confluence host means no request at all.
func TestConfluenceWithoutHostIsRefusedWithoutRequest(t *testing.T) {
	env := map[string]string{"CONFLUENCE_USER_NAME": "u", "CONFLUENCE_API_TOKEN": "tok"}
	net := &fakeNet{routes: map[string]route{}, hits: map[string]int{}}
	d, _ := testDeps(t, net, env)
	_, err := AddFrom(newRun(t), []string{"https://acme.atlassian.net/wiki/spaces/X/pages/123/T"}, t.TempDir(), d)
	if err == nil || !strings.Contains(err.Error(), "no Confluence host is set") {
		t.Fatalf("AddFrom error = %v, want the no Confluence host error", err)
	}
	if len(net.hits) != 0 {
		t.Errorf("requests made = %v, want none", net.hits)
	}
}

// TestConfluenceCredentialsGoOnlyToConfiguredHost checks that the Basic header reaches the configured host only.
func TestConfluenceCredentialsGoOnlyToConfiguredHost(t *testing.T) {
	env := map[string]string{"CONFLUENCE_DOMAIN": "acme.atlassian.net", "CONFLUENCE_USER_NAME": "u", "CONFLUENCE_API_TOKEN": "tok"}
	net := &fakeNet{routes: map[string]route{}, hits: map[string]int{}}
	net.routes["https://acme.atlassian.net/wiki/api/v2/pages/123?body-format=storage"] = route{
		status: 200, ctype: "application/json", body: []byte(`{"title":"Page","body":{"storage":{"value":"<p>doc</p>"}}}`),
	}
	net.routes["https://evil.example.com/wiki/spaces/X/pages/123/T"] = route{
		status: 200, ctype: "text/html", body: []byte("<html><title>T</title><p>other</p></html>"),
	}
	d, _ := testDeps(t, net, env)
	var log []sent
	d.HTTP = recording(net, &log)
	srcs := []string{"https://acme.atlassian.net/wiki/spaces/X/pages/123/T", "https://evil.example.com/wiki/spaces/X/pages/123/T"}
	if _, err := AddFrom(newRun(t), srcs, t.TempDir(), d); err != nil {
		t.Fatalf("AddFrom: %v", err)
	}
	var toConfigured, toOther int
	for _, c := range log {
		switch c.host {
		case "acme.atlassian.net":
			toConfigured++
			if !strings.HasPrefix(c.auth, "Basic ") {
				t.Errorf("configured host got no Basic auth")
			}
		case "evil.example.com":
			toOther++
			if c.auth != "" {
				t.Errorf("other host got Authorization %q, want none", c.auth)
			}
		}
	}
	if toConfigured == 0 || toOther == 0 {
		t.Fatalf("calls: configured %d, other %d; want both", toConfigured, toOther)
	}
}

// TestJiraCredentialsGoOnlyToJiraHost checks that an attachment on another host gets no credentials.
func TestJiraCredentialsGoOnlyToJiraHost(t *testing.T) {
	env := map[string]string{"JIRA_URL": "https://acme.atlassian.net", "JIRA_USERNAME": "u", "JIRA_API_TOKEN": "tok"}
	net := &fakeNet{routes: map[string]route{}, hits: map[string]int{}}
	net.routes["https://acme.atlassian.net/rest/api/3/issue/ABC-1?fields=summary,description,status,comment,attachment,issuetype"] = route{
		status: 200, ctype: "application/json",
		body: []byte(`{"fields":{"summary":"S","description":null,"status":{"name":"Open"},"issuetype":{"name":"Bug"},"comment":{"comments":[]},"attachment":[` +
			`{"filename":"a.png","mimeType":"image/png","content":"https://files.example.net/a.png"},` +
			`{"filename":"b.png","mimeType":"image/png","content":"https://acme.atlassian.net/secure/b.png"}]}}`),
	}
	net.routes["https://files.example.net/a.png"] = route{status: 200, ctype: "image/png", body: png}
	net.routes["https://acme.atlassian.net/secure/b.png"] = route{status: 200, ctype: "image/png", body: png}
	d, _ := testDeps(t, net, env)
	var log []sent
	d.HTTP = recording(net, &log)
	if _, err := AddFrom(newRun(t), []string{"ABC-1"}, t.TempDir(), d); err != nil {
		t.Fatalf("AddFrom: %v", err)
	}
	var toJira, toOther int
	for _, c := range log {
		switch c.host {
		case "acme.atlassian.net":
			toJira++
			if !strings.HasPrefix(c.auth, "Basic ") {
				t.Errorf("Jira host got no Basic auth on %d call(s)", toJira)
			}
		case "files.example.net":
			toOther++
			if c.auth != "" {
				t.Errorf("attachment host got Authorization %q, want none", c.auth)
			}
		}
	}
	if toJira == 0 || toOther != 1 {
		t.Fatalf("calls: Jira %d, other %d; want Jira >0 and other 1", toJira, toOther)
	}
}

// TestNonRegularFileRefusedAtOnce checks that a FIFO and a folder are refused before any open.
func TestNonRegularFileRefusedAtOnce(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	d, _ := testDeps(t, nil, nil)
	for _, p := range []string{fifo, dir} {
		done := make(chan error, 1)
		go func(p string) {
			_, err := d.fetchFile(p, dir)
			done <- err
		}(p)
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), "not a file") {
				t.Errorf("fetchFile(%s) error = %v, want not a file", p, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("fetchFile(%s) blocked: the check must come before any open", p)
		}
	}
}

// TestFileReadNeverPassesLimit checks that a file read stops at the limit and that a big text file is cut.
func TestFileReadNeverPassesLimit(t *testing.T) {
	t.Run("readUpTo stops at the limit", func(t *testing.T) {
		r := &countingReader{ceiling: TextLimit + 1}
		got, err := readUpTo(r, TextLimit+1)
		if err != nil {
			t.Fatal(err)
		}
		if r.over {
			t.Error("reader was read past the limit")
		}
		if int64(len(got)) != TextLimit+1 {
			t.Errorf("got %d bytes, want %d", len(got), TextLimit+1)
		}
	})
	t.Run("big text file is cut and never read past the limit", func(t *testing.T) {
		dir := t.TempDir()
		big := filepath.Join(dir, "big.txt")
		if err := os.WriteFile(big, []byte(strings.Repeat("x", TextLimit+500)), 0o644); err != nil {
			t.Fatal(err)
		}
		fake := &countingReader{ceiling: TextLimit + 1}
		openFile = func(string) (io.ReadCloser, error) { return io.NopCloser(fake), nil }
		t.Cleanup(func() { openFile = func(p string) (io.ReadCloser, error) { return os.Open(p) } })
		d, _ := testDeps(t, nil, nil)
		run := newRun(t)
		if _, err := AddFrom(run, []string{big}, dir, d); err != nil {
			t.Fatalf("AddFrom: %v", err)
		}
		if fake.over {
			t.Error("file was read past the limit")
		}
		items, err := List(run)
		if err != nil || len(items) != 1 {
			t.Fatalf("List = %d items, err %v", len(items), err)
		}
		if !items[0].Cut {
			t.Error("big file was not marked cut")
		}
	})
}

// TestHTTPBodyNeverPassesLimit checks that a huge HTTP body is read only up to the limit and is an error.
func TestHTTPBodyNeverPassesLimit(t *testing.T) {
	d, _ := testDeps(t, nil, nil)
	reader := &countingReader{ceiling: httpBodyLimit + 1}
	d.HTTP = func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(reader)}, nil
	}
	_, _, _, err := d.get("https://example.com/huge", nil)
	if err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("get error = %v, want the longer-than error", err)
	}
	if reader.over {
		t.Error("HTTP body was read past the limit")
	}
}

// TestSourceCannotBreakIndexOrHeader checks that "-->" and a line break in a source stay on one line.
func TestSourceCannotBreakIndexOrHeader(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "d\n-->x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, _ := testDeps(t, nil, nil)
	run := newRun(t)
	if _, err := AddFrom(run, []string{file}, dir, d); err != nil {
		t.Fatalf("AddFrom: %v", err)
	}
	index, err := os.ReadFile(filepath.Join(run, "refs", indexFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "-->") {
		t.Error("INDEX.md has a raw -->")
	}
	if strings.Count(string(index), "\n1. ") != 1 {
		t.Errorf("INDEX.md line for item 1 is broken:\n%s", index)
	}
	items, err := List(run)
	if err != nil || len(items) != 1 {
		t.Fatalf("List = %d items, err %v", len(items), err)
	}
	body, err := os.ReadFile(filepath.Join(run, "refs", items[0].File))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(body), "-->"); n != 1 {
		t.Errorf("file has %d -->, want only the closing one", n)
	}
}
