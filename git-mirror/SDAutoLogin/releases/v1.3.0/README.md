# v1.3.0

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

## Downloads

- [sdautologin-1.3.0-1-aarch64.pkg.tar.zst](sdautologin-1.3.0-1-aarch64.pkg.tar.zst)
- [sdautologin-1.3.0-1.aarch64.rpm](sdautologin-1.3.0-1.aarch64.rpm)
- [sdautologin_1.3.0-1_amd64.deb](sdautologin_1.3.0-1_amd64.deb)
- [sdautologin_1.3.0-1_arm64.deb](sdautologin_1.3.0-1_arm64.deb)
- [sdautologin_1.3.0-1_armhf.deb](sdautologin_1.3.0-1_armhf.deb)
- [sdautologin-1.3.0-1.armv7hl.rpm](sdautologin-1.3.0-1.armv7hl.rpm)
- [sdautologin_1.3.0-1_i386.deb](sdautologin_1.3.0-1_i386.deb)
- [sdautologin-1.3.0-1.i686.rpm](sdautologin-1.3.0-1.i686.rpm)
- [sdautologin_1.3.0-1_mips_24kc.ipk](sdautologin_1.3.0-1_mips_24kc.ipk)
- [sdautologin_1.3.0-1_mipsel_24kc.ipk](sdautologin_1.3.0-1_mipsel_24kc.ipk)
- [sdautologin-1.3.0-1-x86_64.pkg.tar.zst](sdautologin-1.3.0-1-x86_64.pkg.tar.zst)
- [sdautologin-1.3.0-1.x86_64.rpm](sdautologin-1.3.0-1.x86_64.rpm)
- [SDAutoLogin-1.3.0-windows-386.zip](SDAutoLogin-1.3.0-windows-386.zip)
- [SDAutoLogin-1.3.0-windows-amd64.zip](SDAutoLogin-1.3.0-windows-amd64.zip)
- [SDAutoLogin-1.3.0-windows-arm64.zip](SDAutoLogin-1.3.0-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
