# Protecting the repository

**中文速览**：这份文档讲两件只能在 Gitea 网页/API 上做的事 —— 给 `v*` tag 加保护、
给 `main` 加「必须评审」规则；外加推送顺序与出错后的回退。推送本身仍然由人工发起，
CI 只在收到 `v*` tag 时构建、检查并签名。

The repository is `https://git.zqlhub.com/zqlan/SDAutoLogin.git`. Two settings live on the
forge rather than in this tree, and both decide whether a bad release can reach other
machines by accident. This page writes down what to set, how to set it from the command
line, and what to do when a push is refused.

## What to protect, and why

| Setting | Value | What it prevents |
|---|---|---|
| Protected tag `v*` | only the releasing user may create, move or delete | a tag pushed by a mistake or by a compromised account, which CI then builds and signs |
| Protected branch `main` | 1 required approval, dismiss stale approvals, block merge on rejected review | a direct push to the branch every user installs from |
| Status check on `main` | the CI job's context, required | a merge before the build, the tests and the release-signing check have run |

`.gitea/workflows/ci.yml` starts only on `push: tags: ["v*"]`, so **a tag is a release order**:
the workflow builds every target, runs the gate and signs the artefacts. That is why the tag
is the thing to protect first.

## Setting it up in the web UI

1. **Tags** — `Settings → Tags → Protected tags → Add protected tag`
   - Pattern: `v*`
   - Allowed to create/move/delete: only your own account (or a team that contains only you)
   - Leave "Allow anyone to read" on.
2. **Branches** — `Settings → Branches → Add rule`
   - Branch name: `main`
   - Enable **Block direct push** (`enable_push: false`)
   - **Require approvals**: 1, with **dismiss stale approvals** on
   - **Block merge on rejected reviews** on
   - **Require status checks**: add the CI context shown on a finished run
3. Check both rules appear **before** pushing the first tag: a rule added afterwards does not
   protect anything that already exists.

## Setting it up from the command line

With a token that has `write:repository` scope (keep it out of your shell history — read it
from a file or an env var that is not echoed):

```sh
TOKEN=$(cat ~/.config/gitea/token)          # never paste the token into the command line
REPO=zqlan/SDAutoLogin
API=https://git.zqlhub.com/api/v1/repos/$REPO

# Tag protection: pattern v*, only this account may create/move/delete
curl -sS -X POST "$API/tag_protections" \
  -H "Authorization: token $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name_pattern":"v*","whitelist_usernames":["zqlan"],"whitelist_teams":[],"whitelist_users":[]}'

# Branch protection: no direct pushes, one approval, stale approvals dismissed
curl -sS -X POST "$API/branch_protections" \
  -H "Authorization: token $TOKEN" -H 'Content-Type: application/json' \
  -d '{"branch_name":"main","enable_push":false,"required_approvals":1,
       "enable_approvals_whitelist":false,"dismiss_stale_approvals":true,
       "block_on_rejected_reviews":true,"require_signed_commits":false}'

# Read back what is actually in force
curl -sS "$API/tag_protections" -H "Authorization: token $TOKEN"
curl -sS "$API/branch_protections" -H "Authorization: token $TOKEN"
```

`tag_protections` exists in Gitea 1.20 and later. On an older instance the endpoint answers
`404`; use the web UI for tags there, and say so in the release notes rather than assuming
the protection is on. The field is **`name_pattern`**, not `name`: this instance answers
`400 {"message":"name_pattern are empty"}` to the older spelling.

**Applied on this instance (2026-11-06)**: tag protection `v*` exists, id 1, whitelist
`zqlan` — verified by reading the rule back, not by assuming the POST worked.

Branch protection on `main` is **off, by decision (2026-11-09)**: with `enable_push: false`
and one required approval, every change would have to arrive as a pull request approved by a
second person, and this repository has one maintainer. The tag rule already covers the part
that matters: an account that can push to `main` still cannot publish, because a release needs
a `v*` tag and those belong to one account. Turning branch protection on later is a change of
working practice, not a hardening step — the command above is still the one to run, and the
whitelist should then name the releasing account, or nothing will be pushable.

## The release push, in order

```sh
git push origin fix/stty-without-path      # branch first: it creates nothing irreversible
git push origin v1.3.0-rc.1                # then the tag: this is what starts CI
```

Push the branch first on purpose. If the tag push is refused, the branch is already up and
the release can wait; the reverse order leaves a tag pointing at a commit that is not on the
remote, which other machines can fetch and build.

Open the pull request **after** the branch is up and let the tag wait for the merge if you
want `main` to carry the release commit.

## When something is refused

| Symptom | Cause | What to do |
|---|---|---|
| `protected tag` / `does not have permission` on `git push origin vX` | tag protection is on and the pushing account is not on the whitelist | add the account to the whitelist, or push as the account that is listed |
| `remote rejected … protect` on `main` | branch protection blocks direct pushes | push the branch, open a pull request, get the approval |
| Tag exists but points at the wrong commit | the tag was created before the version-bump commit landed | `git tag -d vX && git tag -a vX -m … <commit> && git push --force origin vX` **only if the tag was never fetched by anyone**; otherwise cut the next version instead of moving a published tag |
| CI ran but found no artefacts | the tag was pushed before the tree carried the version | the gate stops it; fix the tree, commit, and push a **new** tag — do not move it |
| `SHA256SUMS.sig` missing after a failed `verify` | a failed `verify` rewrites the list and drops the signature | run `sign` again before `verify`; never publish a directory whose signature step was skipped |

## What stays manual

Nothing in CI creates or moves a tag, and nothing pushes on its own. Releasing is one person
pushing one tag, which is the reason the tag is the protection that matters.
