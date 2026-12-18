# v1.3.0-alpha.2

### A newer release

The program can look for a newer release of itself and, on Windows, replace
itself with it. Both settings default to the value that changes nothing.

- `checkForUpdates` is `false` unless it is turned on, and `updateChannel` is
  `stable`, which passes over every release labelled a pre-release. Both are on
  the settings page.
- A check writes what it found to the log. A copy that can write the folder it
  runs from, and that no package manager put there, replaces itself; one from a
  package or an image reports the release and names the package manager as the
  thing that updates it. The Linux service cannot write the file it runs from.
- Nothing is installed unless the release is signed. `SHA256SUMS` is signed with
  ed25519, and the signature is checked against a key compiled into the program;
  the digest of the archive comes out of that verified list. Nothing is written
  over the program before both hold.
- A build with no signing key compiled in reports the release and installs
  nothing, and says so in the log.
- A release page that cannot be reached is a line in the log: the login check is
  not affected.

An existing configuration needs nothing done to it.

### Upgrading

- This is a pre-release, so the `stable` channel passes over it. Turn on
  `checkForUpdates` and set `updateChannel` to `prerelease`, or install it by
  hand. The project's current release stays v1.2.0.
- No earlier release can move to this one, because none of them can look for a
  newer release at all. Install this one by hand, and later releases can be
  installed over it.
- This is the first release signed with a key, so it is the first one a later
  release can be verified against. A release signed with any other key is
  refused.

### Defects

- A login that timed out or could not be sent wrote the password into the log,
  the settings page and the notification: the error the transport makes repeats
  the address the request went to, and the password is in that address.
- A portal that answered without saying anything usable about the client was
  reported as an error. The session is neither known up nor known down, so the
  state is its own now and the tray no longer paints it red.
- The log measured the offline time from the last reading that found the session
  online, so every round whose answer could not be read claimed an outage that
  never happened, and the round that found the session again announced one.

## Downloads

- [sdautologin-1.3.0-0.1.alpha.2.aarch64.rpm](sdautologin-1.3.0-0.1.alpha.2.aarch64.rpm)
- [sdautologin-1.3.0-0.1.alpha.2.armv7hl.rpm](sdautologin-1.3.0-0.1.alpha.2.armv7hl.rpm)
- [sdautologin-1.3.0-0.1.alpha.2.i686.rpm](sdautologin-1.3.0-0.1.alpha.2.i686.rpm)
- [sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm](sdautologin-1.3.0-0.1.alpha.2.x86_64.rpm)
- [sdautologin-1.3.0alpha.2-1-aarch64.pkg.tar.zst](sdautologin-1.3.0alpha.2-1-aarch64.pkg.tar.zst)
- [sdautologin_1.3.0~alpha.2-1_amd64.deb](sdautologin_1.3.0~alpha.2-1_amd64.deb)
- [sdautologin_1.3.0~alpha.2-1_arm64.deb](sdautologin_1.3.0~alpha.2-1_arm64.deb)
- [sdautologin_1.3.0~alpha.2-1_armhf.deb](sdautologin_1.3.0~alpha.2-1_armhf.deb)
- [sdautologin_1.3.0~alpha.2-1_i386.deb](sdautologin_1.3.0~alpha.2-1_i386.deb)
- [sdautologin_1.3.0~alpha.2-1_mips_24kc.ipk](sdautologin_1.3.0~alpha.2-1_mips_24kc.ipk)
- [sdautologin_1.3.0~alpha.2-1_mipsel_24kc.ipk](sdautologin_1.3.0~alpha.2-1_mipsel_24kc.ipk)
- [sdautologin-1.3.0alpha.2-1-x86_64.pkg.tar.zst](sdautologin-1.3.0alpha.2-1-x86_64.pkg.tar.zst)
- [SDAutoLogin-1.3.0-alpha.2-windows-386.zip](SDAutoLogin-1.3.0-alpha.2-windows-386.zip)
- [SDAutoLogin-1.3.0-alpha.2-windows-amd64.zip](SDAutoLogin-1.3.0-alpha.2-windows-amd64.zip)
- [SDAutoLogin-1.3.0-alpha.2-windows-arm64.zip](SDAutoLogin-1.3.0-alpha.2-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
