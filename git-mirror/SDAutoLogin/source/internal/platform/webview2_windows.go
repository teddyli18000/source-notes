//go:build windows

package platform

import (
	"runtime"

	"golang.org/x/sys/windows/registry"
)

// webView2RuntimeMissing reports whether Windows is missing the runtime this
// program's web view needs: WebView2 is an installation of its own, so a machine
// every other program works on can have none of it.
//
// Both views of the registry are asked, because WebView2 installs per machine and
// per user and either one is enough for the web view to start. The 32 bit view is the
// one the web view itself reads, whatever the architecture of this program is;
// asking the same question of the same place is what keeps "there is no runtime" a
// fact rather than a guess.
func webView2RuntimeMissing() bool {
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		if webView2InstalledUnder(root) {
			return false
		}
	}
	return true
}

// webView2InstalledUnder asks one of the two places a runtime can be installed
// whether it holds one this program can start: a folder the web view accepts, and
// the file it will load actually on disk.
func webView2InstalledUnder(root registry.Key) bool {
	key, err := registry.OpenKey(root, webView2ClientStateKey,
		registry.QUERY_VALUE|registry.WOW64_32KEY)
	if err != nil {
		return false
	}
	defer func() { _ = key.Close() }()

	runtimeRoot, _, err := key.GetStringValue(webView2RuntimeValue)
	if err != nil || !webView2RuntimeFolderUsable(runtimeRoot) {
		return false
	}
	loader := webView2LoaderPath(runtimeRoot, runtime.GOARCH)
	return loader != "" && isFile(loader)
}
