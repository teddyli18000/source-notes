# v1.3.3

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

## Downloads

- [sdautologin-1.3.3-1-aarch64.pkg.tar.zst](sdautologin-1.3.3-1-aarch64.pkg.tar.zst)
- [sdautologin-1.3.3-1.aarch64.rpm](sdautologin-1.3.3-1.aarch64.rpm)
- [sdautologin_1.3.3-1_amd64.deb](sdautologin_1.3.3-1_amd64.deb)
- [sdautologin_1.3.3-1_arm64.deb](sdautologin_1.3.3-1_arm64.deb)
- [sdautologin_1.3.3-1_armhf.deb](sdautologin_1.3.3-1_armhf.deb)
- [sdautologin-1.3.3-1.armv7hl.rpm](sdautologin-1.3.3-1.armv7hl.rpm)
- [sdautologin_1.3.3-1_i386.deb](sdautologin_1.3.3-1_i386.deb)
- [sdautologin-1.3.3-1.i686.rpm](sdautologin-1.3.3-1.i686.rpm)
- [sdautologin_1.3.3-1_mips_24kc.ipk](sdautologin_1.3.3-1_mips_24kc.ipk)
- [sdautologin_1.3.3-1_mipsel_24kc.ipk](sdautologin_1.3.3-1_mipsel_24kc.ipk)
- [sdautologin-1.3.3-1-x86_64.pkg.tar.zst](sdautologin-1.3.3-1-x86_64.pkg.tar.zst)
- [sdautologin-1.3.3-1.x86_64.rpm](sdautologin-1.3.3-1.x86_64.rpm)
- [SDAutoLogin-1.3.3-windows-386.zip](SDAutoLogin-1.3.3-windows-386.zip)
- [SDAutoLogin-1.3.3-windows-amd64.zip](SDAutoLogin-1.3.3-windows-amd64.zip)
- [SDAutoLogin-1.3.3-windows-arm64.zip](SDAutoLogin-1.3.3-windows-arm64.zip)
- [SDAutoLogin-app-linux-amd64](SDAutoLogin-app-linux-amd64)
- [SDAutoLogin-app-windows-amd64.exe](SDAutoLogin-app-windows-amd64.exe)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
