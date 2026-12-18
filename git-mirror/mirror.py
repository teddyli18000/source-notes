"""Import public Git trees without checking out or running upstream files."""
import hashlib
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.parse import quote, urlsplit

import requests

TOKEN = os.environ.pop("GH_TOKEN", "")
ROOT = "git-mirror"
CHUNK = 90 * 1024 * 1024
TEMPLATE = "<!-- 每行填写一个公开 HTTPS 仓库地址，保存后开始镜像。 -->"


def git(*args, data=None, auth=False):
    command = ["git"]
    if auth and TOKEN:
        import base64
        key = base64.b64encode(f"x-access-token:{TOKEN}".encode()).decode()
        command += ["-c", "http.https://github.com/.extraheader=Authorization: Basic " + key]
    return subprocess.check_output(command + list(args), input=data).decode().strip()


def identity(line):
    url = urlsplit(line.strip())
    path = url.path.rstrip("/").removesuffix(".git")
    if (url.scheme != "https" or url.query or url.fragment
            or not re.fullmatch(r"[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}", url.netloc)
            or not re.fullmatch(r"(/[A-Za-z0-9_.~-]+){2,}", path)
            or any(p.lower() in (".", "..", ".git") for p in path.split("/"))):
        raise ValueError("expected a public HTTPS Git repository URL")
    if url.hostname == "github.com":
        path = path.lower()
        if path.count("/") != 2 or path == "/teddyli18000/source-notes":
            raise ValueError("invalid or recursive source")
    return url.hostname + path


def get(url, stream=False):
    headers = {}
    if TOKEN and url.startswith("https://api.github.com/"):
        headers["Authorization"] = "Bearer " + TOKEN
    response = requests.get(url, headers=headers, timeout=60, stream=stream)
    response.raise_for_status()
    return response


def pages(url):
    while url:
        result = get(url)
        yield from result.json()
        url = result.links.get("next", {}).get("url")


def details(key):
    host, path = key.split("/", 1)
    github = host == "github.com"
    lab = host == "gitlab.com"
    if github:
        api = "https://api.github.com/repos/" + path
    elif lab:
        api = "https://gitlab.com/api/v4/projects/" + quote(path, safe="")
    else:
        api = f"https://{host}/api/v1/repos/{path}"
    try:
        response = get(api)
        info = response.json()
    except (requests.HTTPError, requests.JSONDecodeError) as exc:
        if github or lab or (isinstance(exc, requests.HTTPError) and exc.response.status_code != 404):
            raise
        refs = git("ls-remote", "--symref", "https://" + key, "HEAD")
        branch = re.search(r"^ref: refs/heads/(.+)\tHEAD", refs)[1]
        return dict(default_branch=branch, metadata="Git only"), []
    if info.get("private") or info.get("visibility", "public") != "public":
        raise ValueError("non-public repository")
    fields = ("id", "name", "full_name", "path_with_namespace", "description",
              "homepage", "website", "web_url", "html_url", "topics", "license",
              "default_branch", "archived", "created_at", "language", "owner")
    repo = {k: info[k] for k in fields if k in info}
    releases = []
    for release in pages(api + "/releases?per_page=100" if github or lab else api + "/releases?limit=50"):
        if release.get("draft"):
            continue
        if github:
            release["assets"] = list(pages(release["assets_url"] + "?per_page=100"))
        assets = release["assets"]["links"] if lab else release["assets"]
        for asset in assets:
            asset.pop("download_count", None)
        release.pop("reactions", None)
        releases.append(release)
    return repo, releases


def encode(value):
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n").encode()


def put(path, data):
    oid = git("hash-object", "-w", "--stdin", data=data)
    git("update-index", "--add", "--cacheinfo", "100644", oid, path)


def attachment(prefix, asset):
    url = asset.get("browser_download_url") or asset["url"]
    if not url.startswith("https://"):
        raise ValueError("expected HTTPS asset")
    name = quote(asset["name"], safe="")
    if name in ("", ".", "..", ".git"):
        raise ValueError("invalid asset name")
    base = f"{prefix}/{asset['id']}/{name}"
    digest = hashlib.sha256()
    size = 0
    files = []
    with get(url, stream=True) as response:
        for i, block in enumerate(response.iter_content(CHUNK)):
            digest.update(block)
            size += len(block)
            target = base if i == 0 else base + f".part{i:05}"
            put(target, block)
            files.append(target)
    if not files:
        put(base, b"")
        files.append(base)
    checksum = "sha256:" + digest.hexdigest()
    if size != asset.get("size", size) or asset.get("digest") not in (None, "", checksum):
        raise ValueError("asset size or digest mismatch")
    return dict(files=files, size=size, digest=checksum)


def snapshot(key):
    src = "https://" + key
    tree = f"{ROOT}/data/{key}"
    meta = f"{ROOT}/meta/{key}"
    for name in git("ls-tree", "-r", "--name-only", "HEAD", "--", ROOT + "/meta").splitlines():
        if name.endswith("/snapshot.json") and not re.search(r"/assets/[^/]+/\d+/snapshot.json$", name):
            other = name.removesuffix("/snapshot.json")
            if other.startswith(meta + "/") or meta.startswith(other + "/"):
                raise ValueError("overlapping mirror paths")
    repo, releases = details(key)
    if repo.get("metadata") and git("ls-tree", "HEAD", "--", meta):
        if not json.loads(git("show", f"HEAD:{meta}/repository.json")).get("metadata"):
            raise ValueError("lost metadata API")
    branch = repo["default_branch"]
    git("check-ref-format", "refs/heads/" + branch)
    git("-c", "protocol.allow=never", "-c", "protocol.https.allow=always",
        "fetch", "--no-tags", "--no-recurse-submodules", "--depth=1",
        src if repo.get("metadata") else src + ".git", "refs/heads/" + branch)
    commit = git("rev-parse", "FETCH_HEAD")
    previous = git("ls-tree", "HEAD", "--", meta)
    stamp = meta + "/snapshot.json"
    record = dict(url=src, branch=branch, commit=commit)
    if previous:
        old = json.loads(git("show", "HEAD:" + stamp))
        if (key.startswith("github.com/") and all(old[k] == v for k, v in record.items())
                and json.loads(git("show", f"HEAD:{meta}/repository.json")) == repo
                and json.loads(git("show", f"HEAD:{meta}/releases.json")) == releases
                and all(a.get("digest") for release in releases for a in release["assets"])):
            return "unchanged"
    git("read-tree", "HEAD")
    tracked = subprocess.check_output(["git", "ls-files", "-z", "--", tree, meta])
    git("update-index", "--force-remove", "-z", "--stdin", data=tracked)
    git("read-tree", "--prefix=" + tree + "/", commit)
    put(meta + "/repository.json", encode(repo))
    put(meta + "/releases.json", encode(releases))
    manifest = []
    for release in releases:
        assets = release["assets"]
        if isinstance(assets, dict):
            assets = assets["links"]
        rid = release.get("id") or quote(release["tag_name"], safe="")
        for asset in assets:
            manifest.append(attachment(f"{meta}/assets/{rid}", asset))
    put(meta + "/assets.json", encode(manifest))
    if previous:
        if all(old[k] == v for k, v in record.items()):
            put(stamp, encode(old))
            if git("write-tree") == git("rev-parse", "HEAD^{tree}"):
                return "unchanged"
    put(stamp, encode(dict(record, collected_at=datetime.now(timezone.utc).isoformat())))
    new_tree = git("write-tree")
    for _ in range(4):
        head = git("rev-parse", "HEAD")
        oid = git("commit-tree", new_tree, "-p", head, "-m", f"Mirror {key} at {commit[:12]}")
        try:
            git("push", "origin", oid + ":refs/heads/main", auth=True)
        except subprocess.CalledProcessError:
            git("fetch", "origin", "main", "--no-tags", auth=True)
            latest = git("rev-parse", "FETCH_HEAD")
            if latest == head or git("diff", "--name-only", head, latest, "--", tree, meta):
                raise
            git("read-tree", "-i", "-m", head, latest, new_tree)
            new_tree = git("write-tree")
            git("update-ref", "HEAD", latest)
        else:
            git("update-ref", "HEAD", oid)
            return "updated" if previous else "added"
    raise RuntimeError("main kept changing")


def main():
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
    release = event.get("release") or get(
        f"https://api.github.com/repos/{os.environ['GITHUB_REPOSITORY']}/releases/tags/sources").json()
    if release["tag_name"] != "sources" or release["name"] != "Sources" or release["draft"]:
        raise ValueError("expected published Sources release")
    seen = set()
    failed = False
    with tempfile.TemporaryDirectory() as tmp, open(os.environ["GITHUB_STEP_SUMMARY"], "a") as log:
        os.environ["GIT_INDEX_FILE"] = tmp + "/index"
        for line in (release["body"] or "").splitlines():
            if not line.strip() or line.strip() == TEMPLATE:
                continue
            try:
                key = identity(line)
                status = "duplicate" if key in seen else snapshot(key)
                seen.add(key)
                if status != "duplicate" and not git("ls-tree", "HEAD", "--", f"{ROOT}/data/{key}"):
                    raise ValueError("missing source tree")
                print(f"- {key} — {status}", file=log, flush=True)
            except Exception as exc:
                failed = True
                print("Failed:", line, exc, file=sys.stderr)
                print(f"- Failed {line!r} ({type(exc).__name__})", file=log)
    return int(failed)


if __name__ == "__main__":
    sys.exit(main())
