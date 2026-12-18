package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// forgeStub answers the releases endpoint with the JSON it is given, so the
// client is tested against the shape the forge actually sends.
func forgeStub(t *testing.T, body string) (*Client, *int) {
	t.Helper()
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/api/v1/repos/zqlan/SDAutoLogin/releases" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, "zqlan/SDAutoLogin"), &hits
}

const threeReleases = `[
  {"tag_name":"v1.3.0-alpha.1","prerelease":true,"draft":false,
   "published_at":"2026-10-07T00:00:00Z",
   "assets":[{"name":"SHA256SUMS","size":10,"browser_download_url":"http://x/SHA256SUMS"}]},
  {"tag_name":"v1.2.0","prerelease":false,"draft":false,
   "published_at":"2026-09-24T00:00:00Z","assets":[]},
  {"tag_name":"v1.1.0","prerelease":false,"draft":false,
   "published_at":"2026-08-01T00:00:00Z","assets":[]}
]`

// The stable channel is for the program everyone has, so a pre-release is not
// offered on it even though it is the newest thing there is.
func TestTheStableChannelPassesOverPreReleases(t *testing.T) {
	c, _ := forgeStub(t, threeReleases)
	rel, ok, err := c.Newest(context.Background(), Stable, mustParse(t, "v1.1.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rel.Tag != "v1.2.0" {
		t.Fatalf("got %q (ok=%v), want v1.2.0", rel.Tag, ok)
	}
}

// The channel that allows them takes the newest of any kind.
func TestThePrereleaseChannelTakesTheNewest(t *testing.T) {
	c, _ := forgeStub(t, threeReleases)
	rel, ok, err := c.Newest(context.Background(), Prerelease, mustParse(t, "v1.2.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rel.Tag != "v1.3.0-alpha.1" {
		t.Fatalf("got %q (ok=%v), want v1.3.0-alpha.1", rel.Tag, ok)
	}
}

// Nothing newer is the ordinary answer, and not a failure.
func TestNothingNewerIsNotAFailure(t *testing.T) {
	client, _ := forgeStub(t, threeReleases)
	for _, c := range []struct {
		ch   Channel
		have string
	}{
		{Stable, "v1.2.0"},
		{Stable, "v9.9.9"},
		{Prerelease, "v1.3.0-alpha.1"},
		{Prerelease, "v2.0.0"},
	} {
		rel, ok, err := client.Newest(context.Background(), c.ch, mustParse(t, c.have))
		if err != nil {
			t.Errorf("%s from %s: %v", c.ch, c.have, err)
			continue
		}
		if ok {
			t.Errorf("%s from %s offered %s", c.ch, c.have, rel.Tag)
		}
	}
}

// A tag the program cannot read is passed over rather than compared on a guess,
// which is how a machine would move backwards onto an older release.
func TestATagThatCannotBeReadIsPassedOver(t *testing.T) {
	c, _ := forgeStub(t, `[
	  {"tag_name":"nightly","prerelease":false,"draft":false,"assets":[]},
	  {"tag_name":"v1.2.0","prerelease":false,"draft":false,"assets":[]}
	]`)
	rel, ok, err := c.Newest(context.Background(), Stable, mustParse(t, "v1.1.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rel.Tag != "v1.2.0" {
		t.Fatalf("got %q (ok=%v), want v1.2.0", rel.Tag, ok)
	}
}

// A draft is not published, so nobody is offered it.
func TestADraftIsNotOffered(t *testing.T) {
	c, _ := forgeStub(t, `[
	  {"tag_name":"v2.0.0","prerelease":false,"draft":true,"assets":[]},
	  {"tag_name":"v1.2.0","prerelease":false,"draft":false,"assets":[]}
	]`)
	rel, ok, err := c.Newest(context.Background(), Prerelease, mustParse(t, "v1.1.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rel.Tag != "v1.2.0" {
		t.Fatalf("got %q (ok=%v), want v1.2.0", rel.Tag, ok)
	}
}

// The releases are ordered here rather than taken in the order they arrive: a
// patch to an older release, put out after a newer one, would otherwise be
// offered as an update to it.
func TestTheOrderTheForgeAnsweredInDoesNotDecide(t *testing.T) {
	c, _ := forgeStub(t, `[
	  {"tag_name":"v1.2.1","prerelease":false,"draft":false,"published_at":"2026-10-01T00:00:00Z","assets":[]},
	  {"tag_name":"v1.3.0","prerelease":false,"draft":false,"published_at":"2026-09-01T00:00:00Z","assets":[]}
	]`)
	rel, ok, err := c.Newest(context.Background(), Stable, mustParse(t, "v1.2.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || rel.Tag != "v1.3.0" {
		t.Fatalf("got %q (ok=%v), want v1.3.0, the newer version", rel.Tag, ok)
	}
}

func TestAnAssetIsFoundByName(t *testing.T) {
	c, _ := forgeStub(t, threeReleases)
	rels, err := c.Releases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a, ok := rels[0].Find("SHA256SUMS")
	if !ok || a.Size != 10 || a.URL != "http://x/SHA256SUMS" {
		t.Fatalf("Find = %+v (ok=%v)", a, ok)
	}
	if _, ok := rels[0].Find("nothing"); ok {
		t.Error("Find answered true for an asset that is not there")
	}
}

// An instance that answers with something other than a release list is reported
// as an http status rather than carried into the message, since that body can be
// a page of HTML from a proxy in front of the forge.
func TestARefusedListIsReportedByStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprint(w, "<html><body>502 Bad Gateway</body></html>")
	}))
	t.Cleanup(srv.Close)
	_, err := NewClient(srv.URL, "zqlan/SDAutoLogin").Releases(context.Background())
	if err == nil {
		t.Fatal("no error for a refused list")
	}
	if got := err.Error(); got != "the releases of zqlan/SDAutoLogin answered http 502" {
		t.Errorf("error = %q", got)
	}
}

func TestAChannelThatIsNotOneOfTheTwoIsRefused(t *testing.T) {
	for s, want := range map[string]bool{
		"stable": true, "prerelease": true,
		"": false, "Stable": false, "nightly": false, "beta": false,
	} {
		if got := ValidChannel(s); got != want {
			t.Errorf("ValidChannel(%q) = %v, want %v", s, got, want)
		}
	}
}

// The instance is compared by what it names, not by how the address that names it
// is spelled: a build set to https://forge and a release whose files are named
// https://forge:443 are one forge, and a look that failed on the difference failed
// closed on a release of this project.
func TestADefaultPortSpelledOutIsTheSameInstance(t *testing.T) {
	for _, c := range []struct{ base, raw string }{
		{"https://git.zqlhub.com", "https://git.zqlhub.com:443/SHA256SUMS"},
		{"https://git.zqlhub.com:443", "https://git.zqlhub.com/SHA256SUMS"},
		{"http://127.0.0.1", "http://127.0.0.1:80/a.zip"},
		{"http://127.0.0.1:80", "http://127.0.0.1/a.zip"},
	} {
		if err := checkForgeAddress(c.base, c.raw); err != nil {
			t.Errorf("%s with %s: %v", c.base, c.raw, err)
		}
	}

	// A port that is not the one the scheme already means is another instance, and
	// naming the default port does not make plain http into https.
	for _, c := range []struct{ base, raw string }{
		{"https://git.zqlhub.com", "https://git.zqlhub.com:8443/SHA256SUMS"},
		{"https://git.zqlhub.com", "http://git.zqlhub.com:443/SHA256SUMS"},
		{"http://127.0.0.1:8080", "http://127.0.0.1:8081/a.zip"},
	} {
		if err := checkForgeAddress(c.base, c.raw); err == nil {
			t.Errorf("%s with %s was accepted", c.base, c.raw)
		}
	}
}

// The number of redirects a download may be sent on is a fact about
// checkForgeRedirect, so it is tried: the chain of two reaches the file, and the
// one of three is refused.
func TestADownloadIsSentOnTwiceAndNotThreeTimes(t *testing.T) {
	body := []byte("the archive the digest was made from")
	hop := func(to string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to, http.StatusFound)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/two/0", hop("/two/1"))
	mux.HandleFunc("/two/1", hop("/leaf"))
	mux.HandleFunc("/three/0", hop("/three/1"))
	mux.HandleFunc("/three/1", hop("/three/2"))
	mux.HandleFunc("/three/2", hop("/leaf"))
	mux.HandleFunc("/leaf", func(w http.ResponseWriter, r *http.Request) { w.Write(body) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	got, err := Fetch(context.Background(), srv.URL+"/two/0", sum(body))
	if err != nil {
		t.Fatalf("a download sent on twice was refused: %v", err)
	}
	if string(got) != string(body) {
		t.Errorf("the download is %q", got)
	}
	if _, err := Fetch(context.Background(), srv.URL+"/three/0", sum(body)); err == nil {
		t.Fatal("a download sent on three times was followed to the file")
	} else if !strings.Contains(err.Error(), "sent on more than twice") {
		t.Errorf("error = %q", err)
	}
}
