# v1.3.2

### Changed

- The mark is a carrot in a round seal with two arcs of signal, instead of a padlock:
  the seal is the shape the tray, the window and Explorer have shown, and the carrot is
  what this repository is called. The tray icon, the settings page and the Windows
  resource all come from the same drawing code, so they changed together.

### Fixed

- The icon's edges carried coloured fringes: the downscaler stored un-premultiplied
  colour, so a rim pixel at alpha 15 decoded as rgb(187,34,204). Long arcs were also
  drawn as dots above 128 px, because the arc stepped a fixed half degree.

## Downloads

- [sdautologin-1.3.2-1-aarch64.pkg.tar.zst](sdautologin-1.3.2-1-aarch64.pkg.tar.zst)
- [sdautologin-1.3.2-1.aarch64.rpm](sdautologin-1.3.2-1.aarch64.rpm)
- [sdautologin_1.3.2-1_amd64.deb](sdautologin_1.3.2-1_amd64.deb)
- [sdautologin_1.3.2-1_arm64.deb](sdautologin_1.3.2-1_arm64.deb)
- [sdautologin_1.3.2-1_armhf.deb](sdautologin_1.3.2-1_armhf.deb)
- [sdautologin-1.3.2-1.armv7hl.rpm](sdautologin-1.3.2-1.armv7hl.rpm)
- [sdautologin_1.3.2-1_i386.deb](sdautologin_1.3.2-1_i386.deb)
- [sdautologin-1.3.2-1.i686.rpm](sdautologin-1.3.2-1.i686.rpm)
- [sdautologin_1.3.2-1_mips_24kc.ipk](sdautologin_1.3.2-1_mips_24kc.ipk)
- [sdautologin_1.3.2-1_mipsel_24kc.ipk](sdautologin_1.3.2-1_mipsel_24kc.ipk)
- [sdautologin-1.3.2-1-x86_64.pkg.tar.zst](sdautologin-1.3.2-1-x86_64.pkg.tar.zst)
- [sdautologin-1.3.2-1.x86_64.rpm](sdautologin-1.3.2-1.x86_64.rpm)
- [SDAutoLogin-1.3.2-windows-386.zip](SDAutoLogin-1.3.2-windows-386.zip)
- [SDAutoLogin-1.3.2-windows-amd64.zip](SDAutoLogin-1.3.2-windows-amd64.zip)
- [SDAutoLogin-1.3.2-windows-arm64.zip](SDAutoLogin-1.3.2-windows-arm64.zip)
- [SHA256SUMS](SHA256SUMS)
- [SHA256SUMS.sig](SHA256SUMS.sig)
