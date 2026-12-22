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


def attachment(base, asset):
    url = asset.get("browser_download_url") or asset["url"]
    if not url.startswith("https://"):
        raise ValueError("expected HTTPS asset")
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


def project_path(key, repo):
    paths = git("ls-tree", "--name-only", "HEAD:" + ROOT) if git("ls-tree", "HEAD", ROOT) else ""
    taken = set()
    for name in paths.splitlines():
        taken.add(name.casefold())
        stamp = f"{ROOT}/{name}/metadata/snapshot.json"
        if git("ls-tree", "HEAD", "--", stamp):
            if json.loads(git("show", "HEAD:" + stamp))["url"] == "https://" + key:
                return f"{ROOT}/{name}"
    name = repo.get("name") or key.split("/")[-1]
    if not re.fullmatch(r"[a-zA-Z0-9_~-][a-zA-Z0-9_.~-]*", name):
        name = "repo-" + quote(key.split("/")[-1], safe="")
    if name.casefold() in taken:
        name += "-" + hashlib.sha256(key.encode()).hexdigest()[:10]
    if name.casefold() in taken:
        raise ValueError("project directory collision")
    return f"{ROOT}/{name}"


def render(project, repo, releases, record, save):
    meta = project + "/metadata"
    put(meta + "/repository.json", encode(repo))
    put(meta + "/releases.json", encode(releases))
    lines = ["# " + project.split("/")[-1], "", repo.get("description") or "", "",
             "[Source](source/) · [Upstream](" + record["url"] + ") · [Metadata](metadata/)", "",
             f"`{record['branch']}` · `{record['commit'][:12]}`", ""]
    for name in git("ls-files", "--", project + "/source/").splitlines():
        short = name.removeprefix(project + "/")
        if re.fullmatch(r"source/readme(?:[.][^/]+)?", short, re.I):
            lines.append(f"[{short[7:]}]({quote(short)})  ")
    manifest = []
    if releases:
        lines.extend(["", "## Releases", "", "| Version | Published | Files |", "| --- | --- | ---: |"])
    used = set()
    for release in releases:
        assets = release["assets"]
        if isinstance(assets, dict):
            assets = assets["links"]
        tag = release.get("tag_name") or str(release["id"])
        folder = quote(tag, safe="")
        if folder.lower() in ("", ".", "..", ".git") or folder.casefold() in used:
            folder = "release-" + str(release["id"])
        used.add(folder.casefold())
        path = f"{project}/releases/{folder}"
        published = (release.get("published_at") or release.get("released_at") or "")[:10]
        lines.append(f"| [{tag}](releases/{quote(folder)}/) | {published} | {len(assets)} |")
        notes = ["# " + (release.get("name") or tag), "", release.get("body") or release.get("description") or "", ""]
        if assets:
            notes.extend(["## Downloads", ""])
        names = {"readme.md", ".git", ".", "..", ""}
        for asset in assets:
            name = quote(asset["name"], safe="")
            if name.casefold() in names:
                name = str(asset["id"]) + "-" + name
            if name.casefold() in names:
                raise ValueError("duplicate filename")
            entry = save(path + "/" + name, asset)
            manifest.append(entry)
            for file in entry["files"]:
                filename = file.split("/")[-1]
                names.add(filename.casefold())
                notes.append(f"- [{filename}]({quote(filename)})")
        put(path + "/README.md", ("\n".join(notes) + "\n").encode())
    put(meta + "/assets.json", encode(manifest))
    put(project + "/README.md", ("\n".join(lines) + "\n").encode())


def snapshot(key):
    src = "https://" + key
    repo, releases = details(key)
    project = project_path(key, repo)
    tree = project + "/source"
    meta = project + "/metadata"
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
    tracked = subprocess.check_output(["git", "ls-files", "-z", "--", project])
    git("update-index", "--force-remove", "-z", "--stdin", data=tracked)
    git("read-tree", "--prefix=" + tree + "/", commit)
    render(project, repo, releases, record, attachment)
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
            if latest == head or git("diff", "--name-only", head, latest, "--", project):
                raise
            git("read-tree", "-i", "-m", head, latest, new_tree)
            new_tree = git("write-tree")
            git("update-ref", "HEAD", latest)
        else:
            git("update-ref", "HEAD", oid)
            return "updated" if previous else "added"
    raise RuntimeError("main kept changing")


STATUS = "<!-- git-mirror-status -->"


def entries(body):
    return [line.strip() for line in (body or "").splitlines()
            if line.strip() and line.strip() != TEMPLATE and not line.startswith(STATUS)]


def main():
    api = f"https://api.github.com/repos/{os.environ['GITHUB_REPOSITORY']}/releases"
    release = get(api + "/tags/sources").json()
    if release["tag_name"] != "sources" or release["name"] != "Sources" or release["draft"]:
        raise ValueError("expected published Sources release")
    lines = entries(release["body"])
    if not lines:
        return 0
    seen = set()
    completed = set()
    failed = set()
    with tempfile.TemporaryDirectory() as tmp, open(os.environ["GITHUB_STEP_SUMMARY"], "a") as log:
        os.environ["GIT_INDEX_FILE"] = tmp + "/index"
        for line in dict.fromkeys(lines):
            try:
                key = identity(line)
                status = "duplicate" if key in seen else snapshot(key)
                seen.add(key)
                completed.add(line)
                print(f"- {key} — {status}", file=log, flush=True)
            except Exception as exc:
                failed.add(line)
                print("Failed:", line, exc, file=sys.stderr)
                print(f"- Failed {line!r} ({type(exc).__name__})", file=log)

    url = f"{api}/{release['id']}"
    latest = get(url).json()
    remaining = [line for line in entries(latest["body"]) if line not in completed]
    result = f"✅ 成功 {len(seen)}"
    if failed:
        result += f" · ❌ 失败 {len(failed)}"
    body = "\n".join([TEMPLATE, f"{STATUS} 上次镜像：{result}", "", *remaining])
    requests.patch(url, headers={"Authorization": "Bearer " + TOKEN},
                   json={"body": body}, timeout=60).raise_for_status()
    return int(bool(failed))


if __name__ == "__main__":
    sys.exit(main())
