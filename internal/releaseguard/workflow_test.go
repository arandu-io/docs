package releaseguard_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The workflow this repository actually runs. The guard above decides whether a
// tag may be published; these fix the four properties of the workflow that no
// guard can decide from inside a job -- that only one release run exists at a
// time, that every action is the exact code that was reviewed, that the guard
// runs at all, and that the irreversible step is last.
const releaseWorkflow = "../../.github/workflows/release.yml"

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

func TestReleaseWorkflowPinsEveryActionByCommitSHA(t *testing.T) {
	workflow := readWorkflow(t)

	uses := regexp.MustCompile(`(?m)^\s*(?:-\s*)?uses:\s*(\S+)`)
	pinned := regexp.MustCompile(`^[^@]+@[0-9a-f]{40}$`)
	found := 0
	for _, match := range uses.FindAllStringSubmatch(workflow, -1) {
		found++
		if !pinned.MatchString(match[1]) {
			t.Errorf("action %q is not pinned by commit SHA", match[1])
		}
	}
	if found == 0 {
		t.Error("release.yml uses no action, so this test is watching nothing")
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
