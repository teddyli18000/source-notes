package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"sdautologin/internal/config"
	"sdautologin/internal/portal"
)

// probeConfig is a configuration whose only probe address is url.
func probeConfig(t *testing.T, url string) *config.Config {
	t.Helper()

	cfg, err := config.LoadConfig(t.TempDir() + "/config.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ProbeURLs = []string{url}
	cfg.HTTPTimeoutSeconds = 5
	return cfg
}

// TestACustomProbeAddressAnsweringAnOrdinaryPageIsReachable covers the branch
// every address the reader adds takes: a probe that is not the 204 one, not the
// Windows captive-portal text and not baidu.com is judged by what its body looks
// like. A page with no portal marker in it is the Internet; a page that names the
// portal is an interception wearing a 200.
//
// Both halves are here because one of them alone is passed by a judgement that
// always answers the same thing: a looksLikePortal that is always true reads
// every custom address as an interception, and one that is always false reads a
// portal page as the Internet. The reader sees either as the wrong line in the
// status strip, and nothing in the portal package fails over it.
func TestACustomProbeAddressAnsweringAnOrdinaryPageIsReachable(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"an ordinary page", "<html><body>hello</body></html>", true},
		{"a portal page wearing a 200", "<html><script>var wlan_user_ip=\"10.0.0.2\";</script>Dr.COM</html>", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(c.body))
			}))
			defer server.Close()

			client := portal.NewClient(probeConfig(t, server.URL))
			if got := client.ProbeInternet(); got != c.want {
				t.Errorf("a custom probe address answering %q is reported reachable=%v, want %v", c.body, got, c.want)
			}
		})
	}
}
