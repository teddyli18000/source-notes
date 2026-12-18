# v1.2.0

### The mark

The icon was a blue rounded badge. A university says who it is with a seal, so now
it is one: two rings around a roundel, padlock inside. Nothing of any real emblem
is copied — the rings and the padlock come out of primitives, there is no
lettering, and the crimson is only roughly a university red.

- Outer ring in a darker tone of the accent, a gap, the disc in the accent, the
  padlock knocked out in white; proportions held to the 16 px tray icon, which is
  the size that decides whether a mark works at all.
- Fixed colour is a deep crimson under an ink ring, and the tray tints the same
  mark by session state. Being offline no longer shares a colour with being signed
  in, and the moment before the first check answers has a grey of its own.
- The settings page takes the crimson as its accent too — as it is in the light
  palette, brightened in the dark one, since a crimson that carries white text
  cannot be read as text on a dark surface.
- The artwork stays generated: `go run ./tools/build icon` redraws the Windows
  icon and `resources` rebuilds the resource files from it.

### The page

The settings page was a form with a skin on it: warm grey, a crimson rule across
the top, cards with shadows, one column of fields pinned to 1040 px. It is an
application now — a sidebar naming its three parts, a header and a strip of
readings across the top, and a content column that fills the window.

- Fields flow into one, two or three columns as the window has room; each field is
  a label with its control under it, which is what makes that possible. One
  breakpoint is left, and only where the sidebar has to become a strip.
- Grey page, white panels, hairlines between them, and the crimson spent only on
  the primary action, links, focus rings and the current sidebar entry. The top
  rule, the tick before every section title and the coloured pill tabs are gone: a
  control panel is read by its numbers.
- Attention is said with size and weight instead of more colour: four text sizes,
  and a field and a button are both 32 px tall so they line up on a row.
- General is two columns — the accounts, which are a list and want the width,
  beside the two panels of settings.
- Every button keeps its box. Secondary ones drawn as bare words left the test
  buttons reading like part of the sentence they sat in.
- The header pill says what the session is doing and who it is doing it as:
  "online · 23D001 (China Mobile)", taken from the entry in use.
- The action bar is the end of the form rather than a bar floating over it, so a
  panel that has been saved is not covered by the buttons that saved it.
- Small misses are in as well: placeholder and selected text take colours from the
  palette, the scrollbars are thin and tinted, a long path wraps inside its field,
  and a system that asks for less motion gets none.
- The first-run wizard can be left for later: a second button closes it onto the
  settings page behind it. Finishing it closes as soon as the server has taken what
  was typed, and no step saves on its own any more.

### The service type a session is on

A session that was already up when the program started — signed in by hand, or by
an earlier run with another order — was left where it was, so the order of an
entry's service types was a wish rather than what happened, on exactly the machine
that had been set up by hand.

- Such a session is signed in again as the first service type of its entry. The
  portal keeps one session per client address, so a login that replaces it is the
  only way onto another type. Turning the option off leaves the session alone, and
  so does automatic login being off, since moving a session is a sign-in like any
  other.
- Moving is best effort and never a failure: the session is left as it was, the
  entry is not taken out of the running for it (the account was not what was
  refused), and the move is asked about again an hour later — a login every check
  against a session the portal is happy with is not worth it. A new session or a
  save starts the wait over.
- A refusal is said where the session is, not only in the log: the portal's own
  answer on the card of the account in use ("this IP is already online", not a
  ret_code), "needs attention" on the header pill and the strip of readings, and a
  line in the tray tooltip plus one balloon tip when it arrives. The wording says
  what to do about it, since the program has stopped trying.
- That card signs the session in again as any of the other service types the entry
  lists, not only the first one. Once a refusal has been reported it also offers
  the portal's own page in a browser: a portal that refuses any second sign-in
  while a session is up has to be answered there, by signing the session out. The
  address is the configured portal home page, never one the page asks for.
- Which service type a session is on comes from the account the portal echoes,
  which is the account the login was submitted with. An account with no suffix used
  to be read as the entry's first service type, which named a campus-network
  session "China Mobile" on the page.

### The password

Unattended login needs a password the program can read by itself, so it sits in
`config.json` in clear text. What can be done is to close the other places it
appears.

- The settings page writes that field and never reads it: it is told whether a
  password is stored, never the value. Saving with the field empty keeps the stored
  one; an entry with nothing to keep — new, or renamed — is asked for a password.
- The file is kept to its owner: written `0600`, and a file an older version or a
  copy left group- or world-readable is tightened at startup, with a log line
  saying what was found and what was done. Windows has no mode bits, so there the
  file gets an access list naming only the account the program runs as.
- The password does not have to be in the file at all. `--password-file=PATH` reads
  the first line of a file, and a systemd unit can hand it over as a credential
  (`LoadCredential=password:/path`), which the program picks up from
  `$CREDENTIALS_DIRECTORY/password` on its own — a command line is in the process
  list of every user on the machine.

### Continuous integration

CI runs on a tag now, and nothing else. Every push used to build the program, pack
all four formats and verify them by packing a second time, which is a lot of the
runner's time for a change that is often one line of prose. A branch is checked
from the checkout with the same tasks: `go run ./tools/build test`, `packages`,
`verify`.

- What a release says is read out of `CHANGELOG.md`: the section for the tag becomes
  its body, and a tag with no section is refused rather than published with nothing
  to read.
- The wiki is written from the repository on every release. The manual and the
  changelog are copied into it with their relative links pointed at the repository,
  which is what a page outside it can resolve, and the landing page and the sidebar
  come from `docs/wiki/`.

### Defects

A pass over the ways the program can fail, rather than over what it does, turned up
a set of faults that had been shipping.

- A login the portal accepted is no longer reported as failed. The login endpoint
  and the online list are written a moment apart, so the session is read back over
  the following second and a half now, and a portal that cannot be read at all is
  told apart from one that says the client is not signed in — the first leaves the
  state at "signing in" for the next check to settle.
- The account the command line writes always has a service type.
  `--account=user:pass` and `--username` without `--isp` both left the entry with
  none, which made `run` refuse to start with "no account configured" and crashed
  the program on a machine whose session was already online.
- Stopping the check loop waits for it to finish, so saving the settings cannot
  leave two loops talking to the portal at once, one of them with the old passwords
  and the new endpoints.
- The log no longer gives up quietly: a rotation it cannot do is reported once
  instead of being retried for every single line, and a log file that cannot be
  opened at all is no longer claimed by the About tab, the log tail and "open log".
- The page's first run works: the wizard's account goes into the list before the
  save that sends it, and a refused save is shown inside the wizard. On a fresh
  installation the button did nothing at all.
- A password typed into a card stays in it when the card is rebuilt — a drag, a new
  entry, a language change, a refused save — and the stored password is still never
  sent to the page.
- A dropped account keeps its place: the order is read back out of the page rather
  than through the position each card came from, which applied the move a second
  time.
- The shortcuts are held to the rules of the commands they stand for: `-cli --json`
  used to start the background mode with the option dropped, where `run --json` is
  a usage error.
- A background run asks nothing on stdin, so `run --settings` with no account brings
  up the page rather than a wizard nobody is there to answer, and `config` reports a
  failed save with a non-zero status instead of success.
- The message the portal sends back is cut to length before it reaches the log and
  the page, and `login` masks the credentials in the raw reply it prints.
- On Linux the tray runs without an icon when there is no session bus to put one on,
  rather than starting and waiting for a quit that nothing can ask for. A tray whose
  icon cannot be made at all hands the run to the background mode on the settings
  server it had already built, so the page stays the way in and its exit button ends
  the run.
- An autostart entry carries the option that says where the settings live, so a run
  started that way finds the account. No password is written into it, which outlives
  the run in a place anyone can read.
- The instance lock is taken in the user's cache directory when nothing can be
  written to the temporary one, and a run that cannot take it at all says so.
- A check interval or a request timeout large enough to wrap the duration negative
  is held to a day and to a quarter of an hour, rather than turning the loop hot
  against the portal.
- Every packaging task refreshes `SHA256SUMS`, so a package written on its own
  cannot be at odds with the checksums, and `verify` fails on a manifest it cannot
  find rather than passing over it.
- The Windows resources are held to the version of the sources, so a tag that moved
  without the `resources` task cannot leave Explorer naming the release before it.

## Downloads

- [sdautologin-1.2.0-1-aarch64.pkg.tar.zst](sdautologin-1.2.0-1-aarch64.pkg.tar.zst)
- [sdautologin-1.2.0-1.aarch64.rpm](sdautologin-1.2.0-1.aarch64.rpm)
- [sdautologin_1.2.0-1_amd64.deb](sdautologin_1.2.0-1_amd64.deb)
- [sdautologin_1.2.0-1_arm64.deb](sdautologin_1.2.0-1_arm64.deb)
- [sdautologin_1.2.0-1_armhf.deb](sdautologin_1.2.0-1_armhf.deb)
- [sdautologin-1.2.0-1.armv7hl.rpm](sdautologin-1.2.0-1.armv7hl.rpm)
- [sdautologin_1.2.0-1_i386.deb](sdautologin_1.2.0-1_i386.deb)
- [sdautologin-1.2.0-1.i686.rpm](sdautologin-1.2.0-1.i686.rpm)
- [sdautologin_1.2.0-1_mips_24kc.ipk](sdautologin_1.2.0-1_mips_24kc.ipk)
- [sdautologin_1.2.0-1_mipsel_24kc.ipk](sdautologin_1.2.0-1_mipsel_24kc.ipk)
- [sdautologin-1.2.0-1-x86_64.pkg.tar.zst](sdautologin-1.2.0-1-x86_64.pkg.tar.zst)
- [sdautologin-1.2.0-1.x86_64.rpm](sdautologin-1.2.0-1.x86_64.rpm)
- [SDAutoLogin-1.2.0-windows-386.zip](SDAutoLogin-1.2.0-windows-386.zip)
- [SDAutoLogin-1.2.0-windows-amd64.zip](SDAutoLogin-1.2.0-windows-amd64.zip)
- [SDAutoLogin-1.2.0-windows-arm64.zip](SDAutoLogin-1.2.0-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
