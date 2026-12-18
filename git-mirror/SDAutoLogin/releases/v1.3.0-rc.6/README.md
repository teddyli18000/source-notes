# v1.3.0-rc.6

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

## Downloads

- [sdautologin-1.3.0-0.1.rc.6.aarch64.rpm](sdautologin-1.3.0-0.1.rc.6.aarch64.rpm)
- [sdautologin-1.3.0-0.1.rc.6.armv7hl.rpm](sdautologin-1.3.0-0.1.rc.6.armv7hl.rpm)
- [sdautologin-1.3.0-0.1.rc.6.i686.rpm](sdautologin-1.3.0-0.1.rc.6.i686.rpm)
- [sdautologin-1.3.0-0.1.rc.6.x86_64.rpm](sdautologin-1.3.0-0.1.rc.6.x86_64.rpm)
- [sdautologin-1.3.0rc.6-1-aarch64.pkg.tar.zst](sdautologin-1.3.0rc.6-1-aarch64.pkg.tar.zst)
- [sdautologin_1.3.0~rc.6-1_amd64.deb](sdautologin_1.3.0~rc.6-1_amd64.deb)
- [sdautologin_1.3.0~rc.6-1_arm64.deb](sdautologin_1.3.0~rc.6-1_arm64.deb)
- [sdautologin_1.3.0~rc.6-1_armhf.deb](sdautologin_1.3.0~rc.6-1_armhf.deb)
- [sdautologin_1.3.0~rc.6-1_i386.deb](sdautologin_1.3.0~rc.6-1_i386.deb)
- [sdautologin_1.3.0~rc.6-1_mips_24kc.ipk](sdautologin_1.3.0~rc.6-1_mips_24kc.ipk)
- [sdautologin_1.3.0~rc.6-1_mipsel_24kc.ipk](sdautologin_1.3.0~rc.6-1_mipsel_24kc.ipk)
- [sdautologin-1.3.0rc.6-1-x86_64.pkg.tar.zst](sdautologin-1.3.0rc.6-1-x86_64.pkg.tar.zst)
- [SDAutoLogin-1.3.0-rc.6-windows-386.zip](SDAutoLogin-1.3.0-rc.6-windows-386.zip)
- [SDAutoLogin-1.3.0-rc.6-windows-amd64.zip](SDAutoLogin-1.3.0-rc.6-windows-amd64.zip)
- [SDAutoLogin-1.3.0-rc.6-windows-arm64.zip](SDAutoLogin-1.3.0-rc.6-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
