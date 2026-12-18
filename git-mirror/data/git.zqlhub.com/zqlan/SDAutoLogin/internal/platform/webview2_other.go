//go:build !windows

package platform

// webView2RuntimeMissing is false everywhere the web view is part of the system:
// WebKitGTK is linked into the program on Linux and WKWebView ships with macOS, so
// neither can be missing while the program runs. Windows is the one system that
// installs its web view separately, which is the only place the question is worth
// asking.
func webView2RuntimeMissing() bool { return false }
