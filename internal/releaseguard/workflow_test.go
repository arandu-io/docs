package releaseguard_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The workflows this repository actually runs. The guard above decides whether
// a tag may be published; these fix the four properties of the workflow that no
// guard can decide from inside a job -- that only one release run exists at a
// time, that every action is the exact code that was reviewed, that the guard
// runs at all, and that the irreversible step is last.
const (
	workflowDirectory = "../../.github/workflows"
	releaseWorkflow   = workflowDirectory + "/release.yml"
)

func TestReleaseWorkflowSerialisesRuns(t *testing.T) {
	workflow := readWorkflow(t)

	group := regexp.MustCompile(`(?m)^concurrency:\n(?:[ \t]+.*\n)*?[ \t]+group:[ \t]*\S`)
	if !group.MatchString(workflow) {
		t.Error("release.yml declares no concurrency group, so two tag pushes publish at once")
	}
	if !strings.Contains(workflow, "cancel-in-progress: false") {
		t.Error("release.yml cancels in-progress releases instead of queueing them")
	}
}

// Every workflow, not only the release one: a tag is a pointer its owner can
// repoint, and both workflows of this repository run with a token.
func TestEveryWorkflowPinsEveryActionByCommitSHA(t *testing.T) {
	uses := regexp.MustCompile(`(?m)^\s*(?:-\s*)?uses:\s*(\S+)`)
	pinned := regexp.MustCompile(`^[^@]+@[0-9a-f]{40}$`)

	entries, err := os.ReadDir(workflowDirectory)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, item := range entries {
		if item.IsDir() || !strings.HasSuffix(item.Name(), ".yml") {
			continue
		}
		contents, err := os.ReadFile(filepath.Join(workflowDirectory, item.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range uses.FindAllStringSubmatch(string(contents), -1) {
			found++
			if !pinned.MatchString(match[1]) {
				t.Errorf("%s: action %q is not pinned by commit SHA", item.Name(), match[1])
			}
		}
	}
	if found == 0 {
		t.Error("no workflow uses an action, so this test is watching nothing")
	}
}

func TestReleaseWorkflowRunsTheGuardBeforePublishing(t *testing.T) {
	workflow := readWorkflow(t)

	guard := strings.Index(workflow, "./cmd/release-guard")
	if guard < 0 {
		t.Fatal("release.yml never runs the release guard")
	}
	create := strings.Index(workflow, "gh release create")
	if create < 0 {
		t.Fatal("release.yml never creates a release")
	}
	if guard > create {
		t.Error("release.yml creates the release before the guard has refused anything")
	}
}

func TestReleaseWorkflowWritesTheChangelogBeforeCreatingTheRelease(t *testing.T) {
	workflow := readWorkflow(t)

	changelog := strings.Index(workflow, "git push origin main")
	if changelog < 0 {
		t.Fatal("release.yml never pushes the changelog")
	}
	create := strings.Index(workflow, "gh release create")
	if create < 0 {
		t.Fatal("release.yml never creates a release")
	}
	if create < changelog {
		t.Error("release.yml publishes the release before the changelog it cannot take back")
	}
}

func readWorkflow(t *testing.T) string {
	t.Helper()
	contents, err := os.ReadFile(releaseWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}
