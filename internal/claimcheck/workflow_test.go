package claimcheck_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The workflow this repository actually runs. The cases above fix what the
// checker decides; these fix that CI asks it, that it is given a source to
// resolve against, and that the source is the current code rather than a
// release someone tagged.
const ciWorkflow = "../../.github/workflows/ci.yml"

func TestCIResolvesTheDocumentedCommands(t *testing.T) {
	workflow := readCI(t)

	if !strings.Contains(workflow, "./cmd/check-claims") {
		t.Fatal("ci.yml never resolves the commands the documentation names")
	}
	if !regexp.MustCompile(`check-claims\s+--aru\s+\S`).MatchString(workflow) {
		t.Error("ci.yml runs the checker with no source, which is every claim unresolvable")
	}
	if !strings.Contains(workflow, "repository: arandu-io/aru") {
		t.Error("ci.yml checks out no aru source for the checker to read")
	}
	if !regexp.MustCompile(`repository: arandu-io/aru\n\s+ref: main\n`).MatchString(workflow) {
		t.Error("ci.yml reads a pinned aru instead of the code as it stands, which is what goes stale")
	}
}

// The claims check has to be required before a release, and the release guard
// requires check runs by name. Sharing the job with the links keeps it under a
// name the guard already waits for.
func TestTheClaimsCheckRunsUnderACheckNameTheReleaseRequires(t *testing.T) {
	workflow := readCI(t)

	links := strings.Index(workflow, "\n  links:")
	if links < 0 {
		t.Fatal("ci.yml has no job named links")
	}
	next := strings.Index(workflow[links+1:], "\n  frozen:")
	if next < 0 {
		t.Fatal("ci.yml has no job named frozen")
	}
	if !strings.Contains(workflow[links:links+1+next], "./cmd/check-claims") {
		t.Error("the claims check runs outside the links job, under a name no release waits for")
	}
}

func readCI(t *testing.T) string {
	t.Helper()
	contents, err := os.ReadFile(ciWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}
