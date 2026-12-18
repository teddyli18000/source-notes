# v1.3.0-alpha.1

The first pre-release: the new work can be tried before it becomes the release
everyone gets.

### The password file

A configuration can name a file the passwords are read from, so they need not
be in `config.json`.

- `passwordFile` names the file, and `--password-file=PATH` names one for a
  single run. A systemd unit can hand the same file over as a credential.
- A file with no colon on any line holds one password, for the first entry of
  the login list.
- A file with a colon holds one `account:password` per line, split on the first
  colon, filling the entries it names. An entry it does not name keeps its
  password in `config.json`.
- A name no entry uses is reported in the log.
- What the file gives is never written back. `--save` writes the path down.
- The settings page has a field for the path, and a card whose password comes
  from it names the file and closes its password field.

### Defects

- The portal's reply is masked before the log or the settings page sees it, so
  a portal or a proxy that echoes the login request cannot put the password
  there.
- A save stops the check loop and waits for it. Two saves at once could leave
  two loops, or lose the later one.
- Saving creates the settings directory, so a fresh OpenWrt install starts. It
  failed on a missing `/etc/sdautologin`, and procd gave up after five
  restarts.
- A timeout while the session is moved onto its preferred service type is
  retried on the next check. The program reported it as a portal refusal, and a
  refusal waits an hour.
- A login the portal accepted and has not listed yet is unconfirmed, not a
  failure. It counted toward the failure streak, and the recovery that followed
  never happened.
- `--save config` keeps the password it was given, and the wizard no longer
  reports success over a configuration that cannot sign in.
- The wizard takes the password without echoing it to the terminal.
- The settings page reports a refused save, and asks before a reload discards
  unsaved edits.
- A check that fails raises one notification per outage, with a reminder every
  five minutes. It raised one every fifteen seconds.
- A program installed on the system path keeps its settings in the per-user
  directory, not in `/usr/bin`.
- The service and a copy started by hand take the same instance lock and find
  the same socket, so two copies do not run at once.
- The OpenWrt configuration can hold the password; it is `0600` now, and a
  named password file wins over the `password` option.
- Answers 9 and 10 are about a logout the program never performs, and no longer
  drop an account from the rotation for ten minutes.

### The log and the reload

- `--quiet` leaves out the per-check detail and keeps the lines that report a
  change of state. A check every fifteen seconds filled a router's log ring
  within the hour.
- `SIGHUP` re-reads `config.json` and restarts the check loop without stopping
  the program. The systemd units carry `ExecReload`, so `systemctl reload
  sdautologin` applies an edited file.
- The OpenWrt package passes `--quiet` by default.

### Upgrading

- This release is marked as a pre-release, so it has to be opted into. The
  project's current release stays v1.2.0.
- An existing configuration needs nothing done to it. `password` in
  `config.json` is still read, and a run that names no password file behaves as
  before.
- The program does not create a password file. Keep it `0600`; it is read and
  never written back.

## Downloads

- [sdautologin-1.3.0-0.1.alpha.1.aarch64.rpm](sdautologin-1.3.0-0.1.alpha.1.aarch64.rpm)
- [sdautologin-1.3.0-0.1.alpha.1.armv7hl.rpm](sdautologin-1.3.0-0.1.alpha.1.armv7hl.rpm)
- [sdautologin-1.3.0-0.1.alpha.1.i686.rpm](sdautologin-1.3.0-0.1.alpha.1.i686.rpm)
- [sdautologin-1.3.0-0.1.alpha.1.x86_64.rpm](sdautologin-1.3.0-0.1.alpha.1.x86_64.rpm)
- [sdautologin-1.3.0alpha.1-1-aarch64.pkg.tar.zst](sdautologin-1.3.0alpha.1-1-aarch64.pkg.tar.zst)
- [sdautologin_1.3.0~alpha.1-1_amd64.deb](sdautologin_1.3.0~alpha.1-1_amd64.deb)
- [sdautologin_1.3.0~alpha.1-1_arm64.deb](sdautologin_1.3.0~alpha.1-1_arm64.deb)
- [sdautologin_1.3.0~alpha.1-1_armhf.deb](sdautologin_1.3.0~alpha.1-1_armhf.deb)
- [sdautologin_1.3.0~alpha.1-1_i386.deb](sdautologin_1.3.0~alpha.1-1_i386.deb)
- [sdautologin_1.3.0~alpha.1-1_mips_24kc.ipk](sdautologin_1.3.0~alpha.1-1_mips_24kc.ipk)
- [sdautologin_1.3.0~alpha.1-1_mipsel_24kc.ipk](sdautologin_1.3.0~alpha.1-1_mipsel_24kc.ipk)
- [sdautologin-1.3.0alpha.1-1-x86_64.pkg.tar.zst](sdautologin-1.3.0alpha.1-1-x86_64.pkg.tar.zst)
- [SDAutoLogin-1.3.0-alpha.1-windows-386.zip](SDAutoLogin-1.3.0-alpha.1-windows-386.zip)
- [SDAutoLogin-1.3.0-alpha.1-windows-amd64.zip](SDAutoLogin-1.3.0-alpha.1-windows-amd64.zip)
- [SDAutoLogin-1.3.0-alpha.1-windows-arm64.zip](SDAutoLogin-1.3.0-alpha.1-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
