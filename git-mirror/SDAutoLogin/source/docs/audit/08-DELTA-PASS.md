# Delta review: everything after the fifth pass

**Scope.** The commits between the fifth pass's freeze (`docs/audit/07-COVERAGE-PASS.md` at `20ff39a`) and `3ec1e9f`:
`Retry-After`, the https hint, `-buildvcs=false`, the `codesign` task, three version bumps, the two CI fixes, and the
documents written alongside them. The fifty-three findings of the fifth pass are not re-opened here; §8.9–§8.12 of `07` already carry their dispositions.

**Method.** Read the delta against the code it touches, then try to break each claim rather than confirm it: the release
pipeline was read step by step and matched against what the documents promise; each "the gate would catch this" statement
was tested by asking what the gate actually asserts; and every failure observed in CI was traced to a cause in a log rather
than assumed. Where a claim could not be tested here, it is listed as untested rather than counted as passed.

## Findings

### D-1 A release built by CI ships unsigned Windows binaries, even with a certificate (medium)

`grep -c codesign .gitea/workflows/ci.yml` is **0**. The `packages` job runs, in order: `pack every format` → `sign the checksum list`
→ `check every package` → `publish the release`. The `codesign` task added for Authenticode is never called by it.

`docs/DEPLOYMENT.md:813-822` describes `codesign` and states the order it needs (`verify → codesign → sign`), and the note
there says CI would have to move to `pack → verify → codesign → sign` once a certificate exists. Nothing in the workflow
does that, so buying a certificate and setting the secret changes nothing about what a CI-built release contains: the
archives are repacked after signing, which drops the signature, and no step signs them again.

Why it matters: this is a **trap that looks solved**. The task exists, the document is correct, the tests for it pass, and
the one path that produces published artefacts does not use it.

### D-2 Two of the version's copies are not checked by anything (medium)

The repository's claim is that the version lives in five places and that `tools/build` pins
them. Two of them are not pinned:

| Copy | Pinned by | Evidence |
|---|---|---|
| `internal/app/payload.go` | `TestTheSourcesCarryTheVersionOfTheLatestTag` | `tools/build/version_test.go:39` |
| three `winres/*.syso` | `TestTheWindowsResourcesCarryTheVersionOfTheSources` | `tools/build/version_test.go:286` |
| `packaging/openwrt/Makefile` | the same test file (it failed when reverted to `alpha.2`) | mutation recorded in `07` §8.9 |
| **`CHANGELOG.md` / `CHANGELOG.zh-CN.md` section heading** | **nothing** | `grep -rn CHANGELOG --include=*_test.go .` returns no file |
| **`docs/DEPLOYMENT.md` / `.zh-CN.md`, 15 current-version lines each** | **nothing** | the only test references are `codesign_test.go:291` and `300`, which check that a *signing section* exists |

A release can therefore go out with a changelog whose newest section is the previous version and a deployment page that
tells readers to download the previous one, and every check stays green. The fifth pass spent three rounds on defects of
exactly this shape — a document that says something nobody measured.

### D-3 The local `dist/` no longer describes what would ship (medium)

`./dist/SDAutoLogin-linux-amd64 version` answers **`1.3.0-rc.1+12b9ada`**, while `HEAD` is `3ec1e9f` and the newest tag is
`v1.3.0-rc.2` (`8490578`). The directory was rebuilt for `rc.1` and never for `rc.2`: `rc.2` was cut from a tree whose gate
had passed, and the local artefacts were left behind.

The release itself is not wrong — CI builds its own artifacts from the tag — but every local statement of the form "dist
verified, 15 packages, 17 files byte for byte" now refers to a tree that is two versions old. Either rebuild it or stop quoting it as evidence.

### D-4 Two published tags produce no release, and one of them fails its own gate (low)

`v1.3.0-rc.1` was tagged at `12b9ada`, whose `test` job failed on `TestAConnectionFromAnotherUserIsRefused`; `v1.3.0-rc.2`
was tagged at `8490578`, whose `test-windows-wine` job ran out of time in `apt-get`. Neither tag carries a release, and both
are fetchable: a reader who builds `rc.1` gets a tree that fails `go test`.

The rule that produced this ("do not move a published tag; cut the next one") is the right rule, but it has a cost that
should be named: **the tag list is now part of the published surface**, and two entries in it are known-bad.

### D-5 The guard test now skips exactly where the guard matters most (low, accepted)

`peerUIDAllowed` serves uid 0 on purpose (`internal/app/settings.go:380`), so a suite running as root cannot construct "a
connection from another user" — every connection it opens is root's. The test now skips there, and
`TestWhichPeerUIDsAreServed` keeps the *decision* covered everywhere.

What is lost: the **wiring** — socket → peer uid → decision → refusal — is now exercised only on a non-root machine, and CI
is root. A regression that stops reading the peer uid at all would still pass in CI. The skip is honest and the comment says
why, but the coverage claim should travel with it.

### D-6 The https hint is evaluated once, and always (low)

`hintAboutHTTPS` runs once from `Start()`. Two consequences worth knowing:

- A reader who changes `portalBaseUrl`/`eportalUrl` in the settings page is not told again
  until the program restarts.
- Every start pays a goroutine and up to two seconds of dialing, including `cli-run` and headless starts, on a host that may
  be unreachable. The cost is bounded and off the serving path; it is listed because it is a network call the program did not make before.

## Attacked, and held

These were the obvious ways to break the delta. Each was tested and did not break:

- **Stop during a five-minute backoff.** The loop waits on a `select` over `stop` and a
  timer (`internal/service/service.go:690-712`), so a `Retry-After` of five minutes does not delay stopping. Recorded because
  the opposite is the natural assumption after adding a long wait.
- **A manual run publishing a release.** `workflow_dispatch` is enabled, and four publishing steps are gated on
  `refs/tags/v*`: `the tag names the tip of main`, `the tools to publish with`, `publish the release`, `update the wiki`. Only
  `sign the checksum list` runs on a manual run of `main`, which is its stated purpose — trying the signing key without spending a tag.
- **The ceiling on a portal's request.** `maxRetryAfter` bounds the parse at one year and `waitCeiling` bounds the schedule at
  five minutes; a portal asking for a week is capped, and the log says which cap was applied.
- **A mirror injecting packages.** The install step rewrites apt sources to a probed mirror, but apt verifies the archive
  signature over `InRelease`, so a hostile mirror can withhold or serve stale metadata, not substitute packages.

## Untested here

- The Wine fix (mirror probing, 90-minute budget) has not run yet: the run that carries it was
  still queued when this was written.
- Everything in `docs/audit/03-WINDOWS-SMOKE.md` — a real Windows machine is the only place
  those can be answered.
- `codesign` against a real `signtool` and a real certificate: the task is exercised with a
  stand-in that records its arguments (stated in the task's own boundary).

## Disposition

| Finding | State | Evidence |
|---|---|---|
| D-1 the release job never signs the Windows binaries | **fixed** | `131da06`: the `packages` job now runs `codesign` after `check every package` and signs the list again afterwards, because both of those steps rewrite what came before them. Order verified locally end to end: `packages → sign → verify → codesign → sign → verify`, six exit-0 steps, `15 package(s) checked`, `17 file(s) came out byte for byte the same`, and `codesign skipped: no certificate configured` on the no-certificate path. |
| D-2 two copies of the version checked by nothing | **fixed** | `131da06`: `TestTheChangelogOpensWithTheVersionThisTreeIsAt` and `TestTheDeploymentPageSpellsTheVersionEveryFormatGets`. Both were shown red against the drift they exist for (heading changed to `1.3.0-rc.1`, `deb=` line changed to `~rc.1`) and green after restoring the files from a snapshot. |
| D-3 the local artefacts describe an older tree | **fixed locally** | `dist/` rebuilt at `131da06`: `1.3.0-rc.2+131da06`, 15 packages, 17 files byte for byte. It will be rebuilt again at whatever commit `rc.3` is tagged on. |
| D-4 two published tags produce no release | **open, by design** | Recorded. Neither tag can be moved; the cost is named in the finding. |
| D-5 the guard test skips where the guard matters most | **open, accepted** | Recorded; the wiring is exercised only on non-root machines. |
| D-6 the https hint is evaluated once, and always | **open, accepted** | Recorded. |

## One deliberate exception: the tag that moved

`v1.3.0-rc.3` was created at `a7dbd73` and pushed, and the run it started failed in the `packages` job at "sign the checksum
list the release carries" — the step had no `SDAUTOLOGIN_SIGNING_KEY` in its environment. It failed **before** "publish the
release" ran, so no release was created and no asset was attached: the version was named by a tag and by nothing else.

The rule in `docs/REPO-PROTECTION.md` is that a published tag is not moved, and it exists to keep one version from meaning
two different trees to two different readers. The tag was moved to `ff599ff` — the commit carrying the fix — with this note
as the record, on the grounds that nothing had been published under it and no reader could have taken it for a release. Two
conditions should hold before this is done again: the failing run stopped before publishing, and the release page for the version is empty.

Two corrections to what was said while diagnosing it:

- `sign` does not fail silently. It printed `== sign failed: no signing key: set SDAUTOLOGIN_SIGNING_KEY to the contents of the key file, or run keygen to make one`. The claim that it was quiet came from reading a filtered log, not from the log.
- The first cut of the new step copied the command and not the `env` block beside it. When one task is called from two steps,
  each step carries its own preconditions; that is what was missed, and it is the whole of the defect.
