// Package releaseguard decides whether a tag may be published, from the commit
// the tag names and the check runs recorded for that commit.
//
// A published release cannot be taken back, so every question it asks is
// answered before anything is published and every unanswered question is a
// refusal: a tag that does not resolve, a branch that does not resolve, a check
// document that cannot be read, a check that has not concluded.
package releaseguard

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// checkRun is the part of a check run that decides a release. A run counts only
// once it has completed, because a run still going has no conclusion to trust.
type checkRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// checkDocument is the shape the commit check-runs endpoint returns.
type checkDocument struct {
	CheckRuns []checkRun `json:"check_runs"`
}

// Run decides whether tag may be published from the Git repository containing
// dir. It writes what it verified to stdout and the refusal to stderr, and
// returns the process exit code the command should use: zero to publish, one to
// refuse, two when it was called wrongly.
func Run(dir string, args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("release-guard", flag.ContinueOnError)
	set.SetOutput(stderr)
	tag := set.String("tag", "", "the tag being published")
	sha := set.String("sha", "", "the commit the check runs were read for")
	branch := set.String("main", "refs/remotes/origin/main", "the ref every release has to be an ancestor of")
	required := set.String("require", "", "comma-separated names of the checks that have to have concluded success")
	checks := set.String("checks", "", "file holding the check runs recorded for the commit")
	if err := set.Parse(args); err != nil {
		return 2
	}

	names := splitNames(*required)
	switch {
	case *tag == "":
		fmt.Fprintln(stderr, "release-guard: --tag names the tag being published, and it is missing")
		return 2
	case *sha == "":
		fmt.Fprintln(stderr, "release-guard: --sha names the commit the check runs were read for, and it is missing")
		return 2
	case len(names) == 0:
		fmt.Fprintln(stderr, "release-guard: --require names the checks that have to have concluded success, and it is empty")
		return 2
	case *checks == "":
		fmt.Fprintln(stderr, "release-guard: --checks names the file holding the check runs, and it is missing")
		return 2
	}

	commit, err := gitOutput(dir, "rev-parse", "--verify", *tag+"^{commit}")
	if err != nil {
		fmt.Fprintf(stderr, "refusing release: tag %s does not resolve to a commit\n", *tag)
		return 1
	}
	if _, err := gitOutput(dir, "rev-parse", "--verify", *branch+"^{commit}"); err != nil {
		fmt.Fprintf(stderr, "refusing release: %s does not resolve to a commit, so the ancestry of tag %s cannot be decided\n", *branch, *tag)
		return 1
	}
	if err := gitRun(dir, "merge-base", "--is-ancestor", commit, *branch); err != nil {
		fmt.Fprintf(stderr, "refusing release: tag %s points at %s, which is not an ancestor of %s\n", *tag, commit, *branch)
		fmt.Fprintln(stderr, "merge the release commit into main before pushing the tag")
		return 1
	}
	if *sha != commit {
		fmt.Fprintf(stderr, "refusing release: tag %s points at %s, but the check runs were read for %s\n", *tag, commit, *sha)
		return 1
	}

	raw, err := os.ReadFile(*checks)
	if err != nil {
		fmt.Fprintf(stderr, "refusing release: tag %s at %s: the check runs could not be read from %s\n", *tag, commit, *checks)
		return 1
	}
	var document checkDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		fmt.Fprintf(stderr, "refusing release: tag %s at %s: the check runs could not be decoded: %v\n", *tag, commit, err)
		return 1
	}
	if len(document.CheckRuns) == 0 {
		fmt.Fprintf(stderr, "refusing release: tag %s at %s: no check run is recorded for this commit\n", *tag, commit)
		return 1
	}

	for _, name := range names {
		found := false
		for _, run := range document.CheckRuns {
			if run.Name != name {
				continue
			}
			found = true
			if run.Status != "completed" {
				fmt.Fprintf(stderr, "refusing release: tag %s at %s: check %q has not concluded, its status is %s\n", *tag, commit, name, status(run.Status))
				return 1
			}
			if run.Conclusion != "success" {
				fmt.Fprintf(stderr, "refusing release: tag %s at %s: check %q concluded %s\n", *tag, commit, name, status(run.Conclusion))
				return 1
			}
		}
		if !found {
			fmt.Fprintf(stderr, "refusing release: tag %s at %s: check %q is not among the check runs recorded for this commit\n", *tag, commit, name)
			return 1
		}
	}

	fmt.Fprintf(stdout, "tag %s points at %s, which is in %s\n", *tag, commit, *branch)
	fmt.Fprintf(stdout, "checks %s concluded success\n", strings.Join(names, ", "))
	return 0
}

// status names a value the API left empty, so a refusal never reads as though
// the field said nothing on purpose.
func status(value string) string {
	if value == "" {
		return "unreported"
	}
	return value
}

func splitNames(value string) []string {
	names := make([]string, 0)
	for _, name := range strings.Split(value, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func gitOutput(dir string, args ...string) (string, error) {
	output, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(output)), nil
}

func gitRun(dir string, args ...string) error {
	if err := exec.Command("git", append([]string{"-C", dir}, args...)...).Run(); err != nil {
		return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return nil
}
