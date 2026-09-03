// Package archivefreeze keeps _archive/ saying what it said when it was
// archived, by comparing what Git records for it with a manifest committed
// beside this code.
//
// It compares recorded content rather than a diff between two commits, and that
// is the whole design. A diff needs a base, and a base can be missing -- a
// shallow checkout, a branch with no previous commit, an event that carries no
// before -- at which point a diff-based freeze finds no change and passes. The
// manifest is always present, so every change class is visible: a file edited,
// renamed, added, deleted, or deleted and added back under the same path.
package archivefreeze

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// directory is the frozen tree. It is not configurable: a freeze that can be
// pointed somewhere else is a freeze that can be pointed at nothing.
const directory = "_archive"

// manifestPath is where the recorded content lives, relative to the repository
// root. It sits beside the code that reads it so the two are reviewed together.
const manifestPath = "internal/archivefreeze/archive.manifest"

const manifestHeader = `# The recorded content of _archive/, which is frozen: every line is the file
# mode Git records, the object Git recorded for the file, and its path.
#
# A change here is a change to the record of a decision that was already taken.
# Deleting an archived document is allowed, and this file is how that deletion
# is stated out loud: regenerate it in the same commit with
#
#     go run ./cmd/archive-freeze --update
`

// entry is one recorded file: the mode and object Git holds for a path.
type entry struct {
	mode string
	blob string
	path string
}

// Run compares what Git records under _archive/ with the committed manifest,
// for the repository containing dir. It writes what it verified to stdout and
// the refusal to stderr, and returns the process exit code the command should
// use: zero when they agree, one when they do not or when something could not
// be resolved, two when it was called wrongly.
func Run(dir string, args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("archive-freeze", flag.ContinueOnError)
	set.SetOutput(stderr)
	manifest := set.String("manifest", "", "the manifest to compare against, instead of the one in the repository")
	rev := set.String("rev", "", "read what a revision records instead of what the index does")
	update := set.Bool("update", false, "write the manifest from what is recorded now")
	if err := set.Parse(args); err != nil {
		return 2
	}
	given := false
	set.Visit(func(f *flag.Flag) {
		if f.Name == "rev" {
			given = true
		}
	})

	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintf(stderr, "refusing to pass: %s is not inside a Git repository, so what _archive/ holds cannot be read\n", dir)
		return 1
	}
	if *manifest == "" {
		*manifest = filepath.Join(root, filepath.FromSlash(manifestPath))
	}

	if given {
		if *rev == "" {
			fmt.Fprintf(stderr, "refusing to pass: --rev was given empty, so what %s/ holds there cannot be read\n", directory)
			return 1
		}
		if _, err := gitOutput(root, "rev-parse", "--verify", *rev+"^{commit}"); err != nil {
			fmt.Fprintf(stderr, "refusing to pass: %s does not resolve to a commit, so what %s/ holds there cannot be read\n", *rev, directory)
			return 1
		}
	}

	found, err := recorded(root, *rev, given)
	if err != nil {
		fmt.Fprintf(stderr, "refusing to pass: %v\n", err)
		return 1
	}

	if *update {
		if err := os.MkdirAll(filepath.Dir(*manifest), 0o755); err != nil {
			fmt.Fprintf(stderr, "archive-freeze: %v\n", err)
			return 1
		}
		if err := os.WriteFile(*manifest, []byte(render(found)), 0o644); err != nil {
			fmt.Fprintf(stderr, "archive-freeze: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "%s/ recorded in %s: %s, tree %s\n", directory, *manifest, files(len(found)), digest(found))
		return 0
	}

	raw, err := os.ReadFile(*manifest)
	if err != nil {
		fmt.Fprintf(stderr, "refusing to pass: the manifest could not be read from %s\n", *manifest)
		return 1
	}
	tree, want, err := parse(string(raw))
	if err != nil {
		fmt.Fprintf(stderr, "refusing to pass: %s %v\n", *manifest, err)
		return 1
	}

	if have := digest(found); have != tree {
		fmt.Fprintf(stderr, "refusing to pass: %s/ no longer holds what the manifest records.\n", directory)
		for _, line := range differences(want, found) {
			fmt.Fprintf(stderr, "  %s\n", line)
		}
		fmt.Fprintf(stderr, "\nrecorded tree %s, found %s\n", tree, have)
		fmt.Fprintf(stderr, "\n%s/ is the record as it stood when it was archived. Correct the note\n", directory)
		fmt.Fprintln(stderr, "that supersedes the document instead, and leave the archived copy saying")
		fmt.Fprintln(stderr, "what it said. A deletion is allowed, and it is stated by regenerating the")
		fmt.Fprintln(stderr, "manifest in the same commit with: go run ./cmd/archive-freeze --update")
		return 1
	}

	fmt.Fprintf(stdout, "%s/ matches the manifest: %s, tree %s\n", directory, files(len(found)), tree)
	return 0
}

func files(count int) string {
	if count == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", count)
}

// recorded reads the entries Git holds under the frozen directory: from a
// revision when one was given, and otherwise from the index, which is what the
// commit being prepared will hold. Reading the index is what lets a deliberate
// deletion and the manifest that states it travel in one commit.
func recorded(root, rev string, fromRev bool) ([]entry, error) {
	var raw string
	var err error
	if fromRev {
		raw, err = gitOutput(root, "ls-tree", "-r", "-z", rev, "--", directory)
	} else {
		raw, err = gitOutput(root, "ls-files", "--stage", "-z", "--", directory)
	}
	if err != nil {
		return nil, fmt.Errorf("%s/ could not be read from Git: %w", directory, err)
	}

	entries := make([]entry, 0)
	for _, record := range strings.Split(raw, "\x00") {
		if record == "" {
			continue
		}
		// "<mode> <type-or-stage> <object>\t<path>" from ls-tree, and
		// "<mode> <object> <stage>\t<path>" from ls-files --stage. The path is
		// whatever follows the tab, so a space in it survives.
		fields, path, found := strings.Cut(record, "\t")
		if !found {
			return nil, fmt.Errorf("%s/ came back from Git in a shape this cannot read: %q", directory, record)
		}
		parts := strings.Fields(fields)
		if len(parts) != 3 {
			return nil, fmt.Errorf("%s/ came back from Git in a shape this cannot read: %q", directory, record)
		}
		blob := parts[2]
		if !fromRev {
			blob = parts[1]
		}
		entries = append(entries, entry{mode: parts[0], blob: blob, path: path})
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].path < entries[right].path })
	return entries, nil
}

// digest is the tree hash: one value over every recorded mode, object and path,
// so any change to any of the three changes it.
func digest(entries []entry) string {
	sum := sha256.New()
	for _, item := range entries {
		fmt.Fprintf(sum, "%s %s %s\n", item.mode, item.blob, item.path)
	}
	return "sha256:" + hex.EncodeToString(sum.Sum(nil))
}

func render(entries []entry) string {
	var out strings.Builder
	out.WriteString(manifestHeader)
	fmt.Fprintf(&out, "tree %s\n", digest(entries))
	for _, item := range entries {
		fmt.Fprintf(&out, "%s %s %s\n", item.mode, item.blob, item.path)
	}
	return out.String()
}

func parse(raw string) (tree string, entries []entry, err error) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if value, found := strings.CutPrefix(line, "tree "); found && tree == "" {
			tree = value
			continue
		}
		mode, rest, found := strings.Cut(line, " ")
		if !found {
			return "", nil, fmt.Errorf("holds a line this cannot read: %q", line)
		}
		blob, path, found := strings.Cut(rest, " ")
		if !found {
			return "", nil, fmt.Errorf("holds a line this cannot read: %q", line)
		}
		entries = append(entries, entry{mode: mode, blob: blob, path: path})
	}
	if tree == "" {
		return "", nil, fmt.Errorf("records no tree, so there is nothing to compare against")
	}
	return tree, entries, nil
}

// differences names every path the two sides disagree about, so the refusal
// says which document moved rather than only that the hash moved.
func differences(want, found []entry) []string {
	recordedBlobs := make(map[string]string, len(want))
	for _, item := range want {
		recordedBlobs[item.path] = item.mode + " " + item.blob
	}
	foundBlobs := make(map[string]string, len(found))
	for _, item := range found {
		foundBlobs[item.path] = item.mode + " " + item.blob
	}

	lines := make([]string, 0)
	for _, item := range found {
		switch recorded, ok := recordedBlobs[item.path]; {
		case !ok:
			lines = append(lines, "added    "+item.path)
		case recorded != foundBlobs[item.path]:
			lines = append(lines, "changed  "+item.path)
		}
	}
	for _, item := range want {
		if _, ok := foundBlobs[item.path]; !ok {
			lines = append(lines, "removed  "+item.path)
		}
	}
	sort.Strings(lines)
	return lines
}

func gitOutput(dir string, args ...string) (string, error) {
	output, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimRight(string(output), "\n"), nil
}
