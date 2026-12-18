//go:build !windows

package platform

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"sdautologin/internal/logging"
)

const appID = "sdautologin"

// autostartPath is the file the desktop reads, and "" when there is nowhere to
// put it: without a home directory the path would be relative, landing the entry
// where the desktop never looks.
func autostartPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", "com."+appID+".plist")
	}
	return filepath.Join(home, ".config", "autostart", appID+".desktop")
}

// AutostartState reports whether the desktop entry file exists and whether that
// could be found out at all. A machine with no home directory to keep one in has
// none, which is known: there is nowhere an entry could be. A file that cannot be
// examined - a directory in its place, a permission on the way to it - is not a
// machine without an entry, and comes back unknown rather than off.
func AutostartState() (enabled, known bool) {
	return autostartStateOf(statAutostart())
}

// AutostartEnabled reports whether the desktop entry file exists. A machine with
// no home directory to keep one in has none. Whether a false is an entry that is
// not there or one that could not be looked at is AutostartState.
func AutostartEnabled() bool {
	enabled, _ := AutostartState()
	return enabled
}

// statAutostart is the read AutostartState classifies: nothing for a file that is
// there, errEntryAbsent for an entry the machine does not have, and the failure as
// it came for anything else.
func statAutostart() error {
	path := autostartPath()
	if path == "" {
		return errEntryAbsent
	}
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return nil
	case os.IsNotExist(err):
		return errEntryAbsent
	default:
		return err
	}
}

// SetAutostart writes a desktop entry on Linux or a LaunchAgent on macOS, holding
// the command this run was started with (see SetAutostartArguments).
func SetAutostart(on bool) bool {
	path := autostartPath()
	if path == "" {
		logging.Log.Warn("this machine has no home directory to keep an autostart entry in")
		return false
	}
	if !on {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logging.Log.Warn("disabling autostart: %v", err)
			return false
		}
		logging.Log.Debug("autostart entry removed: %s", path)
		return true
	}
	if executablePath() == "" {
		logging.Log.Warn("this program cannot name its own executable, so no autostart entry was written")
		return false
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		logging.Log.Warn("creating autostart directory: %v", err)
		return false
	}
	content := entryContent()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		logging.Log.Warn("writing autostart entry: %v", err)
		return false
	}
	// The command line is what an entry that starts the wrong directory or the
	// wrong program is diagnosed from, and it never carries a password.
	logging.Log.Debug("autostart entry written: %s (exec %s)", path, autostartCommand())
	return true
}

// entryContent is the whole entry as this run would write it now: the desktop file
// Linux reads, or the property list macOS reads. Writing an entry and comparing one
// against what would be written both go through here, so what a comparison is made
// against is the file itself, escaping and all, rather than a rendering of it.
func entryContent() string {
	if runtime.GOOS == "darwin" {
		return macPlist()
	}
	return linuxDesktopEntry()
}

// ReadAutostartEntry returns the entry on this machine and whether one is there at
// all: the program it starts and the arguments it passes, read back the way this
// platform keeps them. What the caller asks of it is whether that is still an entry
// this program can be started from, so an entry that is there and holds no command
// that can be read comes back with no program, which is not the program running.
func ReadAutostartEntry() (AutostartEntry, bool) {
	path := autostartPath()
	if path == "" {
		return AutostartEntry{}, false
	}
	body, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
		return AutostartEntry{}, false
	case err != nil:
		// An entry that cannot be read is not one this program can be started from,
		// and saying so is what brings the caller to write a readable one.
		logging.Log.Warn("reading the autostart entry: %v", err)
		return AutostartEntry{}, true
	}
	if runtime.GOOS == "darwin" {
		return readLaunchAgent(body)
	}
	return readDesktopEntry(body), true
}

// readDesktopEntry takes the command out of the Exec key of the file the desktop
// reads, which is where desktopCommand wrote it. A file without that key is an
// entry that starts nothing.
func readDesktopEntry(body []byte) AutostartEntry {
	for _, line := range strings.Split(string(body), "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "Exec=")
		if !ok {
			continue
		}
		args := desktopArguments(value)
		if len(args) == 0 {
			return AutostartEntry{}
		}
		return AutostartEntry{Program: args[0], Arguments: args[1:]}
	}
	return AutostartEntry{}
}

// readLaunchAgent takes the command out of the ProgramArguments array of the
// property list macOS reads, which is the array macPlist wrote.
func readLaunchAgent(body []byte) (AutostartEntry, bool) {
	var plist struct {
		Arguments []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal(body, &plist); err != nil {
		logging.Log.Warn("reading the launch agent: %v", err)
		return AutostartEntry{}, true
	}
	if len(plist.Arguments) == 0 {
		return AutostartEntry{}, true
	}
	return AutostartEntry{Program: plist.Arguments[0], Arguments: plist.Arguments[1:]}, true
}

// desktopArguments splits the value of an Exec key the way a desktop reads it:
// words separated by whitespace, a quoted word kept together, and the escapes
// desktopQuote writes undone. A backslash stands for the character after it, which
// is how desktopQuote writes a backslash, a quote, a backtick and a dollar sign,
// and a doubled percent sign is one percent sign, which is how a literal one is
// written where a field code would otherwise start.
func desktopArguments(value string) []string {
	var (
		args    []string
		word    strings.Builder
		quoted  bool
		started bool
	)
	flush := func() {
		if started {
			args = append(args, word.String())
			word.Reset()
			started = false
		}
	}
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case c == '\\' && i+1 < len(value):
			i++
			word.WriteByte(value[i])
			started = true
		case c == '"':
			quoted = !quoted
			started = true
		case c == '%' && i+1 < len(value) && value[i+1] == '%':
			i++
			word.WriteByte('%')
			started = true
		case !quoted && (c == ' ' || c == '\t' || c == '\n'):
			flush()
		default:
			word.WriteByte(c)
			started = true
		}
	}
	flush()
	return args
}

func linuxDesktopEntry() string {
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=SDAutoLogin\n" +
		"Comment=Campus network auto login\n" +
		"Exec=" + desktopCommand() + "\n" +
		"Terminal=false\n" +
		"X-GNOME-Autostart-enabled=true\n"
}

// desktopCommand is the value of the Exec key: this program by its full path and
// the arguments this run repeats. A desktop reads that value with rules of its
// own - inside a quoted argument a double quote, a backtick, a dollar sign and a
// backslash are escaped with a backslash, and a percent sign starts a field code
// wherever it stands - so the value is put together here rather than out of
// autostartCommand, which follows the rule a Windows command line is read by.
func desktopCommand() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	out := desktopQuote(exe)
	for _, arg := range autostartArgumentList() {
		out += " " + desktopQuote(arg)
	}
	return out
}

// desktopQuote renders one argument of the Exec value. A percent sign is a field
// code wherever it stands, so a literal one is written as two - %i would otherwise
// turn into an icon option and %u into the address of the file - and an argument
// that a desktop would read as more than one word is quoted with its quotes,
// backticks, dollar signs and backslashes escaped. An argument that needs none of
// that is left as it is, since a person reads the entry too.
func desktopQuote(arg string) string {
	if arg == "" {
		return `""`
	}
	escaped := strings.NewReplacer(
		"\\", "\\\\",
		"\"", "\\\"",
		"`", "\\`",
		"$", "\\$",
		"%", "%%",
	).Replace(arg)
	if !strings.ContainsAny(escaped, " \t\n\"'\\><~|&;$*?#()`") {
		return escaped
	}
	return `"` + escaped + `"`
}

func macPlist() string {
	exe, _ := os.Executable()
	arguments := "<string>" + xmlEscape(exe) + "</string>"
	for _, arg := range autostartArgumentList() {
		arguments += "<string>" + xmlEscape(arg) + "</string>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.` + appID + `</string>
  <key>ProgramArguments</key>
  <array>` + arguments + `</array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
`
}

// xmlEscape makes a path safe to put in the property list. One holding & or <
// would make the file invalid, leaving an entry that is there and does nothing.
func xmlEscape(s string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}
