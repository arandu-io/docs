package archivefreeze_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arandu-io/docs/internal/archivefreeze"
)

func TestRunAcceptsATreeThatMatchesTheManifest(t *testing.T) {
	repo := frozen(t)

	stdout, stderr, code := run(t, repo)

	if code != 0 {
		t.Errorf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
	if !strings.HasPrefix(stdout, "_archive/ matches the manifest: 2 files, tree sha256:") {
		t.Errorf("stdout = %q, want the match reported", stdout)
	}
}

func TestRunRefusesAnAddedFile(t *testing.T) {
	repo := frozen(t)
	write(t, repo, "_archive/99-forged.md", "a decision nobody took\n")
	git(t, repo, "add", ".")

	_, stderr, code := run(t, repo)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "added    _archive/99-forged.md") {
		t.Errorf("stderr = %q, want the addition named", stderr)
	}
}

func TestRunRefusesARemovedFile(t *testing.T) {
	repo := frozen(t)
	git(t, repo, "rm", "-q", "_archive/07-pacotes.md")

	_, stderr, code := run(t, repo)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "removed  _archive/07-pacotes.md") {
		t.Errorf("stderr = %q, want the removal named", stderr)
	}
}

func TestRunRefusesAModifiedFile(t *testing.T) {
	repo := frozen(t)
	write(t, repo, "_archive/07-pacotes.md", "the decision, edited\n")
	git(t, repo, "add", ".")

	_, stderr, code := run(t, repo)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "changed  _archive/07-pacotes.md") {
		t.Errorf("stderr = %q, want the edit named", stderr)
	}
}

func TestRunRefusesARenamedFile(t *testing.T) {
	repo := frozen(t)
	git(t, repo, "mv", "_archive/07-pacotes.md", "_archive/07-packages.md")

	_, stderr, code := run(t, repo)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "removed  _archive/07-pacotes.md") ||
		!strings.Contains(stderr, "added    _archive/07-packages.md") {
		t.Errorf("stderr = %q, want both sides of the rename named", stderr)
	}
}

// The class the status filter could not see: the path comes back, so nothing
// was added or removed on balance, and only the content the record is supposed
// to preserve is different.
func TestRunRefusesADeleteFollowedByAnAddOfTheSamePath(t *testing.T) {
	repo := frozen(t)
	git(t, repo, "rm", "-q", "_archive/07-pacotes.md")
	git(t, repo, "commit", "-q", "-m", "Remove it")
	write(t, repo, "_archive/07-pacotes.md", "another decision under the same name\n")
	git(t, repo, "add", ".")

	_, stderr, code := run(t, repo)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "changed  _archive/07-pacotes.md") {
		t.Errorf("stderr = %q, want the replaced content named", stderr)
	}
}

func TestRunAcceptsADeletionOnceTheManifestRecordsIt(t *testing.T) {
	repo := frozen(t)
	git(t, repo, "rm", "-q", "_archive/07-pacotes.md")

	if _, stderr, code := run(t, repo); code != 1 {
		t.Fatalf("exit code = %d, want 1 before the manifest is updated; stderr = %q", code, stderr)
	}

	var stdout, stderr bytes.Buffer
	if code := archivefreeze.Run(repo, []string{"--update"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--update exit code = %d, want 0; stderr = %q", code, stderr.String())
	}
	git(t, repo, "add", ".")

	out, errs, code := run(t, repo)
	if code != 0 {
		t.Errorf("exit code = %d, want 0; stderr = %q", code, errs)
	}
	if !strings.HasPrefix(out, "_archive/ matches the manifest: 1 file, tree sha256:") {
		t.Errorf("stdout = %q, want the deletion recorded", out)
	}
}

func TestRunReadsTheIndexSoTheManifestTravelsInTheSameCommit(t *testing.T) {
	repo := frozen(t)
	write(t, repo, "_archive/07-pacotes.md", "the decision, edited\n")

	if _, _, code := run(t, repo); code != 0 {
		t.Fatal("an unstaged edit is not yet part of a commit and must not fail the freeze")
	}

	git(t, repo, "add", ".")
	if _, _, code := run(t, repo); code != 1 {
		t.Error("a staged edit is what the commit will record and must fail the freeze")
	}
}

func TestRunRefusesAManifestItCannotRead(t *testing.T) {
	repo := frozen(t)
	absent := filepath.Join(t.TempDir(), "archive.manifest")

	var stdout, stderr bytes.Buffer
	code := archivefreeze.Run(repo, []string{"--manifest", absent}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "the manifest could not be read from "+absent) {
		t.Errorf("stderr = %q, want the unreadable manifest named", stderr.String())
	}
}

func TestRunRefusesAManifestWithNoRecordedTree(t *testing.T) {
	repo := frozen(t)
	write(t, repo, "internal/archivefreeze/archive.manifest", "# only a comment\n")

	_, stderr, code := run(t, repo)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "records no tree") {
		t.Errorf("stderr = %q, want the missing tree line named", stderr)
	}
}

func TestRunRefusesARevisionItCannotResolve(t *testing.T) {
	repo := frozen(t)

	var stdout, stderr bytes.Buffer
	code := archivefreeze.Run(repo, []string{"--rev", "refs/heads/absent"}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing to pass: refs/heads/absent does not resolve to a commit, " +
		"so what _archive/ holds there cannot be read\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunRefusesAnEmptyRevision(t *testing.T) {
	repo := frozen(t)

	var stdout, stderr bytes.Buffer
	code := archivefreeze.Run(repo, []string{"--rev", ""}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing to pass: --rev was given empty, " +
		"so what _archive/ holds there cannot be read\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunRefusesADirectoryThatIsNotAGitRepository(t *testing.T) {
	dir := t.TempDir()

	var stdout, stderr bytes.Buffer
	code := archivefreeze.Run(dir, nil, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1; stdout = %q", code, stdout.String())
	}
	if !strings.Contains(stderr.String(), "is not inside a Git repository") {
		t.Errorf("stderr = %q, want the missing repository named", stderr.String())
	}
}

func TestRunAgainstARevisionSeesWhatThatRevisionRecorded(t *testing.T) {
	repo := frozen(t)
	write(t, repo, "_archive/07-pacotes.md", "the decision, edited\n")
	git(t, repo, "add", ".")

	if _, _, code := run(t, repo); code != 1 {
		t.Error("the index carries the edit and must fail")
	}

	var stdout, stderr bytes.Buffer
	if code := archivefreeze.Run(repo, []string{"--rev", "HEAD"}, &stdout, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0 for the commit that predates the edit; stderr = %q", code, stderr.String())
	}
}

// The manifest committed in this repository has to describe this repository.
// The workflow runs the same check; this one makes `go test` refuse as well,
// so an edited archive cannot reach a pull request looking green locally.
func TestTheCommittedManifestDescribesThisRepository(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := archivefreeze.Run("..", nil, &stdout, &stderr)

	if code != 0 {
		t.Errorf("exit code = %d, want 0; stderr = %q", code, stderr.String())
	}
}

func run(t *testing.T, repo string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs bytes.Buffer
	code = archivefreeze.Run(repo, nil, &out, &errs)
	return out.String(), errs.String(), code
}

// frozen builds a repository whose archive is recorded by a committed manifest,
// which is the state every case here departs from.
func frozen(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.name", "Test")
	git(t, dir, "config", "user.email", "test@example.com")
	write(t, dir, "README.md", "# Record\n")
	write(t, dir, "_archive/07-pacotes.md", "the decision as it stood\n")
	write(t, dir, "_archive/08-documentacao.md", "another decision\n")
	git(t, dir, "add", ".")

	var stdout, stderr bytes.Buffer
	if code := archivefreeze.Run(dir, []string{"--update"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--update exit code = %d; stderr = %q", code, stderr.String())
	}
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "Archive the record")
	return dir
}

func write(t *testing.T, dir, name, contents string) {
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
	prefix := []string{
		"-C", dir,
		"-c", "core.hooksPath=" + filepath.Join(dir, "no-hooks"),
		"-c", "commit.gpgsign=false",
	}
	cmd := exec.Command("git", append(prefix, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
