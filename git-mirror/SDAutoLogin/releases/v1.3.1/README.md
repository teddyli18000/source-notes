# v1.3.1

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

## Downloads

- [sdautologin-1.3.1-1-aarch64.pkg.tar.zst](sdautologin-1.3.1-1-aarch64.pkg.tar.zst)
- [sdautologin-1.3.1-1.aarch64.rpm](sdautologin-1.3.1-1.aarch64.rpm)
- [sdautologin_1.3.1-1_amd64.deb](sdautologin_1.3.1-1_amd64.deb)
- [sdautologin_1.3.1-1_arm64.deb](sdautologin_1.3.1-1_arm64.deb)
- [sdautologin_1.3.1-1_armhf.deb](sdautologin_1.3.1-1_armhf.deb)
- [sdautologin-1.3.1-1.armv7hl.rpm](sdautologin-1.3.1-1.armv7hl.rpm)
- [sdautologin_1.3.1-1_i386.deb](sdautologin_1.3.1-1_i386.deb)
- [sdautologin-1.3.1-1.i686.rpm](sdautologin-1.3.1-1.i686.rpm)
- [sdautologin_1.3.1-1_mips_24kc.ipk](sdautologin_1.3.1-1_mips_24kc.ipk)
- [sdautologin_1.3.1-1_mipsel_24kc.ipk](sdautologin_1.3.1-1_mipsel_24kc.ipk)
- [sdautologin-1.3.1-1-x86_64.pkg.tar.zst](sdautologin-1.3.1-1-x86_64.pkg.tar.zst)
- [sdautologin-1.3.1-1.x86_64.rpm](sdautologin-1.3.1-1.x86_64.rpm)
- [SDAutoLogin-1.3.1-windows-386.zip](SDAutoLogin-1.3.1-windows-386.zip)
- [SDAutoLogin-1.3.1-windows-amd64.zip](SDAutoLogin-1.3.1-windows-amd64.zip)
- [SDAutoLogin-1.3.1-windows-arm64.zip](SDAutoLogin-1.3.1-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
