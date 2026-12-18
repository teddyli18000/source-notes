package main

import (
	"os"
	"strings"
	"testing"
)

// The address of the settings page carries a one time token, so the program prints
// it to the console and keeps it out of logs/app.log: the log outlives the token and
// is copied around. The usage text used to say the opposite - "the one the log
// prints" - which sent a reader to a file that never holds it, and a reader who
// finds nothing there concludes the page was never served. The two tests below hold
// the text to what the program does, and the program to stderr while they are at it.

func TestTheUsageSendsTheReaderToTheConsoleForTheSettingsAddress(t *testing.T) {
	block := usageOptionBlock(t, usageText(t), "--settings=ADDR")

	// Where to look, named as the channel the program really writes to.
	for _, want := range []struct{ what, phrase string }{
		{"that the address is printed to the console", "console"},
		{"the channel inside that console, so a service manager's capture is no surprise", "standard error"},
		{"that the address is printed rather than left to guesswork", "printed"},
	} {
		if !strings.Contains(block, want.phrase) {
			t.Errorf("the --settings line does not say %s (%q):\n%s", want.what, want.phrase, block)
		}
	}

	// The file it is kept out of, by name: "the log" alone leaves the reader to guess
	// which one, and guessing is what the old wording punished.
	if !strings.Contains(block, "logs/app.log") {
		t.Errorf("the --settings line does not name the file the address is kept out of:\n%s", block)
	}
	if !strings.Contains(block, "never") {
		t.Errorf("the --settings line does not say the address is kept out of that file:\n%s", block)
	}

	// Why, and in the reader's own interest: a token written into a file stays on the
	// disk after it stops working.
	if !strings.Contains(block, "one time") {
		t.Errorf("the --settings line does not give the reason the address stays off the disk, that the token is one time:\n%s", block)
	}

	// The words this replaced, which are the defect itself. A line that sends the
	// reader back to the log fails here even while the rest of it reads well.
	for _, gone := range []string{"log prints", "the one the log", "into the log"} {
		if strings.Contains(block, gone) {
			t.Errorf("the --settings line sends the reader to the log again (%q):\n%s", gone, block)
		}
	}
}

// The usage text is only right while the program does what it says, and the print
// happens inside a run that does not come back, so this reads the line that prints
// it: stderr, and not the logger.
func TestTheSettingsAddressIsPrintedToStderrAndNotToTheLog(t *testing.T) {
	data, err := os.ReadFile("cli.go")
	if err != nil {
		t.Fatalf("reading cli.go: %v", err)
	}
	found := false
	for i, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, `"settings page at `) {
			continue
		}
		found = true
		if !strings.Contains(line, "os.Stderr") {
			t.Errorf("cli.go:%d prints the address somewhere other than the console, which is where the usage text sends the reader:\n%s", i+1, strings.TrimSpace(line))
		}
		if strings.Contains(line, "logging") {
			t.Errorf("cli.go:%d sends the address through the logger, and the log outlives the token:\n%s", i+1, strings.TrimSpace(line))
		}
	}
	if !found {
		t.Fatal("no line of cli.go prints \"settings page at ...\": either the address is no longer printed at all, or it is printed another way and the usage text has to be read against it")
	}
}
