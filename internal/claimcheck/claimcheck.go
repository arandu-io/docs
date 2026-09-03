// Package claimcheck resolves what the documentation says about the aru
// command line against the source that provides it.
//
// A link that stops resolving is visible; a claim that stops being true is not.
// "aru doctor explains what it found" reads the same whether the command exists
// or was renamed two releases ago, and a reader decides against it either way.
// So every command and flag written in a code span or a fenced block is
// resolved against the CLI source, and a claim that cannot be resolved -- the
// source absent, unreadable, or declaring nothing -- fails rather than being
// passed over, because a skip is indistinguishable from a pass in a green
// build.
//
// The frozen archive is left alone: what it says about a command is a record of
// what was true when it was written, and correcting it would be a change to a
// decision already taken.
package claimcheck

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	codeSpan = regexp.MustCompile("`([^`]*)`")
	fence    = regexp.MustCompile("^\\s*(?:```|~~~)")
	// The tool, then the command: a word boundary before "aru" so a repository
	// path or a longer word is not read as an invocation of it.
	invocation = regexp.MustCompile(`(?:^|[^\w/-])aru\s+([A-Za-z][\w:-]*)`)
	flagName   = regexp.MustCompile(`--[A-Za-z][\w-]*`)
)

// extensions are the files a claim can be written in. The issue template is
// YAML holding Markdown, and a command named there goes stale the same way.
var extensions = map[string]bool{".md": true, ".yml": true, ".yaml": true}

// surface is what the CLI source declares: the commands it answers to, and for
// each the flags its usage line names.
type surface struct {
	flags map[string][]string
}

// claim is one command written in the documentation, with the flags written
// beside it.
type claim struct {
	path    string
	line    int
	command string
	flags   []string
}

// Run resolves the claims written in the Git repository containing dir against
// the aru source named by --aru. It writes the report to stdout and what could
// not be resolved to stderr, and returns the process exit code the command
// should use.
func Run(dir string, args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("check-claims", flag.ContinueOnError)
	set.SetOutput(stderr)
	aru := set.String("aru", "", "the aru source that answers for the commands the documentation names")
	if err := set.Parse(args); err != nil {
		return 2
	}

	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		fmt.Fprintf(stderr, "check-claims: %v\n", err)
		return 1
	}
	listed, err := gitOutput(root, "ls-files")
	if err != nil {
		fmt.Fprintf(stderr, "check-claims: %v\n", err)
		return 1
	}

	claims := make([]claim, 0)
	files := 0
	for _, path := range strings.Split(listed, "\n") {
		if path == "" || strings.HasPrefix(path, "_archive/") || !extensions[filepath.Ext(path)] {
			continue
		}
		contents, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			fmt.Fprintf(stderr, "check-claims: %v\n", err)
			return 1
		}
		found := read(path, string(contents))
		if len(found) != 0 {
			files++
		}
		claims = append(claims, found...)
	}

	// The source is read even when nothing claims anything, so a documentation
	// set that stopped naming commands does not quietly stop checking them.
	declared, err := resolve(*aru)
	if err != nil {
		fmt.Fprintf(stderr, "check-claims: %v\n", err)
	}

	verified, missing, unresolvable := 0, 0, 0
	problems := make([]string, 0)
	for _, item := range claims {
		if declared == nil {
			unresolvable++
			problems = append(problems, fmt.Sprintf("%s:%d: unresolvable: aru %s could not be resolved, the aru source was not read",
				item.path, item.line, item.command))
			continue
		}
		if reason := judge(item, declared); reason != "" {
			missing++
			problems = append(problems, fmt.Sprintf("%s:%d: missing: %s", item.path, item.line, reason))
			continue
		}
		verified++
	}

	fmt.Fprintf(stdout, "%d claims about aru in %d files: %d verified, %d missing, %d unresolvable\n",
		len(claims), files, verified, missing, unresolvable)
	for _, problem := range problems {
		fmt.Fprintln(stdout, problem)
	}
	if declared == nil || missing != 0 || unresolvable != 0 {
		return 1
	}
	fmt.Fprintln(stdout, "every documented command and flag resolves against the aru source.")
	return 0
}

// judge returns why a claim does not hold, or the empty string when it does.
func judge(item claim, declared *surface) string {
	flags, ok := declared.flags[item.command]
	if !ok {
		return fmt.Sprintf("aru %s is not a command the aru source declares", item.command)
	}
	for _, named := range item.flags {
		found := false
		for _, candidate := range flags {
			if candidate == named {
				found = true
				break
			}
		}
		if !found {
			return fmt.Sprintf("aru %s does not declare %s", item.command, named)
		}
	}
	return ""
}

// read finds the claims written in one file: inside a fenced block the whole
// line is code, and outside one only a code span is.
func read(path, contents string) []claim {
	claims := make([]claim, 0)
	fenced := false
	for number, line := range strings.Split(contents, "\n") {
		if fence.MatchString(line) {
			fenced = !fenced
			continue
		}
		chunks := []string{line}
		if !fenced {
			chunks = nil
			for _, match := range codeSpan.FindAllStringSubmatch(line, -1) {
				chunks = append(chunks, match[1])
			}
		}
		for _, chunk := range chunks {
			for _, match := range invocation.FindAllStringSubmatch(chunk, -1) {
				claims = append(claims, claim{
					path: path, line: number + 1,
					command: match[1], flags: flagName.FindAllString(chunk, -1),
				})
			}
		}
	}
	return claims
}

// resolve reads the command surface out of the aru source: the command list,
// and the names the dispatcher answers before it consults that list. Nothing is
// run and nothing is built, so the answer is the same offline.
func resolve(dir string) (*surface, error) {
	if dir == "" {
		return nil, fmt.Errorf("--aru names the aru source that answers for the documented commands, and it was not given")
	}
	set := token.NewFileSet()

	listed, err := parser.ParseFile(set, filepath.Join(dir, "commands.go"), nil, 0)
	if err != nil {
		return nil, fmt.Errorf("the aru source at %s could not be read: %w", dir, err)
	}
	dispatched, err := parser.ParseFile(set, filepath.Join(dir, "main.go"), nil, 0)
	if err != nil {
		return nil, fmt.Errorf("the aru source at %s could not be read: %w", dir, err)
	}

	found := &surface{flags: make(map[string][]string)}
	for _, name := range builtins(dispatched) {
		found.flags[name] = nil
	}
	for name, usage := range declared(listed) {
		found.flags[name] = flagName.FindAllString(usage, -1)
	}
	if len(found.flags) == 0 {
		return nil, fmt.Errorf("the aru source at %s declares no command, so nothing could be resolved against it", dir)
	}
	return found, nil
}

// declared reads the name and usage of every entry in the command list.
func declared(file *ast.File) map[string]string {
	commands := make(map[string]string)
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || spec.Names[0].Name != "commands" || len(spec.Values) != 1 {
			return true
		}
		list, ok := spec.Values[0].(*ast.CompositeLit)
		if !ok {
			return true
		}
		for _, element := range list.Elts {
			entry, ok := element.(*ast.CompositeLit)
			if !ok {
				continue
			}
			fields := make(map[string]string)
			for _, item := range entry.Elts {
				pair, ok := item.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := pair.Key.(*ast.Ident)
				if !ok {
					continue
				}
				if value, ok := text(pair.Value); ok {
					fields[key.Name] = value
				}
			}
			if name := fields["name"]; name != "" {
				commands[name] = fields["usage"]
			}
		}
		return false
	})
	return commands
}

// builtins reads the names the dispatcher answers itself, which never reach the
// command list and are documented all the same.
func builtins(file *ast.File) []string {
	names := make([]string, 0)
	ast.Inspect(file, func(node ast.Node) bool {
		clause, ok := node.(*ast.CaseClause)
		if !ok {
			return true
		}
		for _, expr := range clause.List {
			if value, ok := text(expr); ok && !strings.HasPrefix(value, "-") {
				names = append(names, value)
			}
		}
		return true
	})
	sort.Strings(names)
	return names
}

func text(expr ast.Expr) (string, bool) {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		return "", false
	}
	return value, true
}

func gitOutput(dir string, args ...string) (string, error) {
	output, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(output)), nil
}
