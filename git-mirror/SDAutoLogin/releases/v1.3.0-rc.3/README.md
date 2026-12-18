# v1.3.0-rc.3

### Upgrading

- No setting is renamed and no file moves, so a `config.json` written for
  `1.3.0-rc.2` is read as it stands.
- Nothing the program does changed in this candidate: what changed is the checking
  around it, so this is the release `1.3.0-rc.2` would have been.

### Fixed

- The Windows tests had never run: the job that runs them spent its whole budget
  installing Wine, and once that was repaired it turned out that a test here read
  a source file beside it and the runner started it from one directory for every
  package. Both are fixed, and the suite now passes under Wine.
- Ten tests about the away half read this machine's own interfaces, so what they
  asserted depended on the host; they answer both questions from the test now.
  Two assumptions of the suite itself also go: an uid of -1 neighbours root on
  Windows, and a file still open cannot be removed there.

## Downloads

- [sdautologin-1.3.0-0.1.rc.3.aarch64.rpm](sdautologin-1.3.0-0.1.rc.3.aarch64.rpm)
- [sdautologin-1.3.0-0.1.rc.3.armv7hl.rpm](sdautologin-1.3.0-0.1.rc.3.armv7hl.rpm)
- [sdautologin-1.3.0-0.1.rc.3.i686.rpm](sdautologin-1.3.0-0.1.rc.3.i686.rpm)
- [sdautologin-1.3.0-0.1.rc.3.x86_64.rpm](sdautologin-1.3.0-0.1.rc.3.x86_64.rpm)
- [sdautologin-1.3.0rc.3-1-aarch64.pkg.tar.zst](sdautologin-1.3.0rc.3-1-aarch64.pkg.tar.zst)
- [sdautologin_1.3.0~rc.3-1_amd64.deb](sdautologin_1.3.0~rc.3-1_amd64.deb)
- [sdautologin_1.3.0~rc.3-1_arm64.deb](sdautologin_1.3.0~rc.3-1_arm64.deb)
- [sdautologin_1.3.0~rc.3-1_armhf.deb](sdautologin_1.3.0~rc.3-1_armhf.deb)
- [sdautologin_1.3.0~rc.3-1_i386.deb](sdautologin_1.3.0~rc.3-1_i386.deb)
- [sdautologin_1.3.0~rc.3-1_mips_24kc.ipk](sdautologin_1.3.0~rc.3-1_mips_24kc.ipk)
- [sdautologin_1.3.0~rc.3-1_mipsel_24kc.ipk](sdautologin_1.3.0~rc.3-1_mipsel_24kc.ipk)
- [sdautologin-1.3.0rc.3-1-x86_64.pkg.tar.zst](sdautologin-1.3.0rc.3-1-x86_64.pkg.tar.zst)
- [SDAutoLogin-1.3.0-rc.3-windows-386.zip](SDAutoLogin-1.3.0-rc.3-windows-386.zip)
- [SDAutoLogin-1.3.0-rc.3-windows-amd64.zip](SDAutoLogin-1.3.0-rc.3-windows-amd64.zip)
- [SDAutoLogin-1.3.0-rc.3-windows-arm64.zip](SDAutoLogin-1.3.0-rc.3-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
