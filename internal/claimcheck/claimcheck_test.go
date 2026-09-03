package claimcheck_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arandu-io/docs/internal/claimcheck"
)

// The shape of the CLI source this checker reads: the command list, and the two
// names the dispatcher answers before it consults that list.
const commandList = `package main

var commands = []command{
	{
		name:  "doctor",
		usage: "aru doctor [--strict] [--profile=performance]",
		desc:  "check that the project honors the framework contracts",
	},
	{
		name:  "queue:work",
		usage: "aru queue:work [--queue=default] [--workers=4]",
		desc:  "drain a job queue",
	},
}
`

const dispatcher = `package main

func run(args []string, stdout, stderr any) int {
	name := args[0]
	switch name {
	case "help", "-h", "--help":
		return 0
	case "version", "-v", "--version":
		return 0
	}
	return 1
}
`

func TestRunVerifiesEveryDocumentedCommandAndFlag(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "The CLI documents itself: `aru help` lists every command,\n" +
			"and `aru doctor` explains what it found.\n",
		".github/SUPPORT.md": "Run `aru doctor --strict` and paste the output.\n",
	})

	stdout, stderr, code := run(t, repo, source(t))

	if code != 0 {
		t.Errorf("exit code = %d, want 0; stdout = %q; stderr = %q", code, stdout, stderr)
	}
	want := "3 claims about aru in 2 files: 3 verified, 0 missing, 0 unresolvable\n" +
		"every documented command and flag resolves against the aru source.\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestRunFailsOnACommandTheSourceDoesNotDeclare(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "`aru doctor` explains what it found.\n" +
			"`aru diagnose` is the one that went away.\n",
	})

	stdout, _, code := run(t, repo, source(t))

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "README.md:2: missing: aru diagnose is not a command the aru source declares") {
		t.Errorf("stdout = %q, want the stale command named", stdout)
	}
	if !strings.Contains(stdout, "2 claims about aru in 1 files: 1 verified, 1 missing, 0 unresolvable") {
		t.Errorf("stdout = %q, want each claim counted", stdout)
	}
}

func TestRunFailsOnAFlagTheCommandDoesNotDeclare(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "Run `aru doctor --deep` before opening a pull request.\n",
	})

	stdout, _, code := run(t, repo, source(t))

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout, "README.md:1: missing: aru doctor does not declare --deep") {
		t.Errorf("stdout = %q, want the stale flag named", stdout)
	}
}

func TestRunFailsWhenTheSourceOfTruthWasNotGiven(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "`aru doctor` explains what it found.\n",
	})

	var stdout, stderr bytes.Buffer
	code := claimcheck.Run(repo, nil, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "README.md:1: unresolvable: aru doctor") {
		t.Errorf("stdout = %q, want the claim reported unresolvable", stdout.String())
	}
	if !strings.Contains(stderr.String(), "--aru names the aru source") {
		t.Errorf("stderr = %q, want the absent source named", stderr.String())
	}
}

func TestRunFailsWhenTheSourceOfTruthCannotBeRead(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "`aru doctor` explains what it found.\n",
	})
	empty := t.TempDir()

	_, stderr, code := run(t, repo, empty)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, empty) {
		t.Errorf("stderr = %q, want the unreadable source named", stderr)
	}
}

func TestRunFailsWhenTheSourceDeclaresNoCommandAtAll(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "`aru doctor` explains what it found.\n",
	})
	hollow := t.TempDir()
	writeFile(t, hollow, "commands.go", "package main\n\nvar commands = []command{}\n")
	writeFile(t, hollow, "main.go", "package main\n\nfunc run() {}\n")

	_, stderr, code := run(t, repo, hollow)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "declares no command") {
		t.Errorf("stderr = %q, want the empty command list named", stderr)
	}
}

// A claim in the frozen archive is a claim about the state of a decision, not
// about the CLI as it stands, and correcting it would break the freeze.
func TestRunLeavesTheFrozenArchiveAlone(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md":          "`aru doctor` explains what it found.\n",
		"_archive/19-dsl.md": "`aru diagnose` was the name back then.\n",
	})

	stdout, _, code := run(t, repo, source(t))

	if code != 0 {
		t.Errorf("exit code = %d, want 0; stdout = %q", code, stdout)
	}
	if !strings.HasPrefix(stdout, "1 claims about aru in 1 files") {
		t.Errorf("stdout = %q, want the archived claim left out", stdout)
	}
}

func TestRunReadsClaimsInsideFencedBlocks(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "Before a pull request:\n\n```sh\naru diagnose --strict\n```\n",
	})

	stdout, _, code := run(t, repo, source(t))

	if code != 1 {
		t.Errorf("exit code = %d, want 1; stdout = %q", code, stdout)
	}
	if !strings.Contains(stdout, "README.md:4: missing: aru diagnose") {
		t.Errorf("stdout = %q, want the fenced claim read", stdout)
	}
}

func TestRunDoesNotReadARepositoryPathAsACommand(t *testing.T) {
	repo := documentation(t, map[string]string{
		"README.md": "The CLI is at `arandu-io/aru` and the record at `arandu-io/docs`.\n" +
			"A word like `karu doctor` is not it either.\n",
	})

	stdout, _, code := run(t, repo, source(t))

	if code != 0 {
		t.Errorf("exit code = %d, want 0; stdout = %q", code, stdout)
	}
	if !strings.HasPrefix(stdout, "0 claims about aru in 0 files") {
		t.Errorf("stdout = %q, want nothing taken for a claim", stdout)
	}
}

func TestRunReadsClaimsOutsideMarkdownToo(t *testing.T) {
	repo := documentation(t, map[string]string{
		".github/ISSUE_TEMPLATE/1_Bug_report.yml": "  - type: textarea\n" +
			"    attributes:\n" +
			"      description: Paste the output of `aru diagnose`.\n",
	})

	stdout, _, code := run(t, repo, source(t))

	if code != 1 {
		t.Errorf("exit code = %d, want 1; stdout = %q", code, stdout)
	}
	if !strings.Contains(stdout, "1_Bug_report.yml:3: missing: aru diagnose") {
		t.Errorf("stdout = %q, want the template claim read", stdout)
	}
}

func run(t *testing.T, repo, aru string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs bytes.Buffer
	code = claimcheck.Run(repo, []string{"--aru", aru}, &out, &errs)
	return out.String(), errs.String(), code
}

// source writes the two files of the aru repository this checker reads.
func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "commands.go", commandList)
	writeFile(t, dir, "main.go", dispatcher)
	return dir
}

func documentation(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, contents := range files {
		writeFile(t, dir, name, contents)
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", ".")
	return dir
}

func writeFile(t *testing.T, dir, name, contents string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
