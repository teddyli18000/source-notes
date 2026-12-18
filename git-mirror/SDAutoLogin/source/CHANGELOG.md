# Changelog

**English** | [简体中文](CHANGELOG.zh-CN.md)

Three conventions for this file:

- One or two sentences per entry: what changed, and why it matters. Version numbers,
  dates, setting names and migration steps are never shortened away.
- A version is `MAJOR.MINOR.PATCH` plus an optional pre-release label (`-alpha.N`,
  `-beta.N`, `-rc.N`); a section heading is the version and the release date.
- A labelled version is a candidate: the `stable` channel passes over it, so it is
  opted into with `checkForUpdates` and `updateChannel: prerelease`. Only an
  unlabelled version reaches every reader.

## v1.3.4 - 2026-11-09

### Fixed

- The two window builds shipped in 1.3.3 sat beside the packages and outside
  \`SHA256SUMS\`, so a machine that downloaded one had nothing to check it against.
  They are staged into \`dist/packages\` before the list is written, so the list, its
  signature, \`verify\` and \`sha256sum -c\` all cover the same seventeen files. The
  fifteen packages are unchanged.
- The sign step printed the checksum list's length beside the signature's name: a
  98 byte signature was reported as 1680 bytes, which is the shape a truncated
  signature would also have taken.

## v1.3.3 - 2026-11-09

### Added

- Two builds that draw the settings page in a window of their own, so a machine
  without a browser of the Chromium family can still open it:
  \`SDAutoLogin-app-linux-amd64\` (WebKitGTK 4.1) and
  \`SDAutoLogin-app-windows-amd64.exe\` (WebView2). They sit beside the fifteen
  packages, which are unchanged, and they are not covered by \`SHA256SUMS\`.
- Clicking the tray icon opens that window when the build has it and the machine can
  draw it; otherwise the browser is used as before, with a line in the log saying
  which of the two facts was missing.

### Fixed

- Two patches in \`vendor/\`, both documented in \`vendor/PATCHES.md\`: the vendored web
  view asked for \`webkit2gtk-4.0\` (no distribution from Ubuntu 24.04 on ships it) and
  for \`EventToken.h\` (mingw-w64 installs it in lower case). Either one alone made the
  window build impossible on a case-sensitive host without touching any Go file.

## v1.3.2 - 2026-11-09

### Changed

- The mark is a carrot in a round seal with two arcs of signal, instead of a padlock:
  the seal is the shape the tray, the window and Explorer have shown, and the carrot is
  what this repository is called. The tray icon, the settings page and the Windows
  resource all come from the same drawing code, so they changed together.

### Fixed

- The icon's edges carried coloured fringes: the downscaler stored un-premultiplied
  colour, so a rim pixel at alpha 15 decoded as rgb(187,34,204). Long arcs were also
  drawn as dots above 128 px, because the arc stepped a fixed half degree.

## v1.3.1 - 2026-11-09

### Fixed

- A copy started against one settings directory refused to start a copy against
  another: the single-instance names were the same everywhere. Each directory now has
  its own, and a refused start names the copy that holds it - its pid and directory on
  Unix; on Windows the directory and the tray, because a named mutex cannot be asked
  who holds it.
- The settings page asked for the status every five seconds with no deadline and no
  guard against a request still in flight, so a stalled service collected them. It now
  aborts at ten seconds and waits for the answer before asking again.
- That page also stops asking while the tab is hidden, asks once when it comes back,
  and cleans the token out of the address once the cookie is set.

### Changed

- The quiet gate takes 27 seconds instead of 79: the thirty-second measurement runs
  once, in a target of its own, and the workflow runs that target.

## v1.3.0 - 2026-11-06

The first stable release of this line. The candidates that led to it are listed below
with every change they carry; this section is what a reader on 1.2.0 needs to know.

### Upgrading

- No setting is renamed and no file moves: a `config.json` written for 1.2.0 or for
  any 1.3.0 candidate is read as it stands.
- The settings page is one column of grouped cards. Every control it had is still
  there, and every element the program answers to kept its name.

### Added

- The settings page says what it read and what it is waiting for, in the reader's
  language, and announces a change to a screen reader.
- A machine away from the campus network waits longer between cheap checks, capped
  and bounded, and the page shows which of the two numbers is in force.
- `status` reports the campus judgement and exits 7 when the machine is off it.

### Fixed

- A password given on the command line is for that run only, including when the
  language is changed from the page.
- A field the page can judge says so when it loses focus; Save says what is wrong
  rather than failing on the server.
- Tabbing to a control near the bottom of the window no longer hides it behind the
  save bar, and a held Enter no longer answers the confirmation it just opened.

## v1.3.0-rc.6 - 2026-11-04

### Fixed

- A reader without a mouse could not use parts of the settings page: fourteen
  controls had a visible label and no accessible name, the status line changed
  without being announced, cancelling a confirmation left the focus on the document,
  and an answer still in flight after the program quit threw when it arrived.
- A held Enter could answer the confirmation it had just opened, quitting the
  program on one press.
- The line the page shows while the first check runs was an English sentence on a
  Chinese page, and would have been read aloud that way.
- The idle-subscription guard compared processor time against an absolute budget, so
  it failed on a busy machine and passed a regression that a count of wake-ups
  catches. It now measures both arms in one run and counts wake-ups as well.

## v1.3.0-rc.5 - 2026-11-04

### Upgrading

- No setting is renamed and no file moves: a `config.json` written for any 1.3.0
  candidate is read as it stands.

### Changed

- The settings page is one column of grouped cards. The full width notice is gone
  (it repeated the status pill) and the long reasoning folds under the field it
  explains.
- A field the page can judge says so when it loses focus, and Save says what is
  wrong instead of failing on the server.
- The exit lives in About, where a page with nothing to save can still reach it.

### Fixed

- Tabbing to a control within 57px of the window bottom hid it behind the save bar.
  The scrolling box reserves the bar and the tab strip, so the focus scrolls clear.

## v1.3.0-rc.4 - 2026-11-04

### Upgrading

- No setting is renamed and no file moves: a `config.json` written for `1.3.0-rc.3`
  is read as it stands.

### Fixed

- The interface language could not be changed on a first run: an empty account list
  failed the whole save. It now saves on its own, from the file. The release was cut
  again because the first cut wrote a command-line password into `config.json`.
- A field the page can judge says so where it is, and Save says what is wrong. Three
  readings a first round has not filled yet are no longer drawn as dashes.
- Six or seven lines of explanation under each numeric field are one line, with the
  rest behind "why".
- The usage block said the settings address was in the log. It is printed to the
  console on purpose, since a one-time token in a file stays on disk.

## v1.3.0-rc.3 - 2026-11-03

### Upgrading

- No setting is renamed and no file moves: a `config.json` written for `1.3.0-rc.2`
  is read as it stands.
- Nothing the program does changed in this candidate, only the checking around it:
  this is the release `1.3.0-rc.2` would have been.

### Fixed

- The Windows tests had never run: their job spent its whole budget installing Wine,
  and once repaired a test read a source file beside it while the runner started
  every package from one directory. Both are fixed and the suite passes under Wine.
- Ten tests about the away half read this machine's own interfaces, so what they
  asserted depended on the host; they answer both questions themselves now. Two
  suite assumptions go too: an uid of -1 neighbours root on Windows, and a file
  still open cannot be removed there.

## v1.3.0-rc.2 - 2026-11-03

### Upgrading

- No setting is renamed and no file moves: a `config.json` written for `1.3.0-rc.1`
  is read as it stands.
- Nothing sent to the portal changed, and neither did the update chain.

### Fixed

- The one test that connects as another user is skipped when the suite runs as root:
  a root process connects as root, so the refused connection it wants cannot be
  made. The decision itself is covered by a test that needs no socket.

## v1.3.0-rc.1 - 2026-11-02

### Upgrading

- This is a pre-release, so the `stable` channel passes over it. Turn on
  `checkForUpdates` and set `updateChannel` to `prerelease`, or install it by hand.
- No setting is renamed and no file moves: a `config.json` written for
  `1.3.0-beta.2` is read as it stands.
- Nothing sent to the portal changed: an address written over http is still spoken
  to over http, request for request.

### The host the portal is on, over https

- The portal is spoken to over http and the password goes into the login request's
  query, where logs and hops may keep it - the portal's protocol, which this program
  does not get to change. What it can do is say when there is a way out: a run asks
  once at the start whether that address also answers https - one `HEAD` to its
  root, on its own host and port, two seconds for the whole question - and a
  certificate this machine trusts draws a warning naming the addresses still on http
  and what changing them buys and needs confirmed first.
- It asks only when the answer could change something: two addresses already on
  https, no scheme or another scheme, no host, a port that is not a number, and a
  one-off sign-in test all ask nothing. The question runs off the start, so nobody
  waits for it.
- When the login is already https, the page is what is asked about and what the
  warning is about: the password is out of the clear.
- Every other answer is silence, not a log line: no route, no server, two seconds
  without a reply and an untrusted certificate all read as "not shown to answer
  https". A self-signed portal is one of them deliberately, since a browser refuses
  that certificate too.
- Nothing is switched, written or remembered: the configured scheme holds for the
  whole run and `config.json` is untouched. Changing the two addresses is the
  reader's decision, taken in the settings after the login is confirmed over https.
- The address asked about keeps its own host and port: `:80` is https's default port,
  a redirect is an answer that is not followed, and an untrusted certificate is
  never waved through.

### Security

- The account and the password still travel in the query of an http request on the
  campus network. This release does not change that; it changes who can find out it
  need not stay that way. The question carries neither - one `HEAD` to the root, no
  path, no query, no credentials - and is judged against the authorities this
  machine already trusts, never with verification turned off.
- The warning names `portalBaseUrl` and, while the login is also http, `eportalUrl`,
  and says to change them only after the login is confirmed over https. Doing nothing
  keeps the behaviour of `1.3.0-beta.2` exactly.

## v1.3.0-beta.2 - 2026-11-02

### Upgrading

- This is a pre-release, so the `stable` channel passes over it. Turn on
  `checkForUpdates` and set `updateChannel` to `prerelease`, or install it by hand.
- `v1.3.0-beta.1` was cut and never published, so there is nothing to upgrade from:
  this release is that tree with the fix below, and the version the program reports
  tells the two apart.
- No setting is renamed and no file moves: a `config.json` written for
  `1.3.0-beta.1` is read as it stands.

### Fixed

- A portal refusing a round with `503` and `Retry-After` was asked again after the
  ordinary backoff, a second later. The client keeps the header now, in both shapes -
  seconds, or a date read against this machine's clock with no wait once it has
  passed - and the check after a refused round waits at least what the portal asked.
  (Away from campus that check does not ask the portal.) The ask is a floor, not a
  target: a wait already doubled past it stays, an unreadable header is no wait, and
  it is held to `maxBackoff` - five minutes, or the check interval when the reader
  set that longer. The log says which, with the ceiling when the wait was capped:
  `the portal asked for 2m0s before the next request`.

### Security

- The update chain did not change, and the reason belongs here: the version a release
  carries is already covered by the signature. `SHA256SUMS` names every file it lists,
  each name ends in the version, and the signature covers the list - so a release
  labelled with another version than its list spells, a list written again after
  signing, a list signed with another key and an archive swapped under a valid
  signature are each refused, both spellings named. What the signature cannot cover
  is a copy's report of the version it runs: a compiled-in number a replaced copy can
  raise, which only refuses a real update. It cannot get a release accepted,
  installed or published under a version of its choosing, since all three are read
  out of the signed list. Removing it needs a trust anchor outside this repository.

## v1.3.0-beta.1 - 2026-11-02

### Upgrading

- This is a pre-release, so the `stable` channel passes over it. Turn on
  `checkForUpdates` and set `updateChannel` to `prerelease`, or install it by hand.
- `v1.3.0-alpha.2` is the release at commit `4148562`, before the work in this
  branch; that work is this release, under a version of its own.

### Off the campus network

- Campus is decided before a round asks the portal anything: the portal page has to
  answer and, when `campusCIDRs` names ranges, one of this machine's own addresses
  has to be inside one. Off campus a round is one cheap look at the portal with a
  deadline of its own, with no login and no reading of the session list.
- The wait away starts at `checkIntervalSeconds`, doubles with every round in a row
  that found the machine away, and is capped by `offCampusCheckSeconds` (ten minutes
  by default), which is a real maximum: the wait taken is drawn between three
  quarters of that value and the value. A network change, a request from the reader
  and a stop all end it where it stands. The change is a notification on Linux
  (netlink), Windows (`NotifyIpInterfaceChange`) and macOS (a routing socket); without
  one, a periodic source only wakes the loop, so a machine that comes back is seen at
  the next scheduled look, within `offCampusCheckSeconds`.
- A session up on a service type other than the first of its entry is marked as
  fallen back, on every check rather than only on the round that signed it in. The
  page names the type it is on and the one it fell back from, with a button that asks
  the portal once more; the tray tooltip names the same two. Being away is a state of
  its own, `offCampus`.
- Moving an up session back onto the first service type submits a login against a
  working session, so refusals are counted: after `preferredMoveLimit` of them (three
  by default, `0` for no limit) the program stops asking, the line says how many
  there were and that automatic moves have stopped, and the button stays, since an
  attempt by hand is not one the configuration bounds. A portal that does not answer
  is not a refusal.
- The three settings have three surfaces: `campusCIDRs`, `offCampusCheckSeconds` and
  `preferredMoveLimit` in `config.json`, `--campus-cidr`, `--off-campus-interval` and
  `--preferred-move-limit` on the command line, and the same three on the settings
  page. The command line has 36 options now. A value that is not a range is refused
  where it is written, and a hand-edited file is reported row by row.

### What changes for an existing configuration

- `preferredMoveLimit` applies to a session that is already up: the program now asks
  that many times (**three** by default) and stops, instead of waiting out the hour
  and asking again while the session stayed up. `0` keeps the previous behaviour.
- Off campus the wait between rounds grows to `offCampusCheckSeconds` (**ten minutes**)
  instead of staying at `checkIntervalSeconds` (fifteen seconds), and a round there
  no longer submits a login or reads the session list.
- `campusCIDRs` is empty by default, which keeps the portal alone as the criterion.
  Naming ranges narrows it: an address outside all of them is away even where the
  portal answers.

### What this pass changed

- `status` answers the campus question: `--json` carries `campus` (`on`, `off`,
  `unknown`) and `status` exits `7` when the machine is away, on the test the
  check loop runs. `0`, `1` and `3` stay; with no `campusCIDRs`, a portal that
  does not answer is `unknown` and exit `1`, with a note on stderr.
- The container health check runs `status` and counts `7` as healthy, which suits a
  machine that stays on campus; one that travels needs `campusCIDRs`, or the
  container stays unhealthy while it is away.
- A network change no longer starts a round while the portal's failure backoff runs:
  it makes the cheap two-second look and submits no login. Changes within two seconds
  of the round just run are one burst. With no notification the periodic source only
  ticks and never starts a round.
- Campus ranges that would hide the machine leaving - `0.0.0.0/0`, one holding the
  loopback or a link-local address, or one broader than a campus that holds an address
  of this machine - warn when the file is read and on every save. Accepted, not
  refused, because a campus can really sit inside a wide range.
- Numbers the configuration rewrites are said out loud: the load reports them and a
  save warns with both values (the page and `--save`). The command line still refuses
  an out-of-range value with exit code 2.
- The page and the tray explain a state in words of their own: in Chinese the
  off-campus explanation is Chinese, the program's sentence folds under "details", a
  portal that answers while the address is outside the ranges is described that way
  instead of as "cannot reach the portal", and the tray sends one "fell back from X
  onto Y" notice.
- A failed reload is visible: the page names `config.json` and says to reload again,
  and the Unix tray raises a notification instead of writing a log line.
- The logs are tidier: "not on the campus network" once, a portal password redacted
  in a pre-check message, the gate naming the range it matched but not the machine's
  address, and a long range list shortened in the one-line configuration summary.

### What changes for a setup or a script written before this pass

- `offCampusCheckSeconds` is a hard maximum: the wait is drawn between three quarters
  of it and the whole of it, where up to a quarter was added on top. **No
  configuration change is needed**; a value chosen as a cap now behaves as one.
- `status` gains exit code `7` and the `campus` field. A script that treats any
  non-zero answer as a failure should accept `7` for an away machine - the container
  health check does. `7` and not `4`, because `4` is what `login` answers when the
  portal refused the credentials.
- A platform with no network notification is no longer checked on a period: it is
  seen at the next scheduled look, within `offCampusCheckSeconds`, later than the
  thirty-second wake-up.
- A network change while the portal's failure backoff runs no longer submits a login;
  a burst of interface events is one change.
- The container image's health check changes meaning: `7` is healthy, so a container
  that leaves campus stays healthy only with `campusCIDRs`. Without ranges it reports
  `unknown` and stays unhealthy, as before.

### What a fourth pass found

- The macOS and BSD builds did not compile: the check for an access list of its own
  in `config.json` used a Linux-only system call under a `!windows` build tag. The two
  are separate files now; Darwin and the BSDs compile and report the access-list
  state as **unknown** rather than as none, since a list they cannot read is not a
  list they do not have.
- The release did not wait for the tests: four independent jobs ran from one tag, so
  a tag on a red tree was packed, signed and published. The package job needs the
  test job and the wine job now, and the Windows job writes a line naming the tests
  that did not run instead of a silent skip.
- A `v*` tag on **any** commit `main` contained was enough to sign, and publishing
  replaced a same-named attachment: a tag on an older commit rebuilt the sources from
  before a fix and changed a release page that was already out. A tag must name the
  commit `main` is at now (`taggate`, before the key is read), and an existing
  attachment is compared by digest and **stops the run on a difference**. The CI
  container is pinned to `golang:1.26.9`; the digest is not, and the reason is in the
  workflow.
- `verify` held nothing against `SHA256SUMS`, so a release could carry a file no line
  named. The list is the release's definition in both directions now: every file is
  named by it, and every name is a file with that digest. Publishing uploads only the
  names the list holds.
- `verify` never looked inside a package. Each format spells the version twice - file
  name, which the list and the update check read, and metadata, which the package
  manager decides what is newer by - and nothing checked that they agree. The
  metadata is read with the format's own tool and held against the file name.
- The gate proved the tag could be *built*, not *developed*: `go build` skips test
  files and `gofmt` was the workflow's business. `go run ./tools/build test` now
  formats, vets the host, vets every target in `targets()` (compiling that target's
  tests), builds every target, and compiles `internal/config` for `darwin/arm64` and
  `freebsd/amd64`.
- Two matrix facts are pinned by tests now: it is the fifteen targets a reviewer
  looked at, and the tag the six `-notray` builds use is the one the tray sources
  select on - a typo there used to bring out "no tray" files with a tray in them.
- A stop during a login could still end with two logins: the wait gave up after 30 s
  and the request arrived anyway, which takes `httpTimeoutSeconds` above 30 (900 is
  allowed) to reach, but there it is a second login for the same account after a
  restart. The client carries a context for the run and cancels it on stop, before
  waiting, so the request is withdrawn.
- A portal answering "this IP is already online" was reported as a failure with the
  session up. A second status read follows that answer now: online is reported as
  online.
- An authentication reply with no `ret_code` was read as a portal fault, so the entry
  never cooled down and the rest of the list was not tried. It is classified on what
  the reply said: a rejection of that account moves to the next entry, and only an
  unusable reply is a portal fault. A login with no client address is still refused
  on the automatic path and still possible from the settings page, and a test holds
  that.
- The two generation guards had no test that could fail: deleting either left the
  suite green. Each has one now, and the one before the login shows a real
  difference.
- Four actions on the settings page failed silently: quit wrote "quit" whether or not
  the program agreed, a language switch failed to the console, the update button
  reported a bad request for a refusal, and a failed autostart write returned
  `200 {"ok":false}` with no error key where others return `500`. All four go through
  the refusal path now, with `err.autostartFailed` in both languages.
- The interface-string table is checked both ways now: a string with no Chinese shows
  as missing instead of falling back to English, refusal keys are one list the code
  and the test share, and placeholder keys have to exist. Four unused keys are gone.
- `/static/` no longer serves the page itself, where every action was refused. The tray
  reads autostart state as three values, so "could not be read" is not drawn as
  "off"; a save and a reload cannot interleave and write the old values back; and
  `brand.Icon` with a size of zero no longer panics.
- Turning the echo off had a branch that trusted its own read: when the second read
  said the echo was still on, the saved settings were not put back. They are now.
- The single-instance check read every row of `/proc/net/tcp`, including the `TIME_WAIT`
  rows the kernel leaves with uid 0, an account the page serves. Only established
  rows are read now, and two of them with different owners is a refusal.
- A build with no tray says where the page is: the address and token go to the
  terminal it was started from.
- The terminal settings the password prompt uses moved from `cmd/SDAutoLogin` to
  `internal/term`. They had never been compiled for macOS or the BSDs, since those
  files lived in `cmd`, which cannot be built for darwin from Linux. The package is
  standard library only, so the gate builds it for `darwin/arm64` and `freebsd/amd64`;
  the pty tests and the source scan that keeps `stty` out moved with it.
- The gate ran no test off this machine's architecture, and `linux/386` was only built -
  not enough for the check that target was added for, where reading the right field
  and the wrong one both compile. `go run ./tools/build test` runs `internal/platform`'s
  tests as a 386 binary with `-count=1`, and a host without 32-bit emulation fails
  there in the kernel's own words. The CI job compiles the 386 test files as a step
  of its own.

### What a third pass found

- The 386 build did not compile: the peer-uid check calls `getsockopt(2)` with its own
  syscall number, and the 32-bit x86 kernel has none, reaching every socket call
  through `socketcall(2)`. `linux/386` has been in the release list all along, so the
  next tag would have failed there. That architecture has its kernel's form now, and
  every architecture in the release list is built as part of the gate.
- Turning the echo off no longer runs `stty`: the settings are read from the kernel,
  written back with the echo bit cleared, and read again to confirm. A `stty` earlier
  on `PATH` used to be enough to make the wizard believe the password was hidden while
  it was typed in the open. Where the change cannot be confirmed the prompt says so,
  as it already did for a pipe.
- The session cookie is `HttpOnly` and the header token is in the document; a page on
  any other `127.0.0.1` port could read the session and drive every endpoint. A request
  from another origin is refused (`Sec-Fetch-Site`, `Origin`), and a loopback
  connection from another local account, or one the kernel will not attribute, is
  closed. `docs/audit/01-FIXES.md` said a race of about a hundred milliseconds
  bounded this; that paragraph is corrected.
- `--save` turned `rememberPassword` on for `--password-file`, which writes a path and
  no secret. It is turned on only for a secret the run holds, and the run says so; the
  test that pinned the old behaviour is rewritten.
- A check loop that outlived its stop wait could still sign in and publish, so a
  service stopped and restarted during a slow check logged the same account in twice
  and moved the panel from Online back to Error. Each round carries its run's
  generation now. This is N-5 of the second pass, which recorded neither the fix nor
  the gap.
- `SHA256SUMS` described the directory rather than the build, so a package left in
  `dist/packages` by an earlier build was signed into the release, and `verify` never
  checked that a format appeared once. The list names the build being released now,
  and `verify` refuses two packages for one format and architecture.
- The portal page was followed to any port of the same host, where another service's
  answer supplied `wlan_user_ip`. It is followed only to the portal and eportal
  endpoints the configuration names, which keeps the shipped `http://10.9.1.3` → `:801`
  case working; a reply that says it is not the page supplies no values; and a
  `wlan_user_mac` that is not a MAC is not sent back.
- `verify` and the installer disagreed on which member of a Windows archive is the
  program, so the release check could pass on a member no machine would install. Both
  use one selection rule now, and an archive holding two such members is refused.
- The signing step ran for any `v*` tag, whoever pushed it. A tag must also name a
  commit on `main`, and the manual says the instance's tag protection decides who may
  create a tag at all.
- The deployment steps installed `dist/SDAutoLogin-linux-amd64` as it stood, an output of
  whatever was built last, and handed the first password over as `--password=SECRET`,
  which the packaged unit files themselves warn against. Both are corrected.

### Signing, and the pair a release carries

- `sign` writes `SHA256SUMS` itself before signing it, so the signature always covers
  the packages really in the directory, and it is the last step that touches
  `dist/packages`: pack, sign, verify, publish. `verify` reads the pair on the disk now,
  and a list with no signature is a fault of the release rather than a note.
- The list no longer sums its own signature: signing used to change the file it had
  just signed, so packing again after a release was signed left a `SHA256SUMS` that no
  longer matched the `.sig` beside it. A list written again with different contents
  drops the signature, and `verify` checks an existing `SHA256SUMS.sig` against the list
  and the key this build carries before it reads the packages back.
- The private half of the signing key is written outside the checkout - `signing.key`
  under the per-user configuration directory, or the file
  `SDAUTOLOGIN_SIGNING_KEY_FILE` names - and signing reads it from
  `SDAUTOLOGIN_SIGNING_KEY` alone, no longer from a `signing.key` in the working tree.
  **Move an existing `signing.key` out of the repository**: it is no longer read from
  there, and a key left in a tree is a key in every copy of it.
- Installing a release reads which archive it wants out of the signed list rather
  than out of the release's own label, and refuses a label the list does not agree
  with. An update never goes backwards now, and a build that cannot name its own
  version installs nothing.
- The release page is read, and the archive downloaded, only over https and only from
  the host the build was published on; a redirect that leaves that host is refused.

### Defects

- The settings service served the page's script, stylesheet and mark without checking
  the session, so a program that found the loopback port read them without ever being
  handed the address. They go through the same check as everything else now.
- A second copy on a machine without a desktop made its socket before knowing whether
  it was that copy, so against a running copy with none of its own it answered its own
  request and exited. The lock is taken first now, and only the holder publishes a
  socket.
- The deadline for writing a reply was worked out when the service started, so a
  request timeout changed on the page held the old one until a restart. Every answer
  carries the deadline of the configuration in force when it arrived.
- The one-time token was written into `logs/app.log` every time an address was made,
  including ones never handed to a browser, and the wording that sent a reader to the
  newest address in the log pointed at the live token. The address goes to the browser
  that opens it, or to the console of a machine with no tray.
- The portal client went through a proxy when `HTTP_PROXY` was set, followed a redirect
  off its host, and read any status as an answer. It goes straight to the portal now,
  refuses another host, and treats a reply that is not 200 or 204 as no answer.
- The container image kept key material out of its top level only: the ignore file
  named `*.key` and `*.pem` with no directory part, and a pattern with no slash
  matches the top of the build context alone. Measured with a decoy file rather than
  reasoned about, and the patterns carry `**/` now.
- A configuration written by a newer version was written over by an older one, and
  every setting the older one did not know was gone with the next save. The file
  carries a `schemaVersion` now: a version meeting a file above its own reads it,
  refuses to write over it, and says so in the log and on the settings page. Fields a
  newer version added survive an older one's save.
- A portal reply was written into the log as it arrived, so one with a newline wrote a
  second line that looked like the program's own. Everything is escaped now, in one
  place, for every caller.
- A portal address the program cannot use kept being used: `config.json` was read
  without checking the addresses in it. A file that is read is checked, and an address
  the program cannot use is put back to the one it ships with.
- `config.json` was written in place, so a write that failed half way left a file that
  would not parse, and a symlink in its place was followed. It is written to its own
  file and moved into place; a link is refused, a directory anyone but its owner can
  write is refused, and a password file that is not a regular file, is larger than
  64 KiB or is readable by others is named instead of used.
- A `--password` given for one run was written into `config.json` by a save from the
  page, and a mis-typed `--pasword=` was echoed into the log with the password in it.
  A run's password is left for the run, and a word that is not an option is named
  without its value.
- The single-instance lock lived in `/tmp` at a name anyone could guess, so any account
  could take it first and keep the owner's copy from starting. It is kept where only
  its owner writes now, and the socket a second copy asks for the window is answered
  only by the same account.
- Two accounts were submitted one after the other in the same check, so a portal
  collecting passwords was handed the whole list within a round trip. There is a wait
  between two entries now, and a portal that cannot be reached is asked less often.
- `<program>.old` was deleted as the very first thing a new version did, before it had
  read the configuration, so a release that could not read this machine's settings had
  already thrown away the way back. It is cleared once the configuration is read.
- An autostart entry that no longer starts this program is written again now: a moved
  path, or arguments this build does not read. An entry that still works is left as it
  is, including one naming `--home` while this run was started without it.

### Tests

- The test task type-checks the Windows build as well, so files that only build there
  are read by the compiler in continuous integration, not only when a package is
  packed.
- The drawing behind the icon, the arithmetic of the tray's double click, and the
  pixel layout the Windows icon is built from have tests now.

## v1.3.0-alpha.2 - 2026-10-13

### A newer release

The program can look for a newer release of itself and, on Windows, replace itself
with it. Both settings default to the value that changes nothing.

- `checkForUpdates` is `false` unless it is turned on, and `updateChannel` is
  `stable`, which passes over every release labelled a pre-release. Both are on the
  settings page.
- A check writes what it found to the log. A copy that can write the folder it runs
  from, and that no package manager put there, replaces itself; one from a package or
  an image reports the release and names the package manager. The Linux service
  cannot write the file it runs from.
- Nothing is installed unless the release is signed: `SHA256SUMS` signed with ed25519
  against a key compiled into the program, and the archive's digest out of that
  verified list.
- A build with no signing key compiled in reports the release and installs nothing,
  and says so in the log.
- A release page that cannot be reached is a line in the log; the login check is not
  affected.

An existing configuration needs nothing done to it.

### Upgrading

- This is a pre-release, so the `stable` channel passes over it. Turn on
  `checkForUpdates` and set `updateChannel` to `prerelease`, or install it by hand.
  The project's current release stays v1.2.0.
- No earlier release can move to this one, since none of them can look for a newer
  release at all. Install this one by hand; later releases can be installed over it.
- This is the first release signed with a key, so it is the first a later release can
  be verified against. A release signed with any other key is refused.

### Defects

- A login that timed out or could not be sent wrote the password into the log, the
  settings page and the notification: the transport's error repeats the address the
  request went to.
- A portal that answered without saying anything usable about the client was reported
  as an error. The state is its own now and the tray no longer paints it red.
- The log measured the offline time from the last reading that found the session
  online, so rounds whose answer could not be read claimed an outage that never
  happened, and the round that found the session again announced one.

## v1.3.0-alpha.1 - 2026-10-07

The first pre-release: the new work can be tried before it becomes the release
everyone gets.

### The password file

A configuration can name a file the passwords are read from, so they need not be in
`config.json`.

- `passwordFile` names the file, and `--password-file=PATH` names one for a single
  run. A systemd unit can hand the same file over as a credential.
- A file with no colon on any line holds one password, for the first entry of the
  login list.
- A file with a colon holds one `account:password` per line, split on the first colon,
  filling the entries it names. An entry it does not name keeps the password in
  `config.json`.
- A name no entry uses is reported in the log.
- What the file gives is never written back; `--save` writes the path down.
- The settings page has a field for the path, and a card whose password comes from it
  names the file and closes its password field.

### Defects

- The portal's reply is masked before the log or the settings page sees it, so a
  portal or proxy that echoes the login request cannot put the password there.
- A save stops the check loop and waits for it, so two saves at once cannot leave two
  loops or lose the later one.
- Saving creates the settings directory, so a fresh OpenWrt install starts; it used to
  fail on a missing `/etc/sdautologin`, and procd gave up after five restarts.
- A timeout while the session is moved onto its preferred service type is retried on
  the next check, not reported as a portal refusal that waits an hour.
- A login the portal accepted and has not listed yet is unconfirmed, not a failure; it
  used to count toward the failure streak.
- `--save config` keeps the password it was given, and the wizard no longer reports
  success over a configuration that cannot sign in.
- The wizard takes the password without echoing it to the terminal.
- The settings page reports a refused save, and asks before a reload discards unsaved
  edits.
- A check that fails raises one notification per outage, with a reminder every five
  minutes, not one at every check.
- A program installed on the system path keeps its settings in the per-user directory,
  not in `/usr/bin`.
- The service and a copy started by hand take the same instance lock and find the same
  socket, so two copies do not run at once.
- The OpenWrt configuration can hold the password; it is `0600` now, and a named
  password file wins over the `password` option.
- Answers 9 and 10 are about a logout the program never performs, and no longer drop
  an account from the rotation for ten minutes.

### The log and the reload

- `--quiet` leaves out the per-check detail and keeps the lines that report a change
  of state; a check each interval filled a router's log ring within the hour.
- `SIGHUP` re-reads `config.json` and restarts the check loop without stopping the
  program. The systemd units carry `ExecReload`, so `systemctl reload sdautologin`
  applies an edited file.
- The OpenWrt package passes `--quiet` by default.

### Upgrading

- This release is marked as a pre-release, so it has to be opted into. The project's
  current release stays v1.2.0.
- An existing configuration needs nothing done to it. `password` in `config.json` is
  still read, and a run that names no password file behaves as before.
- The program does not create a password file. Keep it `0600`; it is read and never
  written back.

## v1.2.0 - 2026-09-24

### The mark

The mark is a seal: two rings around a roundel, a padlock inside.

- Outer ring darker, a gap, the accent disc, and a white padlock at 16 px.
- Fixed colour is deep crimson under an ink ring; the tray tints it per state.
- The settings page takes the crimson as its accent, brightened in the dark palette.
- The artwork stays generated: `go run ./tools/build icon` redraws the Windows icon,
  `resources` builds the resource files.

### The page

The settings page is an application now: sidebar, header, readings strip.

- Fields flow into one, two or three columns, past the 1040 px column; one breakpoint
  is left, where the sidebar becomes a strip.
- The page is grey, the panels white, with hairlines; the crimson goes on the primary
  action, links and focus rings.
- Four text sizes carry attention; a field and a button are both 32 px tall.
- General is two columns: the account list beside the two panels of settings.
- Every button keeps its box, the secondary ones included.
- The header pill says what the session is doing and as whom: "online · 23D001 (China
  Mobile)".
- The action bar sits at the end of the form, clear of the panel it saves.
- Placeholder and selected text take palette colours, the scrollbars are thin, a long
  path wraps, and less motion is honoured.
- The first-run wizard can be left for later; no step saves on its own.

### The service type a session is on

A session already up at start is moved to its entry's configured service type.

- Such a session is signed in again as the entry's first service type; with the
  option off, or automatic login off, it is left alone.
- A refused move leaves the session alone and is retried an hour later.
- A refusal is shown on the card, the header pill and the tray tooltip, with one
  balloon tip.
- That card can sign in again as any other service type the entry lists, and offers
  the configured portal home page in a browser, never a page the portal asks for.
- The service type comes from the account the portal echoes back.

### The password

The password sits in `config.json` in clear text.

- The settings page writes the password field and never reads it; an empty field on
  save keeps the stored one.
- The file is written `0600`, and a readable one is tightened at startup with a line in
  the log; on Windows an access list names the run account alone.
- `--password-file=PATH` reads the first line of a file; a systemd unit can pass
  `LoadCredential=password:/path`, from `$CREDENTIALS_DIRECTORY/password`.

### Continuous integration

CI runs on a tag; a branch gets `go run ./tools/build test`, `packages` and `verify`.

- The release body is the `CHANGELOG.md` section for the tag; a tag without one is
  refused.
- The wiki is written from the repository on every release, with `docs/wiki/` for the
  landing page.

### Defects

- An accepted login is read back a second and a half before it is called failed, and
  an unreadable portal keeps the state at "signing in".
- The account written by `--account=user:pass`, or by `--username` without `--isp`, always
  has a service type, so `run` starts.
- Stopping the check loop waits for it, so a save cannot leave two loops.
- A failed rotation is reported once, and a log that cannot be opened is reported by
  the About tab, the log tail and "open log".
- The wizard's account goes into the list before the save that sends it.
- A password typed into a card stays in it when the card is rebuilt: a drag, a new
  entry, a language change.
- A dropped account keeps its place: the order is read back out of the page.
- The shortcuts follow the rules of the commands: `-cli --json` is refused, as
  `run --json` is a usage error.
- A background run asks nothing on stdin: `run --settings` with no account brings up the
  page, and `config` reports a failed save as non-zero.
- The portal's message is cut to length, and `login` masks the credentials.
- On Linux the tray runs without an icon when there is no session bus, and one that
  cannot be made hands the run to the background mode.
- An autostart entry carries the settings path option and no password.
- The instance lock falls back to the user's cache directory when needed, and a run
  that cannot take it says so.
- A check interval or request timeout that wraps negative is held to a day, and to a
  quarter of an hour.
- Packing refreshes `SHA256SUMS`; `verify` fails on a missing manifest.
- The `resources` task holds the Windows resources to the sources' version, so a tag that
  moved without it cannot leave Explorer behind.

## v1.1.0 - 2026-09-24

This release covers what v1.0.0 could not reach: machines with no desktop, a package
for every system, and several accounts to fall back on.

### Runs where there is no screen

- `run --settings=ADDR` serves the settings page on a named address while the process
  runs, and the page can end that run; a bare address is refused, and one reachable
  from the network is warned about.
- `--username`, `--password`, `--isp` and `--save` write the account down.
- A run with `--settings` starts with no account and logs the address to open; without
  the page, a run with no account is refused.
- `--home=DIR` keeps `config.json` and `logs/` out of the directory the executable sits
  in.
- `packaging/systemd` holds a system service and a `systemctl --user` one.
- The `Dockerfile` builds the static binary from the vendored sources, runs
  unprivileged, and health-checks on `status` with its state in `/data`.

### Watching a session

- `status --json` writes one line: the log on stderr, the result on stdout.
- Both forms report the same exit codes: `0` online, `1` unknown, `3` not signed in;
  the JSON adds a state that separates the two.
- An option that was never defined is refused with exit code 2.

### What only Windows had

- The settings page opens in a window of its own with `--app[=ADDR]`, no address bar,
  tabs or menus.
- The usual browsers are tried in turn, installed ones before PATH; if none works the
  page goes to the default browser and the log says why.
- Reconnects reach Linux and macOS through `notify-send` and `osascript`, with the
  wording from the string table the tray and the page share.
- A second start asks the running copy for the settings page on all three.

### Building, packages, routers

- `go run ./tools/build all` also produces `windows/386`, `linux/386`, `linux/armv7` and the
  two softfloat MIPS builds, since `arm` and `mips` alone name no board; the Windows
  resource file covers `amd64`, `arm64`, `386`.
- Every Linux target is built twice, the `-notray` one refusing `--app`.
- `go run ./tools/build packages` writes a deb, an rpm, an Arch and an OpenWrt package into
  `dist/packages/`, one per architecture.
- Each installs the tray-less build, the systemd unit, the `sysusers.d` file declaring
  the `sdautologin` user, and settings and log in `/var/lib/sdautologin`; each asks systemd
  for that user and starts the unit, so a missing `config.json` is reported.
- Debian and OpenWrt share the container writer; OpenWrt adds a procd init script and
  UCI configuration, and the Arch package packs with `zstd`, then `xz`, then gzip.
- The OpenWrt package's architecture follows the boards (`mips_24kc` and `mipsel_24kc`);
  no other format is made for MIPS.
- Packages carry fixed dates, so packing twice gives the same file; nothing is signed.
- The payload is checked for Windows line endings, and `.gitattributes` pins them under
  `packaging/`.
- Each format was written against the tool that reads it: `dpkg`, `rpm -K` and `rpm -i`,
  `pacman -Qkk`, `opkg`, which turned up five defects: an rpm signature header, absolute
  member names in a pacman archive, an Arch size field in KiB, and two packages that
  named no directory.
- On the routers the OpenWrt package installs the program gzipped, unpacked at first
  start into memory: 2.7 MiB of flash in place of 7.7, under a versioned name, since
  `/tmp` is not cleared by an upgrade. The log file is off there, where `/etc` is on the
  flash and `logd` has the lines; `--no-log` turns it off anywhere, from the `log_file`
  option.
- `packaging/openwrt/Makefile` packs the program for a firmware image, where squashfs holds
  it at 1.9 MiB against 2.7; removing the package stops the service first, since the
  router runs it out of `/tmp`.

### Secrets on disk

- `config.json` is written `0600`, and the log in its own `0700` directory, which names the
  account and the addresses it was signed in from.
- The state directory is `0700` (`StateDirectoryMode=0700`), both units set `UMask=0077`,
  and the container image makes `/data` `0700`.
- The settings page, the tray and the command line run as the password's user.

### One version

- The version comes from the git tag: `--version` prints `1.0.0+5ccacb9`.
- The Windows version resource takes its number from the tag, and `winres/winres.json`
  holds none.
- The OpenWrt package writes `PKG_VERSION` in its Makefile, and the build passes it through
  `GO_PKG_LDFLAGS`.
- A tree without a checkout falls back on what the sources carry.

### Continuous integration

- `.gitea/workflows/ci.yml` runs on every push and pull request: one job runs `gofmt`,
  `go vet` and `go test`, the other packs and checks every format, both inside the
  `golang` image.
- The format tools come from the runner's mirror, asked directly whether it answers: a
  failed fetch is a warning from `apt-get update`, exit status 0.
- `actions/checkout` and the like need node, so every step is a command.
- The second job runs `go run ./tools/build verify`: each package is checked by the tool for
  its format (`dpkg-deb`, `rpm -K` and `rpm -qpl`, `bsdtar`), and everything is packed a
  second time, where one byte out of place fails it.
- A tool that is not installed is named and counted as unchecked, and a run that
  checked no package fails.
- `SHA256SUMS` is written next to the packages, one line per file in the `sha256sum`
  spelling.
- Pushing a tag publishes the release over the Gitea API and replaces the attachment of
  that name.
- The Windows packaging is `pack_win.go` now, not `pack_windows.go`.
- Every text file's line endings are pinned in `.gitattributes`, `packaging/` included;
  `*.cmd` keeps CRLF.

### Several accounts, tried in order

- The settings hold a login list, one entry per account, ordered by dragging.
- The entries are a failover order: one session per client address.
- An answer that blames the account drops it from the rotation for ten minutes.
- The page is laid out around that list: a card per account, the service types as
  draggable chips, a switch, a test button, and badges for refused entries.
- The test button submits nothing while the portal reports this client online.
- A file written before the list existed is read as one entry of it, and rewritten in
  the new shape only when something is saved.
- `--account=USER:PASSWORD[@SERVICE[+SERVICE...]]` may be repeated; the older `--username`,
  `--password` and `--isp` describe one entry, and a password holding an `@` cannot use
  the one line form, where the `@` marks the types.
- A refused save from the settings page leaves the running configuration alone.

### The settings service

- A request has a deadline at every phase: header, request, reply, idle connection,
  following the configured request timeout.
- The token is compared in constant time, so timing cannot read it out.
- Security headers go out on every answer, refusals included.
- The token leaves the address as soon as the page is served, exchanged for a cookie; a
  changing request repeats the value in a header.
- An address is good for one opening; a fresh one is made for every address handed out
  and every one opened, and the newest log line is the current one.

### Tests

There are 135 cases, up from 52.

- `internal/app` (16) and `cmd/SDAutoLogin` (25): the settings server with its token, cookie
  and security-header rules, and both forms of every option.
- `internal/config` (25): the file, its defaults, what `normalize` clamps, and the login list
  order.
- `internal/service` (21): the check loop against a steered portal, and the failover with
  its ten-minute wait.
- `tools/build` (12) and the small ones, `internal/logging` (4), `internal/platform` (7),
  `internal/i18n` (4), `internal/webui` (1): the version against the latest tag, every
  package container packed twice.

## v1.0.0 - 2026-09-21

First release: a tray program that keeps a campus network (Dr.COM eportal) session
alive, signs back in with the stored account, and never logs it out.

### Layout and build

- Everything the build produces lands in `dist/`, and the resource file moved into
  `winres/`, next to the icon and `winres.json`.
- The single `main` package of 29 files in the root became `cmd/SDAutoLogin` and ten packages
  under `internal/`: logging, i18n and brand, then config and platform, then portal,
  service, app and tray.
- The cleaning task removes only the executables, never the settings and logs.
- The task runner builds `./cmd/SDAutoLogin`, wrappers and CMake included.

### Tray and single instance

- A repeat inside the double click interval Windows reports is one click.
- A second copy asks the running one for its settings page through a named event, in
  the background `run` mode through the log.
- Half built tray state is cleared when the icon cannot be created.

### Tests

There are 52 cases: `internal/config` (14), `internal/portal` (20), `internal/service` (14) and
`internal/i18n` (4), covering the defaults, the clamps, both result formats and every
reconnect path.

### Documentation

Both READMEs describe the layout, the entry point and where the build writes its
files.

### Building

```sh
build.cmd                       # Windows, ./build.sh elsewhere
go run ./tools/build            # lists every task
cmake -S . -B build -G Ninja    # the same tasks through CMake
```

Cross compiling covers Windows and Linux; the macOS tray needs cgo and the Xcode
command line tools.

### Known limitations

- On Linux and macOS the single instance lock is a file in the temporary directory; if
  the system removes it, a second copy could start.
- If the browser cannot be opened, the settings page reports it with a modal message
  box on the UI thread; the tray does not answer until it is dismissed.
