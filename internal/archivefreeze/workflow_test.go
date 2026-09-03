package archivefreeze_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The workflow this repository actually runs. The cases above fix what the
// freeze decides; these fix that CI asks it, and that the base-commit
// comparison it replaces -- which passed whenever the base could not be
// resolved -- is gone rather than kept alongside.
const ciWorkflow = "../../.github/workflows/ci.yml"

func TestTheFrozenJobRunsTheFreeze(t *testing.T) {
	workflow := readCI(t)

	if !strings.Contains(workflow, "./cmd/archive-freeze") {
		t.Error("ci.yml never runs the archive freeze")
	}
	if !regexp.MustCompile(`(?m)^\s{2}frozen:`).MatchString(workflow) {
		t.Error("ci.yml has no job named frozen, and the release guard requires that check by name")
	}
}

func TestTheFrozenJobHasNoBaseItCanFailToResolve(t *testing.T) {
	workflow := readCI(t)

	for _, gone := range []string{
		"github.event.before",
		"pull_request.base.sha",
		"--diff-filter",
		"nothing to check",
	} {
		if strings.Contains(workflow, gone) {
			t.Errorf("ci.yml still carries %q, so the freeze still has a base that can go missing", gone)
		}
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
