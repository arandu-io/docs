package releaseguard_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/arandu-io/docs/internal/releaseguard"
)

const greenChecks = `{"total_count":2,"check_runs":[` +
	`{"name":"links","status":"completed","conclusion":"success"},` +
	`{"name":"frozen","status":"completed","conclusion":"success"}]}`

func TestRunAcceptsATagInMainWithEveryRequiredCheckGreen(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	stdout, stderr, code := run(t, repo, "v1.0.0", commit, greenChecks)

	if code != 0 {
		t.Errorf("exit code = %d, want 0; stderr = %q", code, stderr)
	}
	want := "tag v1.0.0 points at " + commit + ", which is in refs/remotes/origin/main\n" +
		"checks links, frozen concluded success\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want no output", stderr)
	}
}

func TestRunRefusesATagThatIsNotAnAncestorOfMain(t *testing.T) {
	repo := repository(t)
	commit := tagBesideMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v1.0.0", commit, greenChecks)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 points at " + commit +
		", which is not an ancestor of refs/remotes/origin/main\n" +
		"merge the release commit into main before pushing the tag\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunRefusesACheckThatConcludedInFailure(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v1.0.0", commit,
		`{"check_runs":[`+
			`{"name":"links","status":"completed","conclusion":"failure"},`+
			`{"name":"frozen","status":"completed","conclusion":"success"}]}`)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 at " + commit +
		": check \"links\" concluded failure\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunRefusesACheckThatHasNotConcluded(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v1.0.0", commit,
		`{"check_runs":[`+
			`{"name":"links","status":"completed","conclusion":"success"},`+
			`{"name":"frozen","status":"in_progress","conclusion":null}]}`)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 at " + commit +
		": check \"frozen\" has not concluded, its status is in_progress\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunRefusesACommitWithNoCheckRunsAtAll(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v1.0.0", commit, `{"total_count":0,"check_runs":[]}`)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 at " + commit +
		": no check run is recorded for this commit\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunRefusesARequiredCheckThatIsAbsent(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v1.0.0", commit,
		`{"check_runs":[{"name":"links","status":"completed","conclusion":"success"}]}`)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 at " + commit +
		": check \"frozen\" is not among the check runs recorded for this commit\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunRefusesAChecksDocumentReadForAnotherCommit(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")
	other := "0000000000000000000000000000000000000000"

	path := document(t, greenChecks)
	var stdout, stderr bytes.Buffer
	code := releaseguard.Run(repo, []string{
		"--tag", "v1.0.0", "--sha", other,
		"--require", "links,frozen", "--checks", path,
	}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 points at " + commit +
		", but the check runs were read for " + other + "\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunRefusesAChecksDocumentItCannotRead(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")
	absent := filepath.Join(t.TempDir(), "checks.json")

	var stdout, stderr bytes.Buffer
	code := releaseguard.Run(repo, []string{
		"--tag", "v1.0.0", "--sha", commit,
		"--require", "links,frozen", "--checks", absent,
	}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v1.0.0 at " + commit +
		": the check runs could not be read from " + absent + "\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunRefusesAChecksDocumentItCannotDecode(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v1.0.0", commit, "not json")

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	prefix := "refusing release: tag v1.0.0 at " + commit +
		": the check runs could not be decoded: "
	if !bytes.HasPrefix([]byte(stderr), []byte(prefix)) {
		t.Errorf("stderr = %q, want prefix %q", stderr, prefix)
	}
}

func TestRunRefusesATagThatDoesNotResolveToACommit(t *testing.T) {
	repo := repository(t)
	tagOnMain(t, repo, "v1.0.0")

	_, stderr, code := run(t, repo, "v9.9.9", "0000000000000000000000000000000000000000", greenChecks)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: tag v9.9.9 does not resolve to a commit\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRunRefusesWhenTheBranchItComparesAgainstDoesNotResolve(t *testing.T) {
	repo := repository(t)
	commit := tagOnMain(t, repo, "v1.0.0")

	path := document(t, greenChecks)
	var stdout, stderr bytes.Buffer
	code := releaseguard.Run(repo, []string{
		"--tag", "v1.0.0", "--sha", commit, "--main", "refs/remotes/origin/absent",
		"--require", "links,frozen", "--checks", path,
	}, &stdout, &stderr)

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	want := "refusing release: refs/remotes/origin/absent does not resolve to a commit, " +
		"so the ancestry of tag v1.0.0 cannot be decided\n"
	if stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunReportsUsageWhenARequiredArgumentIsMissing(t *testing.T) {
	repo := repository(t)

	var stdout, stderr bytes.Buffer
	code := releaseguard.Run(repo, []string{"--tag", "v1.0.0"}, &stdout, &stderr)

	if code != 2 {
		t.Errorf("exit code = %d, want 2; stderr = %q", code, stderr.String())
	}
	if stderr.Len() == 0 {
		t.Error("stderr is empty, want the missing arguments named")
	}
}

// run drives the guard against a checks document written to a temporary file,
// which is the shape the workflow uses: the document comes from the API and the
// guard never reaches the network itself.
func run(t *testing.T, repo, tag, sha, checks string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs bytes.Buffer
	code = releaseguard.Run(repo, []string{
		"--tag", tag, "--sha", sha,
		"--require", "links,frozen", "--checks", document(t, checks),
	}, &out, &errs)
	return out.String(), errs.String(), code
}

func document(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checks.json")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// repository builds a repository with a main branch and the remote-tracking ref
// the guard compares against, so the harness sees what the workflow sees.
func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "user.name", "Test")
	git(t, dir, "config", "user.email", "test@example.com")
	write(t, dir, "README.md", "# Record\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "First commit")
	git(t, dir, "update-ref", "refs/remotes/origin/main", "refs/heads/main")
	return dir
}

func tagOnMain(t *testing.T, dir, tag string) string {
	t.Helper()
	write(t, dir, "CHANGELOG.md", "# Release Notes\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "Release commit")
	git(t, dir, "update-ref", "refs/remotes/origin/main", "refs/heads/main")
	git(t, dir, "tag", "-a", tag, "-m", tag)
	return output(t, dir, "rev-parse", tag+"^{commit}")
}

func tagBesideMain(t *testing.T, dir, tag string) string {
	t.Helper()
	git(t, dir, "checkout", "-q", "-b", "work/release")
	write(t, dir, "CHANGELOG.md", "# Release Notes\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "Release commit that never reached main")
	git(t, dir, "tag", "-a", tag, "-m", tag)
	return output(t, dir, "rev-parse", tag+"^{commit}")
}

func write(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := command(dir, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func output(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := command(dir, args...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(bytes.TrimSpace(out))
}

// command disables hooks and signing so the harness does not depend on the
// machine's Git configuration.
func command(dir string, args ...string) *exec.Cmd {
	prefix := []string{
		"-C", dir,
		"-c", "core.hooksPath=" + filepath.Join(dir, "no-hooks"),
		"-c", "commit.gpgsign=false",
	}
	return exec.Command("git", append(prefix, args...)...)
}
