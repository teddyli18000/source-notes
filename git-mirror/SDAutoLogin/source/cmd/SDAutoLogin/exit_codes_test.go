package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// This file is the cross-check between the numbers this command line answers
// with and the words the usage text gives them. A number is what a script reads
// and nothing else: one number with two meanings on one command line is a
// monitor that acts on the wrong one, and a number the usage text does not
// explain is one a reader cannot use.
//
// Both sides come from the source rather than from a list kept beside it, which
// is the lesson of TestEveryRefusalNamesWordingThePageHas in internal/app: a
// check that reads a list of its own walks past a code added anywhere else. The
// scan below reads the returns of the two functions that decide the answers, and
// the numbers the front end exits with, so a new code fails here until the usage
// text and the other command are both looked at.

// exitCodeEntry is one line of the "Exit codes:" section: the number, then the
// sentence that says when it is answered.
var exitCodeEntry = regexp.MustCompile(`^  (\d+)   (\S.*)$`)

// usageText is the usage text of this build, as `SDAutoLogin help` prints it.
func usageText(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	printUsage(&b)
	return b.String()
}

// exitCodesInUsage reads the "Exit codes:" section of the usage text and returns
// the number of each entry with the lines that explain it. The section ends at
// the first line that starts a new heading, so an entry added below another
// section is not counted as an exit code.
func exitCodesInUsage(t *testing.T) map[int][]string {
	t.Helper()
	text := usageText(t)
	const heading = "\nExit codes:\n"
	at := strings.Index(text, heading)
	if at < 0 {
		t.Fatal("the usage text has no Exit codes: section")
	}
	entries := map[int][]string{}
	current := -1
	for _, line := range strings.Split(text[at+len(heading):], "\n") {
		if strings.TrimSpace(line) == "" {
			current = -1
			continue
		}
		if !strings.HasPrefix(line, "  ") {
			// A heading of its own: the section is over.
			break
		}
		if m := exitCodeEntry.FindStringSubmatch(line); m != nil {
			code, err := strconv.Atoi(m[1])
			if err != nil {
				t.Fatalf("%q is not a number: %v", m[1], err)
			}
			if _, twice := entries[code]; twice {
				t.Errorf("the usage text explains exit code %d twice", code)
			}
			current = code
			entries[code] = []string{strings.TrimSpace(m[2])}
			continue
		}
		if current >= 0 {
			entries[current] = append(entries[current], strings.TrimSpace(line))
		}
	}
	return entries
}

// exitCodesReturnedBy reads the named functions out of the named files and
// returns every number they can hand back, with what the source called it. A
// literal and a constant are both read: the answer is the number, and how the
// program spells it is not the contract.
func exitCodesReturnedBy(t *testing.T, files []string, funcs ...string) map[int][]string {
	t.Helper()
	fset := token.NewFileSet()
	parsed := make([]*ast.File, 0, len(files))
	for _, name := range files {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		parsed = append(parsed, file)
	}

	// The values the constants hold, so `return loginRefused` counts as the number
	// it is. Only the form `name = <int>` is read, which is how every exit code in
	// this package is written; a constant built out of an expression would be
	// reported as unseen rather than counted as zero.
	consts := map[string]int{}
	for _, file := range parsed {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok || len(value.Names) != len(value.Values) {
					continue
				}
				for i, name := range value.Names {
					if lit, ok := value.Values[i].(*ast.BasicLit); ok && lit.Kind == token.INT {
						if n, err := strconv.Atoi(lit.Value); err == nil {
							consts[name.Name] = n
						}
					}
				}
			}
		}
	}

	wanted := map[string]bool{}
	for _, name := range funcs {
		wanted[name] = true
	}
	found := map[string]bool{}
	codes := map[int][]string{}
	for _, file := range parsed {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || !wanted[fn.Name.Name] {
				continue
			}
			found[fn.Name.Name] = true
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				ret, ok := n.(*ast.ReturnStmt)
				if !ok {
					return true
				}
				for _, result := range ret.Results {
					switch e := result.(type) {
					case *ast.BasicLit:
						if e.Kind != token.INT {
							continue
						}
						if code, err := strconv.Atoi(e.Value); err == nil {
							codes[code] = append(codes[code], e.Value)
						}
					case *ast.Ident:
						if code, ok := consts[e.Name]; ok {
							codes[code] = append(codes[code], e.Name)
						}
					}
				}
				return true
			})
		}
	}
	for _, name := range funcs {
		if !found[name] {
			t.Errorf("%s was not found, so nothing about the codes it answers was checked", name)
		}
	}
	return codes
}

// frontEndExitCodes reads the numbers the front end exits with before a command
// runs, which is the one answer no command owns.
func frontEndExitCodes(t *testing.T) map[int][]string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("reading main.go: %v", err)
	}
	codes := map[int][]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Exit" || len(call.Args) != 1 {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "os" {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.INT {
			// os.Exit(runCommand(...)): the command's own answer, not the front end's.
			return true
		}
		if code, err := strconv.Atoi(lit.Value); err == nil {
			codes[code] = append(codes[code], "os.Exit("+lit.Value+")")
		}
		return true
	})
	return codes
}

// sortedCodes is the numbers of a set, in order, for the message of a failure.
func sortedCodes(codes map[int][]string) []string {
	numbers := make([]int, 0, len(codes))
	for code := range codes {
		numbers = append(numbers, code)
	}
	sort.Ints(numbers)
	spelled := make([]string, 0, len(numbers))
	for _, code := range numbers {
		spelled = append(spelled, strconv.Itoa(code)+" ("+strings.Join(codes[code], ", ")+")")
	}
	return spelled
}

// loginCodes and statusCodes are the two answers under this check, read out of
// the source each time so that a code added to a command without a thought for
// the other one is caught here.
func loginCodes(t *testing.T) map[int][]string {
	t.Helper()
	return exitCodesReturnedBy(t, []string{"cli.go"}, "cmdLogin", "loginExitCode")
}

func statusCodes(t *testing.T) map[int][]string {
	t.Helper()
	// cmdStatus is in cli.go and the answer it reads is in status_campus.go, so the
	// scan follows the two files the command is written in.
	return exitCodesReturnedBy(t, []string{"cli.go", "status_campus.go"}, "cmdStatus", "statusExitCode")
}

// TestTheTwoCommandsGiveNoNumberTwoMeanings compares the numbers the login and
// the status command answer with. 0 and 1 are the answers every command gives -
// the job was done, the job could not be done - and they mean the same thing in
// both. Every other number has to belong to one command: a script that loops on
// `login` and reads 4 as "the portal refused the password, stop" must not be
// given the same 4 by a `status` that means "this machine left the campus
// network", because the two call for opposite things.
func TestTheTwoCommandsGiveNoNumberTwoMeanings(t *testing.T) {
	login := loginCodes(t)
	status := statusCodes(t)
	if len(login) == 0 || len(status) == 0 {
		t.Fatalf("the scan found no exit code at all: login %v, status %v", sortedCodes(login), sortedCodes(status))
	}

	// The two answers both commands give, and nothing else, may be shared. 0 and 1
	// are here because both commands answer with them; 2 belongs to the front end
	// and is not one of either command's answers.
	shared := map[int]bool{0: true, 1: true}
	for code, spelled := range login {
		other, both := status[code]
		if !both {
			continue
		}
		if !shared[code] {
			t.Errorf("exit code %d is answered by both commands, as %v and as %v: one number with two meanings on one command line is a script that acts on the wrong one, so this one needs a number of its own",
				code, spelled, other)
		}
	}
	for _, code := range []int{0, 1} {
		if _, ok := login[code]; !ok {
			t.Errorf("login no longer answers %d, so the shared answers are not what this test compares: %v", code, sortedCodes(login))
		}
		if _, ok := status[code]; !ok {
			t.Errorf("status no longer answers %d, so the shared answers are not what this test compares: %v", code, sortedCodes(status))
		}
	}

	// The one thing the fifth pass found: the away answer was 4, the login
	// command's refusal, and the two are read by the same scripts.
	if spelled, ok := login[exitOffCampus]; ok {
		t.Errorf("the away answer %d (%s in login) is also what the login command answers somewhere, so a retry loop cannot tell a refused password from a machine that left: login %v, status %v",
			exitOffCampus, strings.Join(spelled, ", "), sortedCodes(login), sortedCodes(status))
	}
	for code, spelled := range status {
		if code == exitOffCampus {
			continue
		}
		if other, ok := login[code]; ok && !shared[code] {
			t.Errorf("status answers %d as %v, which the login command answers as %v", code, spelled, other)
		}
	}
}

// TestTheUsageExplainsEveryExitCodeTheBuildAnswers holds the "Exit codes:"
// section to the numbers the program actually answers, in both directions: a
// code without a line is one a reader cannot use, and a line without a code is a
// promise nothing keeps. Each line also has to name the command it belongs to,
// since 4 and 7 are both "something is wrong or different" to a reader who is
// not told which command asks.
func TestTheUsageExplainsEveryExitCodeTheBuildAnswers(t *testing.T) {
	login := loginCodes(t)
	status := statusCodes(t)
	front := frontEndExitCodes(t)
	if len(front) == 0 {
		t.Fatal("the scan found no os.Exit literal in main.go, so the refused command line has no code to check")
	}

	answered := map[int][]string{}
	for _, set := range []map[int][]string{login, status, front} {
		for code, spelled := range set {
			answered[code] = append(answered[code], spelled...)
		}
	}
	entries := exitCodesInUsage(t)
	if len(entries) == 0 {
		t.Fatal("the Exit codes: section was not read, so nothing was compared")
	}

	for _, code := range sortedInts(answered) {
		explained, ok := entries[code]
		if !ok {
			t.Errorf("the usage text does not explain exit code %d, which this build answers (%v)", code, answered[code])
			continue
		}
		text := strings.Join(explained, " ")
		if len(explained) == 0 || len(strings.TrimSpace(text)) < 20 {
			t.Errorf("exit code %d is explained as %q, which does not say when it is answered", code, text)
		}
		// The number says nothing on its own about which command answers it, and a
		// reader of `login` has no reason to look up what `status` means.
		if _, both := login[code]; both {
			if _, also := status[code]; !also {
				if !strings.Contains(text, "(login)") {
					t.Errorf("exit code %d is the login command's, and its line does not say so: %q", code, text)
				}
			}
			continue
		}
		if _, ok := status[code]; ok {
			if !strings.Contains(text, "(status)") {
				t.Errorf("exit code %d is the status command's, and its line does not say so: %q", code, text)
			}
		}
	}
	for _, code := range sortedInts(entries) {
		if _, ok := answered[code]; !ok {
			t.Errorf("the usage text explains exit code %d, which no command answers: %v", code, strings.Join(entries[code], " "))
		}
	}

	// The three the fifth pass found missing, named so that a section that dropped
	// them again fails here rather than in a reader's script.
	for _, code := range []int{loginRefused, loginUnreachable, loginAlreadyRunning, exitOffCampus} {
		if _, ok := entries[code]; !ok {
			t.Errorf("the usage text does not explain exit code %d, the number a script reads for this answer", code)
		}
	}
	for _, cmd := range []string{"login", "status"} {
		if !strings.Contains(usageText(t), "("+cmd+")") {
			t.Errorf("no line of the usage text says that an exit code belongs to %s", cmd)
		}
	}
}

// sortedInts is the numbers of a set, in order, so a failure lists them the way a
// reader would.
func sortedInts(codes map[int][]string) []int {
	numbers := make([]int, 0, len(codes))
	for code := range codes {
		numbers = append(numbers, code)
	}
	sort.Ints(numbers)
	return numbers
}
