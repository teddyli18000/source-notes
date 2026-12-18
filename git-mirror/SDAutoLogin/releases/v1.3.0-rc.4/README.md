# v1.3.0-rc.4

### Upgrading

- No setting is renamed and no file moves, so a \`config.json\` written for
  \`1.3.0-rc.3\` is read as it stands.

### Fixed

- The interface language could not be changed on a first run: an empty account list
  fails the whole save, and the language rode on it. It now saves on its own, from
  the file rather than from this run's configuration - which matters, because the
  first cut of it wrote a password given on the command line into \`config.json\`,
  and that is what this release was cut again to correct.
- A field the page can already judge says so where it is, and Save says what is
  wrong instead of failing on the server. Three readings a first round has not
  filled yet are no longer drawn as dashes.
- Six and seven lines of explanation under each numeric field are one line, with
  the rest behind "why".
- The usage block said the settings address was in the log. It is printed to the
  console on purpose, since a one-time token in a file stays on disk.

## Downloads

- [sdautologin-1.3.0-0.1.rc.4.aarch64.rpm](sdautologin-1.3.0-0.1.rc.4.aarch64.rpm)
- [sdautologin-1.3.0-0.1.rc.4.armv7hl.rpm](sdautologin-1.3.0-0.1.rc.4.armv7hl.rpm)
- [sdautologin-1.3.0-0.1.rc.4.i686.rpm](sdautologin-1.3.0-0.1.rc.4.i686.rpm)
- [sdautologin-1.3.0-0.1.rc.4.x86_64.rpm](sdautologin-1.3.0-0.1.rc.4.x86_64.rpm)
- [sdautologin-1.3.0rc.4-1-aarch64.pkg.tar.zst](sdautologin-1.3.0rc.4-1-aarch64.pkg.tar.zst)
- [sdautologin_1.3.0~rc.4-1_amd64.deb](sdautologin_1.3.0~rc.4-1_amd64.deb)
- [sdautologin_1.3.0~rc.4-1_arm64.deb](sdautologin_1.3.0~rc.4-1_arm64.deb)
- [sdautologin_1.3.0~rc.4-1_armhf.deb](sdautologin_1.3.0~rc.4-1_armhf.deb)
- [sdautologin_1.3.0~rc.4-1_i386.deb](sdautologin_1.3.0~rc.4-1_i386.deb)
- [sdautologin_1.3.0~rc.4-1_mips_24kc.ipk](sdautologin_1.3.0~rc.4-1_mips_24kc.ipk)
- [sdautologin_1.3.0~rc.4-1_mipsel_24kc.ipk](sdautologin_1.3.0~rc.4-1_mipsel_24kc.ipk)
- [sdautologin-1.3.0rc.4-1-x86_64.pkg.tar.zst](sdautologin-1.3.0rc.4-1-x86_64.pkg.tar.zst)
- [SDAutoLogin-1.3.0-rc.4-windows-386.zip](SDAutoLogin-1.3.0-rc.4-windows-386.zip)
- [SDAutoLogin-1.3.0-rc.4-windows-amd64.zip](SDAutoLogin-1.3.0-rc.4-windows-amd64.zip)
- [SDAutoLogin-1.3.0-rc.4-windows-arm64.zip](SDAutoLogin-1.3.0-rc.4-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
