# What in `vendor/` is not what `go mod vendor` writes

Everything under `vendor/` is regenerated from the module cache by `go mod vendor`,
with exactly two exceptions, both in `github.com/webview/webview_go`:

| file | line | upstream says | this tree says |
|---|---|---|---|
| `webview.go` | 9 | `pkg-config: gtk+-3.0 webkit2gtk-4.0` | `webkit2gtk-4.1` |
| `libs/mswebview2/include/WebView2.h` | 978 | `#include "EventToken.h"` | `#include "eventtoken.h"` |

Both are deliberate local patches to a dependency that has no release carrying them,
and this file exists so that the tree holds two documented deviations instead of a
silent fork of a third-party module.

Anyone who regenerates the directory has to read this file first: `go mod vendor`
undoes both patches and deletes this file (all three were verified on this tree - see
"Anything that erases these" below).

## 1. `webview.go`: ask pkg-config for webkit2gtk-4.1

**Where**: `vendor/github.com/webview/webview_go/webview.go`, line 9 - the `#cgo`
directive that names the pkg-config modules of the GTK backend.

**The patch**:

```diff
-#cgo linux openbsd freebsd netbsd pkg-config: gtk+-3.0 webkit2gtk-4.0
+#cgo linux openbsd freebsd netbsd pkg-config: gtk+-3.0 webkit2gtk-4.1
```

**Why**: the pinned release - `v0.0.0-20240831120633-6173450d4dd6`, 2024-08-31, the
newest upstream has - asks for `webkit2gtk-4.0`. That library is the libsoup2 one,
and Ubuntu 24.04 (noble), Debian 13 (trixie) and everything after them ship only
`webkit2gtk-4.1` (libsoup3). Without this line the build that carries a window of
its own (`-tags webview`) does not build at all on such a system:

```
# github.com/webview/webview_go
Package webkit2gtk-4.0 was not found in the pkg-config search path.
```

and a binary linked against 4.0 would not start there either, for the same reason.

The forward itself is supported by the vendored header, not invented here:
`libs/webview/include/webview.h` already looks up `libwebkit2gtk-4.1.so` first and
`libwebkit2gtk-4.0.so` second (lines 1418-1419), and every WebKitGTK API the header
uses is the same in the two versions. What is missing upstream is the cgo directive,
not the support.

**Runtime consequence**: this is the first build of the program that is dynamically
linked, because cgo is on. Read off the binary this tree build produced, not guessed:

```
$ ldd dist/SDAutoLogin-app-linux-amd64
        libwebkit2gtk-4.1.so.0 => /usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0
        libgtk-3.so.0          => /usr/lib/x86_64-linux-gnu/libgtk-3.so.0
        libjavascriptcoregtk-4.1.so.0 => /usr/lib/x86_64-linux-gnu/libjavascriptcoregtk-4.1.so.0
        libsoup-3.0.so.0       => /usr/lib/x86_64-linux-gnu/libsoup-3.0.so.0
$ dpkg -S /usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0 /usr/lib/x86_64-linux-gnu/libgtk-3.so.0
libwebkit2gtk-4.1-0:amd64: /usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0
libgtk-3-0t64:amd64: /usr/lib/x86_64-linux-gnu/libgtk-3.so.0
```

So a Linux user of the app build needs:

- `libwebkit2gtk-4.1-0` - `libwebkit2gtk-4.1.so.0`, the web view itself;
- `libgtk-3-0` - `libgtk-3.so.0`, the window. Since the 64-bit `time_t` transition
  (Ubuntu 24.04 and later) the package is named `libgtk-3-0t64` and provides the
  same library, so a dependency line wants "libgtk-3-0 | libgtk-3-0t64";
- `libjavascriptcoregtk-4.1-0` and `libsoup-3.0-0` come in with the first two as
  their own dependencies, so they do not have to be named.

The `-dev` packages (`libwebkit2gtk-4.1-dev`, `libgtk-3-dev`, and `pkg-config`
itself) are what the **build** needs: `go run ./tools/build app` refuses with a
message naming both when pkg-config cannot find them.

## 2. `WebView2.h`: name the event-token header the way mingw-w64 does

**Where**: `vendor/github.com/webview/webview_go/libs/mswebview2/include/WebView2.h`,
line 978 - in the block the generated header calls "header files for imported files",
next to `objidl.h` and `oaidl.h`. It is the only place in `vendor/` that names this
header.

**The patch**:

```diff
-#include "EventToken.h"
+#include "eventtoken.h"
```

**Why**: the Windows SDK ships the header as `EventToken.h`, and the generated
WebView2 headers ask for it in that spelling. A native Windows build resolves it
because NTFS compares file names case-insensitively. The Windows window is not built
on Windows here, though: `go run ./tools/build app-windows` cross compiles it with
mingw-w64, which installs the same interface declaration as `eventtoken.h` - lower
case, and no other spelling of it. Every file system this project builds on outside
Windows compares names exactly, so the include is a file that is not there:

```
In file included from vendor/github.com/webview/webview_go/libs/webview/include/webview.h:2076,
                 from webview.cc:1:
vendor/github.com/webview/webview_go/libs/mswebview2/include/WebView2.h:978:10: fatal error: EventToken.h: No such file or directory
  978 | #include "EventToken.h"
      |          ^~~~~~~~~~~~~~
compilation terminated.
```

**What it does not change**: nothing but the spelling. The declaration comes from
mingw-w64 either way, and the cross build was measured with the patch and without it:
without, it stops at the line above; with, it produces 9,108,992 bytes of
`PE32+ executable for MS Windows (GUI), x86-64`. A Linux or macOS
`go build -tags webview` never reaches this header at all - it belongs to the
WebView2 backend, which only `GOOS=windows` selects.

**What has not been verified here**: a native MSVC build. The reasoning is that the
lower-case name still resolves to the SDK's `EventToken.h` because Windows ignores
case, and that the include keeps its quotes so the search order is unchanged - but
**this team has no MSVC host, so that line has no test behind it**. A report from a
Windows developer building `-tags webview` natively is what would settle it. The
alternative that was measured and removed - a shim header next to the build plus a
`CGO_CXXFLAGS=-I` pointing at it - did work, but made the raw
`go build -tags webview` command work only through `tools/build`: two mechanisms for
one problem, and a build flag that existed to carry one header name.

## Anything that erases these

`go mod vendor`. Verified on this tree, in a copy: the command put line 9 back to
`webkit2gtk-4.0`, line 978 back to `EventToken.h`, and deleted this file (it removes what
it does not generate). Nothing in the compiler notices: no build of the release matrix
carries the `webview` tag, so neither patched line is reached by the cross builds, the
"no tray" builds or the gate, and the loss is silent until someone builds a window.

Three guards in `tools/build/webview_test.go` catch it, and `go run ./tools/build test`
runs all of them:

- `TestTheVendoredWebViewAsksForTheWebKitGTKThatDistributionsShip` - line 9 must
  name `webkit2gtk-4.1` and must not name 4.0;
- `TestTheVendoredWebView2AsksForTheEventTokenHeaderMinGWHas` - line 978 must be
  the lower-case spelling and the capital must be gone. The regression it stops is
  precisely what a regeneration leaves behind: the capital comes back, and
  `go run ./tools/build app-windows` stops inside `vendor/` at a header that is not
  missing on Windows - a build that worked yesterday and fails today, with a message
  from a file nobody edited;
- `TestTheLocalPatchIsDescribedNextToIt` - this file has to be there and to keep
  saying what it says.

To put them back by hand (or in a script) after a regeneration:

```sh
sed -i 's/webkit2gtk-4\.0$/webkit2gtk-4.1/' vendor/github.com/webview/webview_go/webview.go
sed -i 's|#include "EventToken.h"|#include "eventtoken.h"|' \
    vendor/github.com/webview/webview_go/libs/mswebview2/include/WebView2.h
git checkout -- vendor/PATCHES.md   # go mod vendor deleted it
grep -n webkit2gtk vendor/github.com/webview/webview_go/webview.go                        # expect 4.1
grep -n eventtoken vendor/github.com/webview/webview_go/libs/mswebview2/include/WebView2.h # expect lower case
```

## When these patches go away

Each goes when upstream stops needing it:

- the pkg-config line, when a release's cgo directive names `webkit2gtk-4.1`;
- the include, when the generated WebView2 headers ask for `eventtoken.h` (or ask in a
  form mingw-w64 answers) - check after a bump with `grep -n eventtoken` on the
  header.

At that point: bump the pin, `go mod vendor`, delete this file and the guards in
`tools/build/webview_test.go` (and the `webview2Source` constant with them), and check
in that same pass which WebKitGTK and which mingw-w64 the distributions to be supported
ship. Both patches are forwards to the succession of the libraries involved; the day
upstream takes one of them, carrying it here is how this tree would end up asking for
the older of the two.

## Nothing else

No other file under `vendor/` carries a local change. A regeneration does rewrite one
more thing: `libs/mswebview2/include/WebView2.h` comes back with the CRLF line endings
upstream ships, where this tree holds it as LF. That difference is not the patch's and
predates it: it is measured in `docs/audit/06-FOURTH-PASS.md` (F-15), and the
`* text=auto eol=lf` rule in `.gitattributes` does not stop git from reporting the
rewrite.

So `git status -- vendor/` after a `go mod vendor` on a patched tree names exactly
three entries: `WebView2.h` (rewritten line endings, and line 978 reverted),
`webview.go` (line 9 reverted), and this file as deleted.
