package cli

import "strings"

// validRef reports whether name is a branch or base name that the commands may pass to git.
// It refuses a leading "-", spaces and control characters, "..", "//", "@{", a "/" or "." at the end,
// a ".lock" at the end, a part that starts with ".", and the characters that git refuses in a ref name.
// It runs no git call, so a bad name is refused before any repo or herdr call.
func validRef(name string) bool {
	if name == "" || name == "@" || strings.HasPrefix(name, "-") || strings.HasPrefix(name, "/") {
		return false
	}
	if strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, ".lock") {
		return false
	}
	if strings.Contains(name, "..") || strings.Contains(name, "//") || strings.Contains(name, "@{") {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// validRepoName reports whether name is a plain folder name: no "/", no "\\", no "..", and not "." or "".
func validRepoName(name string) bool {
	if name == "" || name == "." || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if r < ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// checkNames refuses a branch, a base, or a repo spec that the start cannot use. It runs before any git or herdr call.
// The repo specs are "name" or "name@base".
func checkNames(branch, base string, repoSpecs []string) error {
	if branch != "" && !validRef(branch) {
		return refusef("branch %q is not a valid git branch name", branch)
	}
	if base != "" && !validRef(base) {
		return refusef("base %q is not a valid git ref name", base)
	}
	for _, spec := range repoSpecs {
		name, repoBase := splitRepoSpec(spec)
		if !validRepoName(name) {
			return refusef("repo %q must be the plain name of a folder in the workspace", name)
		}
		if repoBase != "" && !validRef(repoBase) {
			return refusef("base %q of repo %s is not a valid git ref name", repoBase, name)
		}
	}
	return nil
}
