# v1.3.4

### Fixed

- The two window builds shipped in 1.3.3 sat beside the packages and outside
  \`SHA256SUMS\`, so a machine that downloaded one had nothing to check it against.
  They are staged into \`dist/packages\` before the list is written, so the list, its
  signature, \`verify\` and \`sha256sum -c\` all cover the same seventeen files. The
  fifteen packages are unchanged.
- The sign step printed the checksum list's length beside the signature's name: a
  98 byte signature was reported as 1680 bytes, which is the shape a truncated
  signature would also have taken.

## Downloads

- [sdautologin-1.3.4-1-aarch64.pkg.tar.zst](sdautologin-1.3.4-1-aarch64.pkg.tar.zst)
- [sdautologin-1.3.4-1.aarch64.rpm](sdautologin-1.3.4-1.aarch64.rpm)
- [sdautologin_1.3.4-1_amd64.deb](sdautologin_1.3.4-1_amd64.deb)
- [sdautologin_1.3.4-1_arm64.deb](sdautologin_1.3.4-1_arm64.deb)
- [sdautologin_1.3.4-1_armhf.deb](sdautologin_1.3.4-1_armhf.deb)
- [sdautologin-1.3.4-1.armv7hl.rpm](sdautologin-1.3.4-1.armv7hl.rpm)
- [sdautologin_1.3.4-1_i386.deb](sdautologin_1.3.4-1_i386.deb)
- [sdautologin-1.3.4-1.i686.rpm](sdautologin-1.3.4-1.i686.rpm)
- [sdautologin_1.3.4-1_mips_24kc.ipk](sdautologin_1.3.4-1_mips_24kc.ipk)
- [sdautologin_1.3.4-1_mipsel_24kc.ipk](sdautologin_1.3.4-1_mipsel_24kc.ipk)
- [sdautologin-1.3.4-1-x86_64.pkg.tar.zst](sdautologin-1.3.4-1-x86_64.pkg.tar.zst)
- [sdautologin-1.3.4-1.x86_64.rpm](sdautologin-1.3.4-1.x86_64.rpm)
- [SDAutoLogin-1.3.4-windows-386.zip](SDAutoLogin-1.3.4-windows-386.zip)
- [SDAutoLogin-1.3.4-windows-amd64.zip](SDAutoLogin-1.3.4-windows-amd64.zip)
- [SDAutoLogin-1.3.4-windows-arm64.zip](SDAutoLogin-1.3.4-windows-arm64.zip)
- [SDAutoLogin-app-linux-amd64](SDAutoLogin-app-linux-amd64)
- [SDAutoLogin-app-windows-amd64.exe](SDAutoLogin-app-windows-amd64.exe)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
