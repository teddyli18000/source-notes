package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The version a release is advertised under is the forge's metadata, and nothing
// signs it. The version of the bytes is in the name of the archive inside the
// signed list, so that is the version this program reports: a release labelled one
// version and carrying the archive of another is refused rather than shown under
// the label it chose.
func TestAReleaseLabelledAnotherVersionThanItsSignedListIsNotOffered(t *testing.T) {
	pub, priv := testKey(t)
	// The genuine release of 1.3.0, and a page that labels it 9.9.9.
	published := signedRelease(t, "v1.3.0", "the new program", priv)
	published.tag = "v9.9.9"
	srv := newReleaseStub(t, published)

	got, err := NewClient(srv.URL, "zqlan/SDAutoLogin").check(
		context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), pub)
	t.Logf("check: err=%v Newer=%v Latest=%q", err, got.Newer, got.Latest)
	if err == nil {
		t.Fatalf("a release labelled v9.9.9 and named 1.3.0 in its signed list was offered as %q", got.Latest)
	}
	if !strings.Contains(err.Error(), "v9.9.9") || !strings.Contains(err.Error(), "1.3.0") {
		t.Errorf("error = %q, and it does not name both the label and the signed version", err)
	}
	if got.Newer || got.Latest != "" {
		t.Errorf("the refused release was still offered: Newer=%v Latest=%q", got.Newer, got.Latest)
	}
}

// A release the page lists with nothing behind it has no version anything signs,
// so none is offered, and the line a reader is shown says that rather than looking
// like a check that found nothing to say.
func TestAReleaseWithNoSignedBytesIsNotOffered(t *testing.T) {
	pub, priv := testKey(t)
	published := signedRelease(t, "v1.3.0", "the new program", priv)
	published.NoAssets = true
	srv := newReleaseStub(t, published)

	got, err := NewClient(srv.URL, "zqlan/SDAutoLogin").check(
		context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), pub)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if got.Newer || got.Latest != "" {
		t.Fatalf("a release with nothing to check was offered: Newer=%v Latest=%q", got.Newer, got.Latest)
	}
	if got.Install.Possible {
		t.Error("a release with nothing to check was reported as one this copy could install")
	}
	for _, want := range []string{"carries no bytes", "offered"} {
		if !strings.Contains(got.Describe(), want) {
			t.Errorf("the line shown says %q, and it does not say %q", got.Describe(), want)
		}
	}
}

// A build with no key cannot check a release, so it does not report one either:
// what is on the screen has to be a version a signature names.
func TestAKeylessBuildOffersNoRelease(t *testing.T) {
	_, priv := testKey(t)
	published := signedRelease(t, "v1.3.0", "the new program", priv)
	srv := newReleaseStub(t, published)

	got, err := NewClient(srv.URL, "zqlan/SDAutoLogin").check(
		context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), nil)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if got.Signed || got.Newer || got.Latest != "" {
		t.Fatalf("a build with no key offered %q (signed=%v newer=%v)", got.Latest, got.Signed, got.Newer)
	}
	if !strings.Contains(got.Describe(), "no signing key") {
		t.Errorf("the line shown says %q", got.Describe())
	}
}

// A page that cannot be reached is a look that was never answered; a page that
// answered with something this build cannot check is a look that was answered and
// refused. They are reported differently, and neither one offers a version.
func TestAPageThatCannotBeReachedIsNotOneThatCannotBeChecked(t *testing.T) {
	pub, _ := testKey(t)

	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	silentURL := silent.URL
	silent.Close()
	got, err := NewClient(silentURL, "zqlan/SDAutoLogin").check(
		context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), pub)
	if err == nil {
		t.Fatal("a look at a page that cannot be reached reported a release")
	}
	if got.Newer || got.Latest != "" {
		t.Errorf("the failed look offered %q", got.Latest)
	}

	// Answered, and signed with a key this build does not carry.
	_, otherPriv := testKey(t)
	published := signedRelease(t, "v1.3.0", "the new program", otherPriv)
	elsewhere := newReleaseStub(t, published)
	got, err = NewClient(elsewhere.URL, "zqlan/SDAutoLogin").check(
		context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), pub)
	if err == nil {
		t.Fatal("a release signed with another key was reported as one to offer")
	}
	if !strings.Contains(err.Error(), "not signed by this project") {
		t.Errorf("the refusal of a release signed elsewhere says %q", err)
	}
	if got.Newer || got.Latest != "" {
		t.Errorf("the refused release was offered: %q", got.Latest)
	}
}

// The list is another file the release page names, so a list that cannot be
// fetched is a failure of this look and not a release with nothing in it.
func TestAListThatCannotBeFetchedIsNotAReleaseWithNoBytes(t *testing.T) {
	pub, priv := testKey(t)
	published := signedRelease(t, "v1.3.0", "the new program", priv)
	published.SumsStatus = http.StatusNotFound
	srv := newReleaseStub(t, published)

	got, err := NewClient(srv.URL, "zqlan/SDAutoLogin").check(
		context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), pub)
	if err == nil {
		t.Fatal("a release whose list could not be fetched was offered")
	}
	if !strings.Contains(err.Error(), "SHA256SUMS") || !strings.Contains(err.Error(), "404") {
		t.Errorf("error = %q, and it does not name the file and the status", err)
	}
	if got.Newer || got.Latest != "" {
		t.Errorf("the failed look offered %q", got.Latest)
	}
}

// The version read out of the list comes from the archives in it, and a list that
// names none, or names two versions, says nothing that can be offered.
func TestTheVersionOfAListIsReadFromItsArchives(t *testing.T) {
	v, err := versionIn(Checksums{
		"SDAutoLogin-1.3.0-alpha.1-windows-amd64.zip": "aa",
		"SDAutoLogin-1.3.0-alpha.1-windows-arm64.zip": "bb",
		"sdautologin_1.3.0~alpha.1-1_amd64.deb":       "cc",
	})
	if err != nil {
		t.Fatalf("versionIn: %v", err)
	}
	if v.Tag() != "1.3.0-alpha.1" {
		t.Errorf("versionIn = %q, want 1.3.0-alpha.1", v.Tag())
	}
	if _, err := versionIn(Checksums{"sdautologin_1.3.0-1_amd64.deb": "cc"}); err == nil {
		t.Error("a list naming no archive was read for a version")
	} else if !strings.Contains(err.Error(), "names no archive") {
		t.Errorf("error = %q", err)
	}
	if _, err := versionIn(Checksums{
		"SDAutoLogin-1.3.0-windows-amd64.zip": "aa",
		"SDAutoLogin-1.2.0-windows-amd64.zip": "bb",
	}); err == nil {
		t.Error("a list naming two versions was read for one")
	} else if !strings.Contains(err.Error(), "not the same version") {
		t.Errorf("error = %q", err)
	}
	if _, err := versionIn(Checksums{"SDAutoLogin-nightly-windows-amd64.zip": "aa"}); err == nil {
		t.Error("a list naming an archive whose version cannot be read was accepted")
	}
	// The version read out of the list is the string a check reports, so a list
	// that spells the same version two ways names no one string to report, and
	// reading it would report whichever name the map was walked to first.
	if _, err := versionIn(Checksums{
		"SDAutoLogin-1.3.0-windows-amd64.zip":         "aa",
		"SDAutoLogin-1.3.0+build.5-windows-arm64.zip": "bb",
	}); err == nil {
		t.Error("a list spelling one version two ways was read for one version")
	} else if !strings.Contains(err.Error(), "not the same version") {
		t.Errorf("error = %q", err)
	}
	// A name that is not an archive at all is passed over rather than read.
	if _, ok := archiveVersion("SHA256SUMS"); ok {
		t.Error("a name that is not an archive was read as one")
	}
}

// The version on the screen is the one the signed names spell, whatever the
// release is tagged. A tag is metadata the forge holds and nothing signs, so its
// spelling must not reach the reader: a release tagged with build metadata, a
// shorter or a padded spelling is the release its archives say it is.
func TestTheVersionOfferedIsTheOneTheSignedNamesSpell(t *testing.T) {
	pub, priv := testKey(t)
	for _, tag := range []string{
		"v1.3.0",
		// The spellings the version comparison treats as one version. Each of
		// them is a release of 1.3.0 whose archives are named after that.
		"v1.3.0+urgent.security.fix",
		"v1.3",
		"v1.3.0.0",
		"v01.3.0",
	} {
		t.Run(tag, func(t *testing.T) {
			published := signedRelease(t, "v1.3.0", "the new program", priv)
			published.tag = tag
			srv := newReleaseStub(t, published)

			got, err := NewClient(srv.URL, "zqlan/SDAutoLogin").check(
				context.Background(), Stable, mustParse(t, "v1.2.0"), installTarget(t, "the old program"), pub)
			if err != nil {
				t.Fatalf("check: %v", err)
			}
			if !got.Newer || got.Latest != "1.3.0" {
				t.Fatalf("the release tagged %s was offered as %q (newer=%v), want the 1.3.0 its signed names carry", tag, got.Latest, got.Newer)
			}
			// The line is the whole of what the reader is shown, so the tag's
			// spelling has to be nowhere in it.
			if want := "1.3.0 is available"; got.Describe() != want {
				t.Errorf("the line shown says %q, want %q", got.Describe(), want)
			}
		})
	}
}

// The list names the file to install, and a page that carries no file of that
// name is refused rather than installing the archive its tag names. A re-spelled
// tag is the case this happens in: the page names its asset after the tag, and
// the signature covers a name the page does not hold.
func TestTheArchiveToInstallIsTheOneTheSignedListNames(t *testing.T) {
	pub, priv := testKey(t)
	published := signedRelease(t, "v1.3.0", "the new program", priv)
	published.tag = "v1.3.0+urgent.security.fix"
	srv := newReleaseStub(t, published)
	client := NewClient(srv.URL, "zqlan/SDAutoLogin")
	target := installTarget(t, "the old program")

	got, err := client.check(context.Background(), Stable, mustParse(t, "v1.2.0"), target, pub)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if !got.Newer || got.Latest != "1.3.0" {
		t.Fatalf("the release was reported as %+v, want the 1.3.0 its signed names carry", got)
	}

	// The page's asset table names the archive after the tag, so the file the
	// signed list describes is not in this release.
	_, err = client.install(context.Background(), got.Release, target, pub, mustParse(t, "v1.2.0"))
	if err == nil {
		t.Fatal("an install was made from a file the signed list does not describe")
	}
	if !strings.Contains(err.Error(), "SDAutoLogin-1.3.0-windows-amd64.zip") {
		t.Errorf("error = %q, and it does not name the file the signed list describes", err)
	}
	assertUnchanged(t, target.ExePath, "the old program")
}
