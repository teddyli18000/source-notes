import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import mirror


class ImportTest(unittest.TestCase):
    def test_transaction(self):
        original = os.getcwd()
        with tempfile.TemporaryDirectory() as tmp:
            try:
                os.chdir(tmp)
                git = mirror.git
                git("init", "-q", "-b", "main")
                git("config", "user.name", "test")
                git("config", "user.email", "test@example.org")
                git("commit", "--allow-empty", "-qm", "start")
                git("init", "--bare", "-q", "remote")
                git("remote", "add", "origin", str(Path("remote").resolve()))
                git("init", "-q", "-b", "main", "src")
                def upstream(name, content):
                    Path("src", name).write_text(content)
                    git("-C", "src", "add", "-A")
                    git("-C", "src", "-c", "user.name=test", "-c", "user.email=test@example.org",
                        "commit", "-qm", "upstream")
                upstream("README.md", "original")
                def local(*args, **kw):
                    if "fetch" in args and "--depth=1" in args:
                        return git("fetch", "--depth=1", Path("src").resolve().as_uri(), "main")
                    return git(*args, **kw)
                repo = dict(default_branch="main", description="demo")
                asset = dict(id=5, name="one.bin", size=3, url="https://example.org/file")
                releases = [dict(id=1, body="notes", assets=[asset])]
                key = mirror.identity("https://GitHub.com/Owner/Project.git/")
                with patch.object(mirror, "git", local), patch.object(mirror, "details", return_value=(repo, releases)), \
                        patch.object(mirror, "get") as get, patch.dict(os.environ, GIT_INDEX_FILE=str(Path("idx").resolve())):
                    get.return_value.__enter__.return_value.iter_content.return_value = [b"abc"]
                    self.assertEqual(mirror.snapshot(key), "added")
                    self.assertEqual(mirror.snapshot(key), "unchanged")
                    self.assertEqual(git("show", f"HEAD:git-mirror/project/releases/1/one.bin"), "abc")
                    Path("src/README.md").unlink()
                    upstream("LICENSE", "new")
                    asset["size"] = 4
                    with self.assertRaises(ValueError):
                        mirror.snapshot(key)
                    self.assertEqual(git("show", f"HEAD:git-mirror/project/source/README.md"), "original")
                    asset["size"] = 3
                    self.assertEqual(mirror.snapshot("github.com/other/repo"), "added")
                    self.assertEqual(mirror.snapshot(key), "updated")
                    self.assertNotIn("/source/README.md", git("ls-tree", "-r", "HEAD"))
                    self.assertEqual(git("rev-list", "--count", "HEAD"), "4")
            finally:
                os.chdir(original)


if __name__ == "__main__":
    unittest.main()
