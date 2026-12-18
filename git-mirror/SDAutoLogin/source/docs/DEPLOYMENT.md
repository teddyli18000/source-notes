# Deployment

**English** | [简体中文](DEPLOYMENT.zh-CN.md)

Use `run`: it keeps checking with no tray and no display, logs to the standard error,
and exits on `SIGTERM`. It refuses to start without an account, so write one down
first — on the command line with `--save`, or from the settings page when the service is
started with `--settings`.

A release ships the same program, built without the tray: a package for every
distribution, a Windows archive, `SHA256SUMS` and `SHA256SUMS.sig` next to the packages,
a container image built from the [Dockerfile](Dockerfile), and - beside all of them - the two
builds that carry a window of their own, `SDAutoLogin-app-linux-amd64` and
`SDAutoLogin-app-windows-amd64.exe`, for a machine with no browser to show the settings page
in ([A build with a window of its own](#a-build-with-a-window-of-its-own)).

## Contents

- [A build with a window of its own](#a-build-with-a-window-of-its-own)
- [The command line](#the-command-line)
- [The campus network](#the-campus-network)
- [The log](#the-log)
- [Cross compiling](#cross-compiling)
- [Packages](#packages)
- [Debian, Fedora, RHEL, openSUSE and Arch](#debian-fedora-rhel-opensuse-and-arch)
- [Windows](#windows)
- [Signing the Windows binaries](#signing-the-windows-binaries)
- [systemd](#systemd)
- [Container](#container)
- [OpenWrt](#openwrt)
- [What `dist/` holds, and what a release needs](#what-dist-holds-and-what-a-release-needs)
- [Known limitation: the access list on macOS and the BSDs](#known-limitation-the-access-list-on-macos-and-the-bsds)

## A build with a window of its own

The default build is pure Go: no cgo, so one machine cross compiles every architecture
this project ships, including the three Windows ones and the MIPS build for OpenWrt.

Such a build shows the settings page in a browser: a window of its own when a
Chromium-family browser is installed (`--app`), a tab otherwise. It says which of the two
happened.

A build made with `-tags webview` carries the platform web view instead, so no browser has
to be installed at all: WebView2 on Windows, WKWebView on macOS, WebKitGTK on Linux. It
costs cgo, and therefore a C toolchain for the target, and two tasks make it - what a release
ships is what they write:

```sh
# Linux: this machine's build, written to dist/SDAutoLogin-app-linux-amd64. The module
# asks pkg-config for webkit2gtk-4.1 through the local patch described in
# vendor/PATCHES.md, so the development packages are the 4.1 ones; the task asks
# pkg-config for them first, and names the three packages when one is missing.
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
go run ./tools/build app

# Windows, amd64 only: cgo needs a C++ cross compiler, and this project has no i686 or
# arm64 one, so this tag cannot produce those two builds. Cross compiled here, from
# Linux, into dist/SDAutoLogin-app-windows-amd64.exe.
sudo apt install g++-mingw-w64-x86-64
go run ./tools/build app-windows
```

A machine that runs one of them needs the web view itself, which is not in the file:

| | needs at run time | without it |
|---|---|---|
| Linux | `libwebkit2gtk-4.1-0` and `libgtk-3-0` (`libgtk-3-0t64` from Ubuntu 24.04 on, which provides the same `libgtk-3.so.0`), plus what those two pull in: `libjavascriptcoregtk-4.1-0`, `libsoup-3.0-0` | it does not start, and the dynamic loader says which library is missing |
| Windows | the WebView2 runtime (Evergreen), which Windows 11 and an updated Windows 10 already carry | it shows the page in a browser instead, and the log carries the line that says why |

Nothing declares those two dependencies yet, because neither file is a package: the
`sudo apt install` above is the other half of a machine with no browser.
[docs/APP-WINDOW.md](APP-WINDOW.md) has the measured sizes, the `ldd` of the Linux one, and
why this release ships them as bare files rather than as a package.

The two files under `vendor/` that are not upstream - the pkg-config line, and one
`#include` that the mingw headers spell differently - are in
[vendor/PATCHES.md](../vendor/PATCHES.md), together with what `go mod vendor` would undo.

The window draws itself on a thread of its own, because the tray already owns the main
thread's message loop on Windows and macOS. It loads the same loopback address as the
browser path, so the token, the cookie and the `X-Auth-Token` rule are unchanged: this
changes what draws the page, not what may read it.

## The command line

The console and the settings page are two ways to the same configuration: both write
`config.json`, and both read back what the other wrote.

Every setting the page offers can be given here as well, so a machine with no browser and
no display is provisioned without opening a page. The exception is the password: set it
through the page or with `--set-password` (`--password` and `--password-file` are the other two
forms, for the entry a secret belongs to and for the file a service reads it from).

Nothing is written down without `--save`, so one line serves both a run from a terminal and
the machine that keeps it.

An out-of-range number, or a value the configuration would replace in memory rather than
only report — an address that is not an absolute http or https address, an account prefix
that carries a space — is refused while the line is read, with exit code 2. A script then
cannot believe it wrote a value the next start reads as the shipped default.

`--save` writes the file and nothing more: a `run` already going keeps the configuration it loaded
until it is reloaded. For a service that is `systemctl reload sdautologin`; the three steps are under
[Changing a setting on a running service](#changing-a-setting-on-a-running-service).

An out-of-range number is refused with the range named: `--interval=999999` exits 2 and says
*"`--interval` takes a number of seconds from 5 to 86400, and "999999" is not one"*.

A save from the settings page is answered as a save that did not happen: status 500, the
message key in `error`, and the field path in `errors`, which puts the wording beside the input.

The one path that still puts a number back in range is the loader: a value edited into
`config.json` by hand is replaced when the file is read, with the pair in the log —
`checkIntervalSeconds=999999 was replaced in memory with 86400`.

That is a repair of an existing file, not an entry point accepting the value; an older file that
carries an out-of-range number gets the same.

This is the usage text of this build, `SDAutoLogin help`:

```text
Usage:
  SDAutoLogin [command] [options]

Without a command the tray icon starts and the settings page is served on
loopback.

Commands:
  run            run in the background, no tray
  status         print the current session state once and exit; the exit code is
                 the answer: 0 online, 1 the portal could not be asked or said
                 nothing usable, 3 the portal says this client is not signed in,
                 7 this machine is not on the campus network, which is a state of
                 its own and not a failure
  status --json  print the same as one line of JSON, for a monitoring script; the
                 "campus" field is "on", "off" or "unknown", so a script or a
                 container health check can tell a machine that left the campus
                 network from a portal that is down
  update         look for a newer release of this program and print what was
                 found. This is the manual check, so it asks whatever
                 checkForUpdates says; updateChannel still decides which
                 releases it is offered. It also says when this build carries no
                 signing key, and then installs nothing
  update --install
                 install the release it found, when this copy can replace itself
  update --json  print the same as one line of JSON, for a script
  login          submit one login with the configured account and print the reply;
                 nothing is submitted while the portal already shows this client
                 online, since the portal allows one session per address
  config         interactive setup, writes config.json
  config --show  print the effective configuration (password never included)
  version        print the version
  help           print this text

Exit codes:
  A number is what a script reads, so one number never means two things on one
  command line: 0 and 1 are what every command answers - it did the job, or it
  could not - 2 is the front end refusing the line, and every other number
  belongs to one command.

  0   the command did what it was asked: the portal reports this client online
      (status), the credentials were accepted or the session was already up
      (login), the check ran (update), the settings were written (config), or
      the version and this text were printed

  1   the command could not do the job: the portal could not be asked or
      answered nothing usable (status), there is nothing to sign in with - no
      account, or a configuration that cannot be read (login), the release page
      could not be asked or what was asked for could not be done (update), the
      configuration could not be read or written (config), or a run could not
      start (run); the same number for the failures a script treats alike

  2   the command line was refused before any command ran: an unknown option, a
      missing value, an option that belongs to another command, an unknown
      command; and the start that finds no directory to keep config.json and
      logs/ in

  3   the portal answered and says this client is not signed in (status)

  4   the portal answered and refused these credentials (login): do not retry,
      check the account and the password first, since sending a password the
      portal has already refused again is what locks an account

  5   the portal could not be asked, or answered something that is not a login
      answer (login): retrying later is the right thing to do

  6   another copy of the program is running and owns the login (login): this
      one submitted nothing, since two logins over one session would race

  7   this machine is not on the campus network (status): the same test the
      check loop runs, so with campusCIDRs naming any range, none of them holds
      an address of this machine. Nothing is wrong with a machine that left the
      campus network - the program is idle there by design - so this code is
      reported instead of 1 or 3, and a container that is expected to be away
      stays healthy

Global option:
  --home=DIR          keep config.json and logs/ in DIR instead of next to the
                      executable, so a service or a container can point them at
                      a writable directory. One directory is one copy of the
                      program: the program runs once per directory, and a copy
                      started with another --home keeps its own settings and is
                      not stopped by this one
  --no-log            keep the log on the console alone instead of also writing
                      logs/app.log. A machine with a small flash wants this: its
                      syslog already keeps what the program writes to the
                      console, and the file would be the same text on the flash
                      a second time
  --quiet             leave out the per check detail and keep the lines that
                      report a change of state. A service whose console goes into
                      the system log wants this: a check writes a line once per
                      interval, fifteen seconds apart by default, and that fills
                      a router's log ring within the hour and pushes every other
                      service's lines out of it

Options, for the commands that read the account:
  --account=USER:PASSWORD[@SERVICE[+SERVICE...]]
                      one entry of the login list, and the option may be
                      repeated: the order they are given in is the order they are
                      tried, and the first one that signs in is the one the
                      session keeps. A service is a name such as zgyd, the @ of
                      the portal's own spelling being optional; leaving the part
                      after the password out means the campus network itself. The
                      @ separates the password from the services, so a password
                      that holds one has to be given with --username and
                      --password instead.
  --username=NAME     use this account, as the single entry of the list
  --password=SECRET   use this password instead of the configured one, which
                      without --username is the first entry of the list
  --password-file=PATH
                      read the passwords from PATH instead, in the two shapes
                      the passwordFile setting takes: no colon on any line is
                      one password, for the first entry of the list, and a
                      colon is one account:password per line. A secret given on
                      the command line is in the process list of every user on
                      the machine, so this is the form to use from a script, a
                      service or a container. A systemd unit that hands the
                      secret over with LoadCredential needs neither: the
                      program reads $CREDENTIALS_DIRECTORY/password itself
  --isp=SUFFIX        service suffix such as @zgyd, an empty value for the
                      campus network itself
  --add-account=USER:PASSWORD[@SERVICE[+SERVICE...]]
                      add one entry to the end of the login list and keep the
                      ones already there, written as --account is; the option
                      may be repeated
  --remove-account=USER
                      take that entry out of the login list; the option may be
                      repeated
  --set-password=USER:SECRET
                      change the password of that entry and leave the rest of
                      it as it is
  --set-isp=USER:SERVICE[+SERVICE...]
                      change the service types of that entry, in the order they
                      are to be tried; an empty value is the campus network
  --disable-account=USER
                      leave that entry out of the login list without deleting
                      its password
  --enable-account=USER
                      put that entry back into the login list
  --save              write what was given here into config.json as well,
                      instead of using it for this run only

Options, for the settings a machine with no browser and no display would
otherwise have to open the settings page for:
  --interval=SECONDS  the gap between the end of one check and the start of the
                      next, 5 to 86400
  --timeout=SECONDS   how long one request to it may take, 2 to 900
  --auto-login=BOOL   sign in again when the session was dropped
  --check-internet=BOOL
                      ask the probe addresses whether there is a network at all
                      once the session is up; it feeds the status display and
                      does not decide the login
  --verbose-log=BOOL  write the detail of every check, not only every change
  --log-to-file=BOOL  write logs/app.log as well as the console
  --switch-to-preferred-service=BOOL
                      sign in again when the session is up on a service type
                      other than the first one of its entry
  --check-for-updates=BOOL
                      look for a newer release while running
  --update-channel=stable|prerelease
                      which releases an update may move to
  --language=auto|zh|en
                      the language of the settings page, the log and the report
  --portal=URL        the portal home page, read for the client IP, and the
                      address the passwords are submitted to
  --eportal=URL       the Dr.COM eportal root the login request goes to
  --account-prefix=TEXT
                      what is put in front of every account as it is submitted
  --probe-url=URL     one address asked whether there is a network at all; the
                      option may be repeated, and what it names replaces the
                      whole list; an empty value says no probe is made
  --off-campus-interval=SECONDS
                      the longest wait between checks while the cheap pre-check
                      judges this machine not to be on the campus network, 5 to 86400:
                      with no campusCIDRs named, that judgement is the
                      portal page not answering, and with ranges named it is no
                      address of this machine being inside one. A round it stops
                      is one look at the portal, without a sign-in, and the wait
                      grows to this bound instead of staying at --interval
  --preferred-move-limit=N
                      how many refusals the portal may answer while moving a
                      session that is already up onto the first service type of
                      its entry, 0 meaning no limit. Only the portal's own
                      refusals count: a sign-in that times out or cannot be made
                      is not one of them. Once that many have been answered the
                      program stops asking on its own and says so, and moving
                      the session is left to the reader
  --campus-cidr=CIDR  one address range of the campus network, such as
                      10.9.0.0/16; the option may be repeated, and what it names
                      replaces the whole list. The campus network is the portal
                      being reachable and an address of this machine being in one
                      of these ranges; an empty value says no range is used and
                      the portal alone decides

A BOOL is written true or false, or 1 and 0.

Option for the tray mode:
  --app[=ADDR]        open the settings page in a window of its own, without the
                      browser around it; ADDR is where to serve it, and leaving
                      it out keeps it on loopback. Needs a browser of the
                      Chromium family, and falls back to the default browser

Option for the run command:
  --settings=ADDR     also serve the settings page on ADDR, for example
                      127.0.0.1:8088 or 0.0.0.0:8088, so a machine with no tray
                      and no display can still be configured from a browser.
                      The address to open, token and all, is printed to the
                      console (standard error) and never to logs/app.log: the
                      token is one time, and a file would keep it on disk. Each
                      opening replaces it, so the newest line is the one that
                      works. The bare port is refused

Option for the status command:
  --json              print one line of JSON instead of the report; the exit
                      codes are the same either way

Option for the update command:
  --install           put the release the check found in place, when this build
                      can check what it downloads and this copy can replace
                      itself. Without the option nothing is downloaded

An option may also be written as --name value, but the form above is the one to
use when the value holds a character the shell would otherwise act on, such as
the @ of a service suffix.

Options are read from the command line, so a container or a service without a
terminal can be provisioned without running the setup wizard.

Shortcuts:
  -cli, -daemon   same as the run command
  -test-login     same as the login command

Files:
  config.json and logs/ live next to the executable, or in the directory named
  by --home.
```

## The campus network

Two things decide whether a round treats this machine as on the campus network; the first
is asked before the round reads anything else:

- the portal page answers. One request to `portalBaseUrl` with a deadline of **two seconds of
  its own**, not `httpTimeoutSeconds`: off the campus network nothing answers, and waiting
  the timeout a round uses would make every wake-up cost that. A redirect and a 5xx count
  as an answer; a timeout does not.
- when `campusCIDRs` names any range: the address this machine would reach the portal from is
  inside one of them. This half separates a portal reachable from anywhere — a campus that
  publishes its portal — from the campus network itself.

That half is the route's answer, not the machine's: the kernel is asked which source address
a socket to the portal page would leave from, a local question that sends no packet. Only a
route that cannot be asked (or an address the kernel has not settled on) falls back to
walking every interface address, as this half did before.

`campusCIDRs` is a list of ranges in CIDR notation: one row per range on the settings page,
one element per value in `config.json`, for example `10.9.0.0/16` and `fd00::/8`. Both the wired
and the wireless range belong there when the two differ; an IPv6 range is written the same
way.

An IPv6 range answers the second half of the test and only that half. The portal this
project is written against is an **IPv4 address** — `portalBaseUrl` ships as `http://10.9.1.3/`,
an IPv4 literal — and the first half is one request to it.

Where nothing routes to that address, every round is judged off campus whatever the list
holds, so a range written for IPv6 is worth having when the portal answers over IPv6 as
well. It cannot stand in for a portal that does not.

An empty list is a criterion of its own — the portal alone — and it is what ships: a campus
with the same address on the wired and the wireless side needs no range.

A value that is not a range is refused where it is written: the page will not save it, and
the command line refuses it with exit code 2.

A file edited by hand is reported by the load, naming the row, and the value is **kept exactly
as written** — left out of the ranges in use, because dropping it would be a range that
quietly stopped counting. The run goes on with the ranges it could read.

That empty list is spelled one way: a freshly created `config.json` holds `[]`, a save from the
page writes `[]`, and `config --show` prints it as an empty value; the one value means no
range.

A range that would make the second half of the test a constant is accepted rather than
refused, with a warning when the file is read and on every save: `0.0.0.0/0`, one that holds
the loopback or a link-local address of this machine, or one broader than a campus (IPv4
`/8` or less, IPv6 `/16` or less) that holds one of its other addresses.

Such a range makes every round look on-campus: the long wait and the `offCampus` state never
happen, and every round asks the portal, which is the behaviour this feature removed. A
campus-sized range that holds this machine's address (for example `10.9.0.0/16` and
`10.9.1.23`) is exactly what the configuration is for and draws no warning.

What a round does with the answer:

| The portal page | The address it reaches the portal from | The round |
| --- | --- | --- |
| answers | in a range, or no ranges named | the full check, as before |
| answers | in no range | **away**: nothing is signed in, the session list is not read, the state is `offCampus`, and the wait grows |
| does not answer | in a range | the portal's own trouble: the state is `error` with the failure backoff, and the round does not ask the portal a second time |
| does not answer | in no range, or no ranges named | **away**, as above |

The fourth case is what a machine carried out of the building meets, the third a portal that
is down while the machine is on the campus network: they are told apart on purpose, because
one has nothing to fix and the other has a portal to look at.

With no ranges named the first half decides alone, so a portal that is down while the
machine is on the campus network looks the same as a machine that went away. Naming
`campusCIDRs` is what tells the two apart.

A machine whose own addresses cannot be listed is reported with a warning, and that failure
is not turned into an away round: the full check runs when the portal answers, and the
portal is reported unreachable when it does not, rather than a failure of the environment
locking the machine out of signing in.

**The wait away from the campus network** starts at `checkIntervalSeconds`, doubles with every round
in a row that found the machine away, and is capped by `offCampusCheckSeconds`; it is never
taken below `checkIntervalSeconds` — a longer interval is not shortened.

The cap is a real maximum: each wait is drawn at random between three quarters of the value
the doubling reached and that value, so no round waits longer than the configured seconds
once the doubling reaches it, and a lecture hall full of laptops does not ask at the same
moment.

A change of the machine's network, a request from the reader and a stop each end the wait
where it stands. A change of the network is a notification on Linux, Windows and macOS.

Where there is none to subscribe to — the BSDs, or a machine where the subscription failed
at run time — a periodic source only sends ticks, and a tick neither starts a round nor
moves the timer: the machine is seen at the next scheduled look, i.e. within
`offCampusCheckSeconds`.

A change within two seconds of the round just run is part of the same burst; while the
portal's own failure backoff is running, a change makes the cheap two-second look only and
does not sign in.

A machine whose interfaces keep changing — a dock, a VPN, containers — therefore asks more
often than the cap: one round per change outside that two-second window.

A round away is one cheap look at the portal. The release check, when `checkForUpdates` is on and
the wait since the last one is over, still runs on its own: it asks the release page, not the
portal, so a machine away from the campus network can still notice a new version.

**What `status` answers.** `status` does not wait for a round: it asks the portal once and
evaluates the same campus test on that answer, without signing in. `status --json` carries
`"campus": "on" | "off" | "unknown"`, the text report prints a `campus` line, and `campus: off` exits
`7`.

The older answers stay: `0` online, `1` unknown or a portal that could not be asked, `3` the
portal says this client is not signed in.

With no `campusCIDRs` named and a portal that does not answer, the verdict is `unknown` and the
exit code is `1`, with a note on stderr saying the configuration cannot tell the two apart;
naming ranges is what makes `1` and `7` different questions.

`7` is a number of its own rather than the `4` it first used, because `4` is the `login` command's
answer for credentials the portal refused: one command line, one meaning per number.

**The lines in the log.** The log stays English. These are the lines this gate and the way
back write; the `%s` and `%d` are filled in as the sentence reads:

```text
%s; the next cheap check is in %s
still away from the campus network after %d rounds: %s; the next cheap check is in %s
this machine is back on the campus network
could not read this machine's addresses (%v), so the campus network is judged on the portal alone: campusCIDRs are not applied this round
fell back to %s because %s was refused; the session is up, and moving it back is offered until the attempts are spent
give up moving onto %s after %d refusals: the session stays on %s, and moving it is left to the reader
```

The first is the reason the gate gives, which opens with `not on the campus network:`; it is
written once, on the round that finds the machine away, and the second stands in its place
on the rounds after it and is a detail line, so `--quiet` or `verboseLog` set to false leaves it
out.

The third is written on the round that finds the machine back. The fourth is a warning about
the environment. The fifth is written where a sign-in lands on a service type other than the
first one of its entry, and the sixth once, on the refusal that spends the last attempt.

**The way back.** A session that is up on a service type other than the first one of its
entry is marked as fallen back, and the page and the tray say which type it is on and which
one it fell back from; the page's line also carries a button that asks the portal once more.

Moving that session back submits a login against a working session, so the number of attempts
is bounded by `preferredMoveLimit` (three by default, `0` for no limit): a refusal from the portal
spends one, its silence does not, and the refusal that spends the last one writes the `give up moving onto` line above.

The count belongs to the session that is up: it starts again once the session is on the
preferred type, on a new session, or after a restart. The button stays after that — asking by
hand is not one of the attempts the configuration bounds.

## The log

The tray and `run` write the same lines, to the standard error always and to `logs/app.log` as
well unless `--no-log` says otherwise. The file sits next to the executable, or in the directory
`--home` names, and one generation of it is kept: a file that passes 4 MiB is renamed to
`app.log.1`, replacing the one before it, and a fresh `app.log` begins, so 8 MiB is the most the
log takes on disk.

A rotation that fails — on Windows, while the tray's *Open log* holds the file open — leaves it
growing instead and is not retried until the next start; nothing is overwritten then.

The one line that never reaches the file is the tokenised settings-page address: it goes to
the console (standard error) alone — on OpenWrt, that is what `logread` reads — because the log
outlives the token and is copied around.

How far back it reaches depends on `verboseLog`, which ships **on**: it writes a line or more per
check, and a campus network on the default fifteen second interval was measured at **327 KiB an
hour**, about 7.7 MiB a day.

Against a 4 MiB file with one rotation that is **about 25 hours** — the last day of checks, and
nothing older.

With `verboseLog` off (`--verbose-log=false`, or `--quiet`, or the setting cleared on the settings
page) only the lines that report a change of state are written, and the same file then
reaches back much further.

The detail is what a failed sign-in is diagnosed from, and it is what makes the log a rolling
day: turn it on while investigating one, and back off after. Change-of-state lines are
written either way, so a log with the detail off still says what the program did.

A machine that should not hold a second copy of what its console already keeps — a service whose
standard error goes to the system log, or a router with little flash — has `--no-log` and the
OpenWrt setting described [further down](#openwrt).

## Cross compiling

Cross compiling covers Windows and Linux. Windows is built for `amd64`, `arm64` and `386`; Linux for
`amd64`, `arm64`, `386`, `armv7`, `mips` and `mipsle` — nine targets in `targets()`, fifteen files
once the `-notray` ones below are counted.

The last three put in the file name what `GOARCH` alone does not say: `armv7` is the instruction set
of the 32 bit ARM build, and `mips-softfloat`/`mipsle-softfloat` are for the routers, which have no
floating point unit.

Both MIPS byte orders are built: the Atheros targets (ath79, ar71xx) are big endian, the
MediaTek ones (ramips, mt76x8) little endian.

Every Linux target is built twice. The second file has `-notray` in its name: no tray, and with it
no D-Bus client and none of the rest only a tray needs.

It is about a fifth smaller (10.75 MiB to 8.50 MiB for `mipsle`, measured on the current tree), and
it is the one for a router: a start with `--app` is refused there instead of being ignored. The
build that keeps the tray is the default one, for a desktop.

On a router, or any machine without a desktop, use `run`: the tray needs a desktop session, and the
settings page is reached over the network with `--settings`.

macOS is the exception: its tray needs cgo, so that build has to be made on macOS with the Xcode
command line tools installed (`xcode-select --install`). It cannot be cross compiled from Linux, and
the release matrix does not list it — see
[Known limitation](#known-limitation-the-access-list-on-macos-and-the-bsds).

The Windows executable carries an icon, version information and a DPI aware application
manifest, embedded from `winres/rsrc_windows_<arch>.syso`, one file per architecture (`amd64`, `arm64`,
`386`). The toolchain picks the file that matches the build.

The icon and those files are generated, from the drawing code and from `winres/winres.json`; the
`icon` and `resources` tasks regenerate them, inside `winres/`.

## Packages

`go run ./tools/build packages` writes a package for every distribution this program targets.
**The version is spelled differently in each format**, because each format's own rules say
so, so take the names from the tree you are packing rather than from a release you
remember:

```sh
$ go run ./tools/build version
tag=1.3.4
deb=1.3.4
pacman=1.3.4
rpm=1.3.4-1
```

| Distribution | Package | Installed with |
| --- | --- | --- |
| Debian, Ubuntu | `sdautologin_1.3.0-1_amd64.deb` | `apt install ./...` |
| Fedora, RHEL, openSUSE | `sdautologin-1.3.4-1.x86_64.rpm` | `dnf install` or `rpm -i` |
| Arch | `sdautologin-1.3.4-1-x86_64.pkg.tar.zst` | `pacman -U` |
| OpenWrt | `sdautologin_1.3.0-1_mips_24kc.ipk`, `..._mipsel_24kc.ipk` | `opkg install`, see [OpenWrt](#openwrt) |
| Windows | `SDAutoLogin-1.3.4-windows-amd64.zip` | unpack it |

Each one holds the same thing in the layout of its distribution: the program, built without
the tray; the systemd unit that runs it; the file that declares the `sdautologin` user it runs
as; the licence and the documents.

Three more carry the build that draws the page itself, and they are what a desktop installs.
They are new names beside the old ones - nothing above changed - and each declares what the
window build needs at run time, in the spelling of its own format:

| Distribution | Package | Declares |
| --- | --- | --- |
| Debian, Ubuntu | `sdautologin-app_1.3.4-1_amd64.deb` | `Depends: libwebkit2gtk-4.1-0, libgtk-3-0 \| libgtk-3-0t64` |
| Fedora, RHEL, openSUSE | `sdautologin-app-1.3.4-1.x86_64.rpm` | `Requires: libwebkit2gtk-4.1.so.0()(64bit), libgtk-3.so.0()(64bit)` |
| Arch | `sdautologin-app-1.3.4-1-x86_64.pkg.tar.zst` | `depend = webkit2gtk-4.1`, `depend = gtk3` |

The rpm asks by library rather than by package name because the name is not the same on the two
families it serves: Fedora ships the two libraries in `webkit2gtk4.1` and `gtk3`, openSUSE in
`libwebkit2gtk-4_1-0` and `libgtk-3-0`, and the capability rpm generates for a shared library is
the one string that resolves on both. A manager installs them for you either way.

The `-app` package and the plain one install the same `/usr/bin/SDAutoLogin`, so the `-app` one
conflicts with the plain one and - in the deb, where apt has a word for it - replaces it: a
machine has one of the two, and which one it has is a choice about what draws the settings page.
The three exist for the architecture they were built on, `amd64` in the workflow: the window
build is cgo and is not cross compiled here. [APP-WINDOW.md](APP-WINDOW.md) is the whole of what
they are.

`packages` refuses to pack a tree whose window builds are not in `dist/`: it names the file
that is missing and the task that writes it (`app` for this machine, `app-windows` for the
cross compiled one), because a release short one of them is a release whose download is a dead
end on that platform - and a list that quietly described only what was there would be harder to
notice than a file that cannot be found.

Settings and log live in `/var/lib/sdautologin`, and the package enables its service. Each one
has to be given an account before it stays up. OpenWrt is the one that differs, having no
systemd and no `/var/lib`; its section below has the details.

None of these needs a packaging toolchain installed. The Arch package is the exception: it is
packed with `zstd` when that is installed, with `xz` or `gzip` when it is not, and the task says
which it used — so its extension is `.pkg.tar.zst`, `.pkg.tar.xz` or `.pkg.tar.gz` on the machine
that packed it.

No package is signed. `dpkg -i`, `rpm -i` and `pacman -U` all take an unsigned package; pacman
complains only when its configuration asks for signatures and `LocalFileSigLevel` is not
`Optional`. A repository of your own needs a key of your own, which the build does not make.

`SHA256SUMS` is written next to the packages: one line per file **of this build**, in the
spelling of the `sha256sum` tool — a file left in `dist/packages` by an earlier build is not summed
and does not travel with the release.

That list is signed, and the program installs a release only when the signature holds. The
run signs `SHA256SUMS` with an ed25519 key and attaches `SHA256SUMS.sig` beside it.

The program checks the signature against a key compiled into it and then reads the digest of
the archive out of the verified list. A build that carries no key looks for a release,
reports it and installs nothing.

### The signing key

The key is made once, on a machine that keeps it:

```sh
go run ./tools/build keygen
```

It writes the private half to `signing.key` (`0600`) in this user's configuration directory
(`~/.config/sdautologin` on Linux, `%AppData%\sdautologin` on Windows), or to the file
`SDAUTOLOGIN_SIGNING_KEY_FILE` names, and the public half into `internal/update/publickey.go`, which is
committed.

The private half stays outside the checkout on purpose: a key beside the sources is a key in
every copy of the tree and in whatever a backup sweeps up. The contents of that file go into
the Gitea repository secret `SDAUTOLOGIN_SIGNING_KEY`, which the packaging job reads on a tag.

Signing reads the key from `SDAUTOLOGIN_SIGNING_KEY` and from nothing else. No file in the working
tree is read, so being able to read a checkout is not enough to sign a release that every
installed copy accepts.

The signing step runs on every tag and stops the run when the secret does not hold the key
`publickey.go` carries, so a tag without a working key produces no release at all: one nobody
can check is worse than none.

The step can also be started by hand from the Actions page, which builds every package, signs
the checksum list and then checks the packages against it, and stops before the steps that
publish. A build made before a key was compiled in reports the newer version and installs
nothing.

The same key signs every release. `keygen` refuses to run when a key is already there, and `sign`
refuses a key that is not the one `publickey.go` carries, so a release cannot go out signed with a
key nothing accepts.

#### Who may create a tag

The workflow decides **which refs** sign; it cannot decide **who** may create one. A `v*` tag
pushed by anybody with write access to this repository is signed with the repository key, and
every installed copy accepts what comes out.

The job narrows this: **the signing step runs only for a tag that names the commit `main` is at** —
not merely a commit `main` contains.

That distinction is the whole point: every commit in the history is "on `main`", so a tag on an
older one would rebuild the sources from before a fix, sign them with the key every installed
copy trusts, and give them the version the tag spells. Nothing on the machine that updates
could tell, because it has never seen that version.

The rule is `tools/build/tagcheck.go` (`taggate`), it compares the two commit ids as written, and a
tag on a side branch or on a commit `main` has moved past stops the run before the key is read.

It does not close the gap — anyone who can push to `main` can also tag its tip. That half is a
repository setting and not a file in this tree.

In Gitea, under the repository's settings, protect `v*` tags and allow creating them to the
maintainers only (the page is called Tags; some versions say Protected tags), and protect
`main` itself under Branches so that "the tip of `main`" means something. Without the two rules the
key is exactly as safe as the weakest account that can push.

A published release is **not** re-cut.

The publish step writes the release's body from `CHANGELOG.md`, then walks the files the signed
list names: for a name the release already
carries it downloads that attachment, compares the digest with what this run built, and **stops
the run on a difference** instead of replacing it; for a name it does not carry it uploads.

A tag pushed again on the same commit therefore ends with the same bytes in place, and a
version that is already out cannot be swapped for an older tree under the same number.

Signing is the last step that touches `dist/packages`, and `verify` runs after it: `sign` writes
`SHA256SUMS` itself, so the signature covers the packages really in the directory, and nothing may
be packed between the two.

A list written again after it was signed does not keep the signature — it is removed rather
than shipped next to a file it does not sign — and `verify` fails when it finds a pair that does
not match.

The order is the point: `verify` compares the signature with the list beside it on the disk, so it
checks something only when a signature is there. Run before the signing step it found no
signature at all and passed, which is why it now runs after it, and why a list that carries no
signature is a failure rather than a note.

To rotate, move the old `signing.key` out of the way, make a new pair, commit the new public half
and put the new private half into the secret. Releases signed with the old key are then
refused by the new build, and the refusal names both key ids. A copy that still carries the
old key refuses the new releases, so those machines need one update by hand.

`go run ./tools/build verify` reads every package back with the tool that installs it (`dpkg-deb` for
the deb and the ipk, `rpm -K` and `rpm -qpl` for the rpm, `bsdtar` and the listing inside the package
for the Arch one), compares the Windows archives with the builds they were made from, and
checks that the Scoop and winget manifests carry the digest of the archive that is there.

It packs everything a second time and fails if a single byte came out differently. The tools
of the formats have to be installed, so it runs on Linux: a missing one is named, and a run
that could not check a single package fails.

All of it runs when a tag is pushed, in [.gitea/workflows/ci.yml](.gitea/workflows/ci.yml), and
**the release waits for the tests**: the package job (`needs: [test, test-windows-wine]`) is not scheduled
until those two have passed, so a tag on a tree whose tests are red is never packed, signed or
published.

The package job installs the build dependencies the two window builds need - a C++ compiler, the
GTK 3 and WebKitGTK 4.1 development files, and the mingw cross compiler - on every run, and it
does not cache them: the actions cache is a JavaScript action and the golang image this job runs
in carries no node, while the runner's own cache is a setting on its host rather than anything in
this tree. What was checked, and the key a cache would have to use if the runner ever gains one,
is written down at that step in the workflow - so the cost is understood rather than forgotten.

The test job is the same gate `go run ./tools/build test-long` runs - the quiet gate
`go run ./tools/build test` plus the tests it leaves out, so that a change to the check loop does
not wait thirty seconds to be told anything:

- `gofmt`;
- `go vet` on this machine and on each of the fifteen published targets (which is how the sources
  and the test files of another architecture, the Windows ones included, are compiled);
- a build of every target;
- a build of `internal/config` and `internal/term` for `darwin/arm64` and `freebsd/amd64`;
- **the 386 tests actually run** (`./internal/platform`, as a 32-bit binary — reading the right field and
  the wrong one both compile, so this step has to execute);
- then `go test -race`;
- and then, once and outside `-short`, **the idle subscription measurement**: the netlink source is
  watched for two fifteen-second arms, one subscribed and one not, and the difference in processor time
  and the count of wake-ups that found nothing are what it is judged by. It is thirty seconds, the two
  runs above skip it with `-short`, and this is the gate that runs it — a run whose output does not
  carry its measurement fails, so it cannot be emptied out with the gate staying green.

The `taggate` step above runs before the signing key is in any environment. No other event starts
the run: a branch is checked in the checkout, with those same tasks, instead of on the runner.

Pushing a tag publishes the release: the same run creates it and attaches the packages,
`SHA256SUMS` and `SHA256SUMS.sig`. The version is read from that tag, so the packages are named after
it and the manifests agree with what is attached: the tag is `v` plus the version, `v1.3.0` for
`1.3.4`.

The two builds with a window of their own, `SDAutoLogin-app-linux-amd64` and
`SDAutoLogin-app-windows-amd64.exe`, are attached the same way and by the same list: `packages`
copies them beside the packages before the list is written (`tools/build/windowbuilds.go`), so
`SHA256SUMS` names twenty files - fifteen packages, the three `-app` ones, and those two - and
`sha256sum -c` beside the packages checks all of them. There is one list and one source of
names: a name the list does not carry is not attached, because a file nothing describes is a
file nobody can check.

The same version goes into the program itself, which reports it with the commit it was built
from, into the version resource of the Windows build and into the sources, where a tree
unpacked without checkout metadata falls back on it; a test holds them to the tag.

A name attached twice is something the run cannot decide by itself: it says so and names
[dedupe-release-assets.sh](.gitea/scripts/dedupe-release-assets.sh), which clears up a release
that was doubled before that, keeping the newest attachment of each name.

The release body is the section of `CHANGELOG.md` for that tag; the run reads it out of the file and
refuses to publish without it.

That section is what somebody deciding whether to upgrade reads, so it says what changed for
them and what they have to do about it. What the release changed about the project's own
machinery, how many tests there are or which documents were edited, is in the commit history
and needs no heading here.

The wiki is written from the repository at the same time: the readme, the changelog and this
guide are copied into it, and `docs/wiki/` holds the pages that are for the wiki alone.

## Debian, Fedora, RHEL, openSUSE and Arch

```sh
# Debian and Ubuntu  (use the names `go run ./tools/build version` gives this tree)
sudo apt install ./dist/packages/sdautologin_1.3.0-1_amd64.deb

# Fedora, RHEL, openSUSE
sudo rpm -i dist/packages/sdautologin-1.3.4-1.x86_64.rpm

# Arch
sudo pacman -U dist/packages/sdautologin-1.3.4-1-x86_64.pkg.tar.zst

# then, on any of them: the account is handed over in a file, not on the
# command line -- a secret in argv stands in the process list of every user for
# as long as the command runs and in the shell's history afterwards. The file is
# created 0600 and owned by sdautologin by this command; type the secret, then
# Ctrl-D. One `account:password` per line, or a single password for the first
# entry of the list.
sudo -u sdautologin sh -c 'umask 077; cat > /var/lib/sdautologin/password'
sudo -u sdautologin /usr/bin/SDAutoLogin --home=/var/lib/sdautologin \
     --username=s1234567 --password-file=/var/lib/sdautologin/password \
     --isp=@zgyd --save config --show
sudo systemctl restart sdautologin
```

The package creates the `sdautologin` user, enables the service and starts it. Without an account it
stops after a few tries, as the postinst says when it finds no `config.json` yet.

`/usr/share/doc/sdautologin/README.Debian` has the same steps on the machine. Removing the package
leaves the settings and the log where they are, and the account in the settings; purging it
does the same.

To look at what was installed: `rpm -K` checks the digests and `rpm -qi` the header, `rpm -e sdautologin`
removes it and leaves `/var/lib/sdautologin` alone; `pacman -Qi` and `pacman -Qkk` work on the Arch
package, the second one checking every file against the listing it carries.

## Windows

The archive holds the program, the readme and the licence, and nothing else. There is no
installer. Unpack it where it is to stay and start the program; it writes its settings next
to itself, so that folder has to be kept.

This archive is also the only release that can install an update for itself, with
`checkForUpdates` on. Whether it does is decided by who owns the file, not by the platform: a
copy that can write the folder it runs from, and that no package manager put there, replaces
itself.

A Scoop or winget install is recognised (an `install.json` beside the program, or a path under
`scoop/apps` or `windowsapps`) and left alone.

Everywhere else the program arrives in a package the package manager owns, so a check reports
the release and names that manager as the thing that installs it. The Linux service runs under
`ProtectSystem=strict` and cannot write the file it was started from.

`dist/packages/manifests/` holds what the package managers that can install such an archive want:
`scoop/sdautologin.json` and the three files of the winget manifest. Both name the archives of a
release as their download, at `<project address>/releases/download/v<version>/`.

Should releases move elsewhere, change `releaseURL` in `tools/build/pack_win.go` and both follow. The
winget command line checks them (`winget validate --manifest dist/packages/manifests/winget`); the
Scoop one declares the settings and the log as persistent; an update keeps the account.

## Signing the Windows binaries

Windows decides whether to start a program partly by who signed it: Windows 11 with Smart App
Control on refuses an executable it has not seen before, and a signed release is what it
accepts. `tools/build` signs the Windows builds when a certificate is configured, and does nothing
at all when one is not.

```sh
# the release, on the machine that holds the certificate
go run ./tools/build packages
go run ./tools/build verify
go run ./tools/build codesign    # one line and success without a certificate
go run ./tools/build sign
```

`codesign` signs every `dist/*.exe` and the three `dist/packages/*windows-*.zip`, packing each archive
again around the signed program and writing the Scoop and winget manifests and `SHA256SUMS` from
the archives it now has: a digest written from the build before the signature is a digest of
a file nobody downloads.

The order is not a preference. `codesign` runs **after** `verify`, because `verify` packs everything a
second time to see whether the release comes out the same, and a build packed again is the
build before the signature went on it.

It runs **before** `sign`, which puts this project's own signature on the checksum list, and anything
packed after that invalidates it.

A signed release is not byte-for-byte reproducible either, and cannot be: an Authenticode
signature carries a timestamp from a time server, a different countersignature every time. The
two signatures answer different questions — `SHA256SUMS.sig` says the release came from this
project, Authenticode says who made the executable — and Windows can only check the second.

Three settings, all in the environment, none of them in the repository:

| Variable | What it is |
| --- | --- |
| `SDAUTOLOGIN_SIGNING_CERT` | the `.pfx` to sign with. Unset: nothing is signed and the build is not failed |
| `SDAUTOLOGIN_SIGNING_CERT_PASSWORD` | its password. It is passed to signtool and printed as `***` |
| `SDAUTOLOGIN_SIGNING_TIMESTAMP` | the RFC 3161 time server, `http://timestamp.digicert.com` unless set |

A certificate path that names no file, and a certificate with no `signtool` to use it, both fail with
the path they need: signing nothing while a certificate is configured is the one outcome that
looks like success and is not.

### The certificate

Nothing in this tree makes one. A code-signing certificate is issued by a certificate authority
and sold by the year, in two kinds:

- **OV (organization validated)** is the cheaper. The authority checks who is buying it and hands
  over a `.pfx` with a password, which is the shape this task reads. SmartScreen builds reputation
  for a file hash from downloads, so the first releases can still be warned about.
- **EV (extended validation)** costs more and takes longer: the legal entity is verified, and the
  private key is generated on a hardware token or in a cloud HSM and cannot be exported.
  SmartScreen trusts it at once.

  There is no `.pfx`, so this task cannot sign with one: the certificate is picked out of the
  store by thumbprint instead, the way the third command below does it.

Both expire. The timestamp is what keeps a signed build good afterwards: a signature made
without one stops being accepted the day the certificate does.

### Where `signtool` comes from

`signtool.exe` is part of the Windows SDK - the "Signing Tools for Desktop Apps" component, or the SDK
build tools. It installs under a directory named after the SDK version, which is why it is
looked up on the `PATH` rather than spelled out:

```
C:\Program Files (x86)\Windows Kits\10\bin\<sdk version>\x64\signtool.exe
```

### The commands by hand

```sh
# sign one executable: /fd is the digest of the file, /td of the timestamp
signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 \
    /f release.pfx /p <password> SDAutoLogin-windows-amd64.exe

# read the signature back; /pa is the policy Windows itself checks by
signtool verify /pa /v SDAutoLogin-windows-amd64.exe

# a certificate that cannot be exported is chosen from the store by thumbprint
signtool sign /sha1 <certificate thumbprint> /fd sha256 \
    /tr http://timestamp.digicert.com /td sha256 SDAutoLogin-windows-amd64.exe
```

Sectigo and GlobalSign run RFC 3161 servers of their own; any of them works, and
`SDAUTOLOGIN_SIGNING_TIMESTAMP` names it.

### Smart App Control and Authenticode are two different things

The signature this project makes over `SHA256SUMS` is ed25519, and nothing but the program reads it:
it is what makes the update check refuse a release from anyone else. Windows knows nothing
about it.

Authenticode is a second signature, in the executable's own header, made with a certificate
that chains to a public authority, and it is the one Windows reads before it starts the file.

Smart App Control is a policy on the machine, and a third thing. It judges a file by its
signature *and* by its reputation, so an unsigned build can be refused although `SHA256SUMS.sig`
checks out; a signed build can still be refused where the policy is set to block; and turning
Smart App Control off is the operator's choice for one machine, not a substitute for signing
the release.

## systemd

Two ready-made units are in [packaging/systemd](packaging/systemd), one for a system service and
one for `systemctl --user`; the user unit opens with its own installation steps. The packages
install the system one, and these are the steps it performs:

```sh
# Build the binary from this checkout first. dist/ is an output directory, not a
# download: a file already sitting in it came from whichever commit was built
# last, and installing it installs that commit's behaviour rather than this one's.
go run ./tools/build build
install -m 0755 dist/SDAutoLogin-linux-amd64 /usr/bin/SDAutoLogin
useradd --system --create-home --home-dir /var/lib/sdautologin \
        --shell /usr/sbin/nologin sdautologin
install -D -m 0644 packaging/systemd/system/sdautologin.service \
        /usr/lib/systemd/system/sdautologin.service
# The first account is handed over in a file, not on the command line: a secret in
# argv stands in the process list of every user for as long as the command runs and
# in the shell's history afterwards, which is what the user unit in
# packaging/systemd says as well. With --password-file the secret stays in that
# file and never reaches config.json.
install -m 0600 -o sdautologin -g sdautologin /dev/null /var/lib/sdautologin/password
printf '%s\n' 'SECRET' > /var/lib/sdautologin/password
sudo -u sdautologin /usr/bin/SDAutoLogin --home=/var/lib/sdautologin \
     --username=s1234567 --password-file=/var/lib/sdautologin/password \
     --isp=@zgyd --save config --show
systemctl daemon-reload
systemctl enable --now sdautologin
systemctl reload sdautologin
journalctl -u sdautologin -f
```

The unit carries `ExecReload=/bin/kill -HUP $MAINPID`. `run` answers `SIGHUP` by re-reading `config.json` and
restarting the check loop, so `systemctl reload sdautologin` applies an edited file without stopping
the program. `SIGINT` and `SIGTERM` still quit.

### Changing a setting on a running service

`--save` writes the file and nothing else: the running copy keeps the configuration it loaded. A
machine with no tray and no settings page - the usual service deployment - changes a setting
in three steps:

1. Change it. Either edit `config.json`, or let the program write it, with the same `--home` the unit
   uses:

   ```sh
   sudo -u sdautologin /usr/bin/SDAutoLogin --home=/var/lib/sdautologin \
        --set-isp=s1234567:@zgyd --save
   ```

2. Reload the service: `systemctl reload sdautologin` (the unit's `ExecReload` sends `SIGHUP`;
  `kill -HUP <pid>` does the same thing). `run` re-reads `config.json`, restarts the check loop and runs a round
   at once.

3. Check that it took: `journalctl -u sdautologin | tail` shows `config reloaded: ...` with the new values,
   and `status` reports the state that follows.

The same three steps are the way back from a session that is up on another service type: put
the preferred type first for that entry (`--set-isp`, or edit the entry's `isps`), reload, and the next
round signs in again as it - the attempts are bounded by `preferredMoveLimit`, and the program
does not sign the session out first.

A machine that does have a settings page (`--settings`) writes and applies a save at once, so it does
not need the reload.

The unit keeps the settings and the log in `/var/lib/sdautologin` and confines the process to the
network it needs. To configure that machine from a browser, add `--settings=127.0.0.1:8088` to
`ExecStart` and forward the port over SSH: `ssh -L 8088:127.0.0.1:8088 the-server`.

Then open the address printed on the console when the page starts (`journalctl -u sdautologin` shows
it, since that is where the service's console output goes); the bare port is refused, and the
newest line is the one that works. That address never reaches `logs/app.log`, for the reason
[The log](#the-log) gives.

A unit can hand the password over, so that it stays out of `config.json`:

```ini
LoadCredential=password:/etc/sdautologin/password
```

The file it names holds one `account:password` per line, for a login list with more than one entry,
or a single password for the first entry of the list.

`/etc/sdautologin/password` is the path to recommend for a service: the one place a service password
lives, and not the file anyone copies around. Set up as a systemd credential it never lands in
a persistent file the program reads; the source file persists, and systemd copies it into a
private tmpfs at each start.

## Container

The [Dockerfile](Dockerfile) builds the same static binary and puts it in an image that runs as
an unprivileged user, with `/data` for the settings and the log:

```sh
docker build -t sdautologin .
docker run -d --name sdautologin --restart unless-stopped \
    -e TZ=Asia/Shanghai -v sdautologin:/data sdautologin
docker exec sdautologin SDAutoLogin --home=/data status --json
```

The account is written down the same way, with a one-off run - from a file, not on the command
line, for the reason `packaging/systemd` gives: a secret in argv is in the
process list while the command runs and in the shell's history after:

```sh
# type the secret, then Ctrl-D; nothing of it reaches the shell history
docker run --rm -i -v sdautologin:/data sdautologin sh -c 'umask 077; cat > /data/password'
docker run --rm -v sdautologin:/data sdautologin \
    --username=s1234567 --password-file=/data/password --isp=@zgyd \
    --save config --show
```

`--password-file` writes the path into `config.json` and does not put the secret in it; the file lives
in the same volume, so the service reads it on every start. `--home=/data` is part of the entry
point, so a one-off command such as `status` reads the same settings as the service.

**What the health check means.** The image's `HEALTHCHECK` runs `status` and treats exit code `7` - this
machine is away from the campus network - as healthy; `1` (the portal could not be asked, or
said nothing usable) and `3` (the portal says this client is not signed in) are unhealthy.

That makes the image a good fit for a machine that stays on the campus network: there `status` is
`0` while the session is up, and `3` or `1` means something is wrong.

Away from the campus network the container is designed to be idle, so if the machine travels,
name the campus ranges in `campusCIDRs` - without them a portal that does not answer is `unknown` (exit
`1`) and the container will be marked unhealthy for as long as it is away.

The health check waits up to `httpTimeoutSeconds` for `status`, so keep that setting below the
check's own 15 s timeout.

## OpenWrt

The two MIPS builds are packaged, one per byte order:

| Package | For |
| --- | --- |
| `sdautologin_<version>-1_mips_24kc.ipk` | big endian boards, such as the Atheros ones (ath79) |
| `sdautologin_<version>-1_mipsel_24kc.ipk` | little endian boards, such as the MediaTek ones (ramips, mt76x8) |

The package installs a procd init script at `/etc/init.d/sdautologin` and a UCI configuration at
`/etc/config/sdautologin`.

The program is installed compressed as `/usr/lib/sdautologin/SDAutoLogin.gz`, and `/usr/bin/SDAutoLogin`
is a short script that unpacks it into `/tmp` on the first start and runs it from there: about
2.9 MiB of flash instead of 8.50, and the same amount of memory while it runs.

The copy in `/tmp` is unpacked once per boot and once per upgrade, and the name it is unpacked
to carries the version.

```sh
go run ./tools/build openwrt
scp dist/packages/sdautologin_*_mipsel_24kc.ipk root@router:/tmp/
ssh root@router opkg install /tmp/sdautologin_*_mipsel_24kc.ipk
```

Installing enables the service, so it comes up with the router from then on. Give it the
account:

```sh
uci set sdautologin.main.username=s1234567
uci set sdautologin.main.password=SECRET
uci set sdautologin.main.isp=@zgyd
uci commit sdautologin
/etc/init.d/sdautologin restart
```

`password` puts the secret in the process list of every user on the router. `password_file` names a file
to read it from instead:

```sh
printf '%s\n' SECRET > /etc/sdautologin/password
chmod 600 /etc/sdautologin/password
uci set sdautologin.main.password_file=/etc/sdautologin/password
uci commit sdautologin
/etc/init.d/sdautologin restart
```

The package does not create the file. It holds one `account:password` per line, or a single password
for the first entry, and is `0600`. The init script passes it on as `--password-file`, and `password` as
`--password` only when no file is set, so a configuration that sets only `password` keeps working.
`/etc/config/sdautologin` is installed `0600`.

An option left empty is not passed on, and then `config.json` decides, which the settings page
writes. That page can be turned on for a router with no display, and reached from the network
it serves:

```sh
uci set sdautologin.main.settings=0.0.0.0:8088
uci commit sdautologin
/etc/init.d/sdautologin restart
```

Then open the address `logread -e SDAutoLogin` prints, with `127.0.0.1` in it replaced by the address the
router answers on, since the page is served from every interface but the log names the loopback
one. The port alone is refused, and the newest of those lines is the one that works.

With an address that is not loopback the token is the only protection; keep it on a trusted
network or reach it over a tunnel.

`/etc/config/sdautologin` is declared as a configuration file, so an upgrade keeps the account in it,
and `config.json` lives in `/etc/sdautologin`, on the overlay, where it survives a reboot and an upgrade.

The log file is off by default. The program writes the same lines to the console, procd hands
them to `logd`, and `logread -e SDAutoLogin` reads them back out of memory. Turn it on at the cost of up
to eight megabytes of flash once the log has grown to its limit:

```sh
uci set sdautologin.main.log_file=1
uci commit sdautologin
/etc/init.d/sdautologin restart
```

The per-check detail is **off** by default here, which is what a router wants: `quiet` ships as `1` in the
UCI file, and the init script passes `--quiet` unless that option is `0`, so a check writes only the line
that reports a change of state. (`verboseLog` ships on; this init script is what turns it off.)

Turn it back on while working out why a sign-in fails: set `quiet` to `0`, and the script stops passing
`--quiet` - `quiet` is the UCI name of the program's own `--quiet`, which sets `verboseLog` to false.

```sh
uci set sdautologin.main.quiet=0
uci commit sdautologin
/etc/init.d/sdautologin restart
```

### Building it into an image

A router can also carry the program from the start. `packaging/openwrt/Makefile` is an OpenWrt package
for that, and the Go build system it needs comes from the packages feed:

```sh
cd $OPENWRT
./scripts/feeds update packages
./scripts/feeds install golang
mkdir -p package/sdautologin
cp -r /path/to/SDAutoLogin/packaging/openwrt/. package/sdautologin/
make menuconfig          # Network -> sdautologin
```

It installs the program uncompressed: a squashfs compresses what it holds, better than gzip
does (about 2.1 MiB against 2.9 for this program). The init script and the UCI configuration
are the same two files the package above installs.

## What `dist/` holds, and what a release needs

`dist/` is a build output directory, not a release. In the tree this branch was cut from it held **two
different builds** plus two files that belong to nobody's release, which is worth knowing before
anything is uploaded:

- the fifteen executables were built from the branch's own commit and say so
  (`1.3.4-alpha.2+23fb901`);
- `dist/packages/` held the six formats built from the `v1.3.0-alpha.2` tag commit (`4148562`, 14 October) -
  the packages were not rebuilt when the executables were, so the directory mixes two trees;
- there was **no** `dist/packages/SHA256SUMS.sig`. `verify` refuses that directory: *"… is not there: the
  packages are not signed, and nothing unsigned is published (run sign)"*. `SHA256SUMS` itself matched
  the packages beside it, so the fault is the missing signature and the mixed build, not a bad
  digest;
- `dist/config.json` and `dist/logs/` are the settings and the log of a run started from that directory.
  They are not part of anything published. The log there holds two settings-page tokens printed
  by the `1.3.4-alpha.2+4148562` build - the same one the packages came from, and from *before* the token
  was kept out of the log. Those runs have ended: the tokens are dead and the account list in
  that `config.json` is empty.

  A directory copied wholesale still carries them along.

So: do not upload `dist/` as it stands, and do not install a program out of it either - the file
sitting there came from whichever commit was built last.

A release is seven steps, in this order:

1. **Write the section for the version into `CHANGELOG.md`** - a heading of the form
   `## v<version> - <date>`, the way the file spells `## v1.3.0 - 2026-11-02` today: `v` plus the version,
   then the day. A `## Unreleased` is not enough, because the release body is read out of that file
   and the run refuses to publish a tag it finds no section for.

2. **Build the two window builds, then rebuild every package.** The builds come first because
   `packages` stages them beside the packages and refuses to pack without them:
   `go run ./tools/build app` and `go run ./tools/build app-windows`. Then
   `go run ./tools/build packages`. Empty `dist/packages/` first: a copy of the previous
   version left there makes `verify` refuse the directory, since a release carries one package
   per format and architecture.

3. **Check the directory back**: `go run ./tools/build verify`. It needs `dpkg-deb`, `rpm` and `bsdtar`; on a
   machine missing one it says which, and a run that could not check a single package fails.
   This is before the two signing steps and not after them: `verify` packs everything a second
   time, which builds the programs again, so anything signed before it is signed away.

4. **Sign the Windows binaries**, if a certificate is configured:
   `go run ./tools/build codesign`. Without one it prints `codesign skipped: no certificate configured` and
   exits successfully, which is what the workflow on a tag does. With one it also writes the
   manifests and `SHA256SUMS` again, since the archives it repacks are not the archives the digests
   described; see [Signing the Windows binaries](#signing-the-windows-binaries).

5. **Sign the list**, with the key this build carries:
   `SDAUTOLOGIN_SIGNING_KEY=$(cat ~/.config/sdautologin/signing.key) go run ./tools/build sign`.
   It writes `SHA256SUMS` again before signing it, and writes `SHA256SUMS.sig` beside it. It refuses a key
   that is not the one `internal/update/publickey.go` carries. It goes last of all of them: a list written
   again after it has lost the signature, and a release carries the two together or neither.

6. **Take the runtime files out**: `dist/config.json` and `dist/logs/` are not release material.

7. **Tag a commit that is the tip of `main`** (the `taggate` rule), and set up the two repository rules
   above. Then push the tag; the workflow packs, signs, verifies and publishes on its own. That
   run holds no certificate and does not sign the Windows builds: it keeps the order pack, sign,
   verify, and nothing there needs `codesign`.
   **Push nothing to `main` between the tag and the published release.** A commit landing after
   the tag moves the tip, and `taggate` then refuses the run - which is how one release candidate
   burned a full run and failed at its first step.

## Known limitation: the access list on macOS and the BSDs

`internal/config` and `internal/term` compile on macOS and the BSDs, and the build gate now proves it (both
are compiled for `darwin/arm64` and `freebsd/amd64` on every run of `go run ./tools/build test`).

What `internal/config` cannot do there is **read the access control list**: the vendored `golang.org/x/sys`
carries only its `windows` sub-package, and the ACL query the Linux build uses (`getxattr` with
`system.posix_acl_access`) has no equivalent in the standard library on those systems.

Those builds therefore take the conservative branch and report the access-list state as
**unknown**.

What that means in practice, on macOS and the BSDs only:

- the file is written `0600`, and a file that others can read is tightened when it is looked at; a
  file whose owner is not this user is still refused, and a directory another user may write in
  is still reported - that part is unchanged and is checked;
- **but an access list that grants somebody else access on top of those modes cannot be read**, so
  the program does not claim the directory is private. The line it writes says exactly that:
  *"… could not be asked whether it carries an access list of its own, so who can read it cannot
  be confirmed from here"*. It is a warning in the log, and on the terminal when the run is a
  `--save` on the command line; it is not on the settings page.
- "the mode is `0700`" is not the same statement as "the directory is private": on these systems an
  access list can widen what the mode bits say, and this build cannot see it. The directory mode
  is applied **when the directory is created**, not on every start; the file is tightened on every
  start.

**This is expected on these systems, and it is not a report of a fault.** No build of this program
can read those lists, so every start on macOS and the BSDs writes that line: it is the check
saying what it could not confirm, not a finding. A machine only its owner uses needs nothing
done about it.

The file to look at is the one the line names, and looking takes one command per family: `ls -le` on
macOS prints the access list entries beside the mode (a plain `ls -l` marks a file that has one with a
`+` after its mode, and `-e` is what prints them), `getfacl` on the BSDs prints the same list.

An entry there that lets another account read the file is the one to take off: `chmod -N` removes the
whole list on macOS, `setfacl -b` on the BSDs.

The file that matters is `config.json`, whose passwords are stored in clear text. What the mode
bits say is still checked and tightened on every start, so the one question the line leaves
open is the one the mode bits cannot answer.

Closing it properly is one of two changes, both of which need a dependency or new code rather
than a documentation fix: vendor `golang.org/x/sys/unix` (which has `Getxattr` on darwin and the BSDs) and
use it for the ACL query, or write the per-family `syscall` call directly (`getxattr` on darwin,
`extattr_get_link` or the `acl` syscalls on the BSDs).

Until one of them lands, treat a copy on those systems as "permissions tightened, extra ACLs not
verified".
