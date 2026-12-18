package update

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
)

// listTimeout and sumsTimeout bound the two small requests a check makes. They
// are separate from the archives, which take minutes.
const (
	listTimeout = 30 * time.Second
	sumsTimeout = 30 * time.Second
	// maxSmallBytes bounds the checksum list and its signature: the list is
	// about 1.5 KiB and the signature under 100 bytes, so anything near this is
	// not one of them.
	maxSmallBytes = 64 << 10
)

// Check is what one look for a newer release found.
type Check struct {
	// Current is the version this program is, and Latest the version it could
	// move to, in the spelling the signed names of the release carry. Latest is
	// empty when there is nothing newer.
	Current string
	Latest  string
	Channel Channel
	// Newer is whether a release this channel allows is ahead of this program.
	Newer bool
	// Release is what was found, for the notes and the assets.
	Release Release
	// Install is whether this copy could put the release in place. A check on a
	// package install finds the release and cannot install it, which is the
	// ordinary answer there and not a failure.
	Install Install
	// Signed is whether this build can check what it downloads. It is false
	// until a signing key has been made, and nothing is installed while it is.
	Signed bool
	// Problem says why a release the page listed is not reported as one that is
	// available, when the reason is the release rather than this copy: a release
	// that carries no checksum list, so no version of it is signed, or a build
	// with no key to read a list with. It is empty in the two ordinary cases,
	// nothing newer and a release this copy can take.
	Problem string
}

// Describe is the one line the log and the interface show.
//
// Whether there is anything newer is read first. A build that cannot install
// what it finds still has to say what it found: with the missing key first, a
// build carrying no key announced the version it had as the newest release
// while the release it had just found went unmentioned.
func (c Check) Describe() string {
	switch {
	case c.Problem != "":
		return c.Problem
	case !c.Newer:
		return fmt.Sprintf("%s is the newest release on the %s channel", c.Current, c.Channel)
	case !c.Signed:
		return fmt.Sprintf("%s is available; this build carries no signing key, so it will not install it", c.Latest)
	case !c.Install.Possible:
		return fmt.Sprintf("%s is available, and this copy cannot install it: %s", c.Latest, c.Install.Reason)
	default:
		return fmt.Sprintf("%s is available", c.Latest)
	}
}

// Check looks for a newer release on a channel. It reads and reports; nothing
// is downloaded or installed here.
func (c *Client) Check(ctx context.Context, ch Channel, current Version, t Target) (Check, error) {
	// A build with no key made yet has nothing to check a release with. That is a
	// fact about this build and not a failure of the look, so it is carried on as
	// "nothing can be checked" rather than returned: a look that cannot reach the
	// page at all has to be able to say that instead.
	pub, err := c.verifyKey()
	if err != nil {
		pub = nil
	}
	return c.check(ctx, ch, current, t, pub)
}

// verifyKey is the key a release is checked against: the one this build carries,
// unless the client was handed another one. See Client.VerifyKey.
func (c *Client) verifyKey() (ed25519.PublicKey, error) {
	if c.VerifyKey != nil {
		return c.VerifyKey, nil
	}
	return PublicKeyBytes()
}

// check is Check with the key in place named, so a test can drive the whole chain
// with a key of its own. A nil key is a build that carries none, and then there is
// nothing a release could be checked against.
func (c *Client) check(ctx context.Context, ch Channel, current Version, t Target, pub ed25519.PublicKey) (Check, error) {
	out := Check{
		Current: current.Tag(),
		Channel: ch,
		Install: SelfInstall(t),
		Signed:  pub != nil,
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	rel, ok, err := c.Newest(ctx, ch, current)
	if err != nil {
		return out, err
	}
	if !ok {
		return out, nil
	}

	// The version a release is advertised under is metadata the forge holds and
	// nothing signs. The version of the bytes is in the name of the archive in the
	// list the signature covers, so that name is what is reported here: what the
	// reader is offered is a version a signature names.
	listed, answered, err := c.checkedVersion(ctx, rel, pub)
	if err != nil {
		return out, err
	}
	if !answered {
		out.Problem = uncheckedReason(pub)
		out.Install = Install{Reason: out.Problem}
		return out, nil
	}
	// The tag is read for the version it claims and held against the one the
	// signed names carry: a release whose tag and list disagree is no release of
	// either version, and is refused with both named. It is only a gate, and it
	// stays one that compares versions rather than spellings, since one release
	// may spell its version more than one way - a build metadata suffix, a
	// trailing zero, the v in front - and refusing those would refuse releases
	// that were packed and signed by this project. That is exactly why the tag
	// is not what is reported below: a difference the reader could not act on
	// has no place on the screen, so what is offered is a version the signature
	// names, spelled the way the signed names spell it, and the tag reaches the
	// reader only as the second version in a refusal.
	declared, err := ParseVersion(rel.Tag)
	if err != nil {
		return out, fmt.Errorf("the release does not name a version: %w", err)
	}
	if listed.Compare(declared) != 0 {
		return out, fmt.Errorf("the release is labelled %s, and the signed list names %s: the file and the version do not agree", rel.Tag, listed.Tag())
	}
	out.Newer = true
	out.Release = rel
	out.Latest = listed.Tag()
	return out, nil
}

// uncheckedReason is what a look says when the page listed a release that holds
// nothing this build can check: the release carries no files to check, or this
// build carries no key to check one with. Neither is a version this program puts
// on the screen as one that is available.
func uncheckedReason(pub ed25519.PublicKey) string {
	if pub == nil {
		return "this build carries no signing key, so a release the page lists cannot be checked, and none is offered"
	}
	return "the newest release carries no bytes this build can check, so none of it is offered"
}

// checkedVersion reads the version of a release out of the bytes the page cannot
// write.
//
// answered is false when the release carries no checksum list at all, which is a
// page that lists a tag with no files behind it. That is neither a failed look nor
// a release: a version nothing signs is a version anyone on the way may have
// written, so it is reported as nothing offered rather than as a warning.
func (c *Client) checkedVersion(ctx context.Context, rel Release, pub ed25519.PublicKey) (Version, bool, error) {
	if pub == nil {
		return Version{}, false, nil
	}
	sumsAsset, ok := rel.Find("SHA256SUMS")
	if !ok {
		return Version{}, false, nil
	}
	sigAsset, ok := rel.Find("SHA256SUMS" + SignatureSuffix)
	if !ok {
		return Version{}, false, fmt.Errorf("the release carries no SHA256SUMS%s, so nothing in it can be checked", SignatureSuffix)
	}
	// The list and its signature are fetched from the addresses the release names,
	// and nothing signs an address, so each is checked before anything is asked of
	// it - the same check the install makes.
	for _, asset := range []Asset{sumsAsset, sigAsset} {
		if err := checkForgeAddress(c.Base, asset.URL); err != nil {
			return Version{}, false, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, sumsTimeout)
	defer cancel()
	sums, err := fetchSmall(ctx, sumsAsset.URL)
	if err != nil {
		return Version{}, false, err
	}
	sig, err := fetchSmall(ctx, sigAsset.URL)
	if err != nil {
		return Version{}, false, err
	}
	if err := VerifySignature(pub, sums, string(sig)); err != nil {
		return Version{}, false, fmt.Errorf("the release is not signed by this project: %w", err)
	}
	list, err := ParseChecksums(sums)
	if err != nil {
		return Version{}, false, err
	}
	v, err := versionIn(list)
	if err != nil {
		return Version{}, false, err
	}
	return v, true, nil
}

// BuildVersion is the version this build is, in the spelling of a tag without
// its v. The linker writes it from the tag the tree was at, next to the version
// the program reports, since this package cannot read the one internal/app
// holds. A build that was not linked with it does not know whether a release
// moves it forwards, and it installs nothing rather than guess.
var BuildVersion string

// RunningVersion is the version of the copy that is running.
func RunningVersion() (Version, error) {
	text := strings.TrimSpace(BuildVersion)
	if text == "" {
		return Version{}, errors.New("this build was not linked with the version it is, so it cannot tell whether a release is newer")
	}
	v, err := ParseVersion(text)
	if err != nil {
		return Version{}, fmt.Errorf("this build was linked with a version it cannot read: %w", err)
	}
	return v, nil
}

// Install downloads the release a check found and puts it in place of the
// program at exePath. It returns the path of the new program.
//
// The order matters and is the whole of the security here: the signature over
// SHA256SUMS is checked first, so the list of digests is known to be the one
// this project published; the signed list then names the archive to install and
// the version that archive is, so neither the version a release claims nor the
// file it offers can be taken on trust. Nothing is written over the program
// until all of that holds, and never to a version older than the one in place.
func (c *Client) Install(parent context.Context, rel Release, t Target) (string, error) {
	pub, err := c.verifyKey()
	if err != nil {
		return "", err
	}
	current, err := RunningVersion()
	if err != nil {
		return "", err
	}
	return c.install(parent, rel, t, pub, current)
}

// install is Install with the key and the version in place named, so a test can
// sign a release with a key of its own and say what the copy being replaced is.
func (c *Client) install(parent context.Context, rel Release, t Target, pub ed25519.PublicKey, current Version) (string, error) {
	install := SelfInstall(t)
	if !install.Possible {
		return "", fmt.Errorf("%s", install.Reason)
	}
	if current.Tag() == "" {
		return "", errors.New("no version is in place to hold the release against")
	}
	// Nothing signs the tag, so it is not what decides which file is installed.
	// It is read for the version it claims, and that version is held against the
	// signed list below.
	declared, err := ParseVersion(rel.Tag)
	if err != nil {
		return "", fmt.Errorf("the release does not name a version: %w", err)
	}

	sumsAsset, ok := rel.Find("SHA256SUMS")
	if !ok {
		return "", fmt.Errorf("the release carries no SHA256SUMS")
	}
	sigAsset, ok := rel.Find("SHA256SUMS" + SignatureSuffix)
	if !ok {
		return "", fmt.Errorf("the release carries no SHA256SUMS%s, so there is nothing to check it against", SignatureSuffix)
	}

	// The two small files are read under one deadline of their own. The archive
	// below is fetched from the context the caller gave, which is not this one:
	// a cancelled deadline here would otherwise stop a download that has
	// minutes of its own to run.
	//
	// Every address is checked first: the release metadata names the host each
	// file comes from, and nothing signs that.
	for _, asset := range []Asset{sumsAsset, sigAsset} {
		if err := checkForgeAddress(c.Base, asset.URL); err != nil {
			return "", err
		}
	}
	sumsCtx, cancel := context.WithTimeout(parent, sumsTimeout)
	sums, err := fetchSmall(sumsCtx, sumsAsset.URL)
	if err != nil {
		cancel()
		return "", err
	}
	sig, err := fetchSmall(sumsCtx, sigAsset.URL)
	cancel()
	if err != nil {
		return "", err
	}
	if err := VerifySignature(pub, sums, string(sig)); err != nil {
		return "", fmt.Errorf("the release is not signed by this project: %w", err)
	}

	sumsList, err := ParseChecksums(sums)
	if err != nil {
		return "", err
	}

	// The name in the signed list is what decides which file is installed: it is
	// covered by the signature, while the name the tag would give is not. The
	// version in it is held against the version the release claims and against
	// the copy in place, so a release can neither label itself a version the
	// signed list does not name nor move a machine backwards onto an older one.
	name, listed, err := archiveIn(sumsList, t.GOOS, t.GOARCH)
	if err != nil {
		return "", err
	}
	if listed.Compare(declared) != 0 {
		return "", fmt.Errorf("the release is labelled %s, and the signed list names %s: the file and the version do not agree", rel.Tag, name)
	}
	if !listed.NewerThan(current) {
		return "", fmt.Errorf("the signed list is for %s and %s is in place: an update never goes backwards", name, current.Tag())
	}
	want, ok := sumsList.Sum(name)
	if !ok {
		return "", fmt.Errorf("the signed list does not name %s", name)
	}
	asset, ok := rel.Find(name)
	if !ok {
		return "", fmt.Errorf("the release carries no %s", name)
	}
	if err := checkForgeAddress(c.Base, asset.URL); err != nil {
		return "", err
	}

	archive, err := Fetch(parent, asset.URL, want)
	if err != nil {
		return "", err
	}
	program, err := UnpackProgram(archive)
	if err != nil {
		return "", err
	}
	if err := Replace(t.ExePath, program); err != nil {
		return "", err
	}
	return t.ExePath, nil
}

// fetchSmall reads one of the two small files a release carries: the checksum
// list and its signature.
func fetchSmall(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered http %d", path.Base(url), resp.StatusCode)
	}
	// Far more than either file holds, and a wrong address does not get to fill
	// memory. Hitting the bound is a failure rather than a short read.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSmallBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSmallBytes {
		return nil, fmt.Errorf("%s is larger than either of the two files it could be", path.Base(url))
	}
	return data, nil
}
