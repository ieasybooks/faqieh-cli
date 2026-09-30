#!/usr/bin/env python3
import copy
import hashlib
import importlib.util
import json
import unittest
from pathlib import Path

spec = importlib.util.spec_from_file_location("packages", Path(__file__).with_name("render-packages.py"))
packages = importlib.util.module_from_spec(spec)
spec.loader.exec_module(packages)


class PackageTests(unittest.TestCase):
    def setUp(self):
        self.release = {"tag_name": "v0.0.7", "draft": False, "prerelease": False, "assets": []}
        self.hashes = {}
        for os in ("darwin", "linux", "windows"):
            for arch in ("amd64", "arm64"):
                name = f"faqieh-{os}-{arch}" + (".exe" if os == "windows" else "")
                digest = hashlib.sha256(name.encode()).hexdigest()
                self.hashes[name] = digest
                self.release["assets"].append({"name": name, "id": len(self.hashes), "state": "uploaded", "digest": "sha256:" + digest})
        self.sums = "".join(f"{digest}  {name}\n" for name, digest in self.hashes.items())

    def test_all_platforms_and_checksums(self):
        formula, bucket = packages.render(self.release, self.sums)
        self.assertIn('version "0.0.7"', formula)
        self.assertEqual(formula.count("using: :nounzip"), 4)
        self.assertNotIn("TOKEN", formula)
        manifest = json.loads(bucket)
        self.assertEqual(manifest["version"], "0.0.7")
        self.assertEqual(manifest["bin"], "faqieh.exe")
        self.assertEqual(set(manifest["architecture"]), {"64bit", "arm64"})
        for name, digest in self.hashes.items():
            if "windows" in name:
                arch = "arm64" if "arm64" in name else "64bit"
                self.assertEqual(manifest["architecture"][arch]["hash"], digest)
                self.assertTrue(manifest["architecture"][arch]["url"].endswith(name + "#/faqieh.exe"))
            else:
                self.assertIn(f"/v0.0.7/{name}", formula)
                self.assertIn(digest, formula)
        self.assertEqual(packages.render(self.release, self.sums), (formula, bucket))

    def test_reject_incomplete_or_unpublished_releases(self):
        for key, value in [("draft", True), ("prerelease", True), ("tag_name", 'v0.0.7"invalid'), ("assets", [])]:
            with self.subTest(key=key), self.assertRaises((ValueError, KeyError)):
                packages.render({**self.release, key: value}, self.sums)
        for sums in [self.sums.splitlines()[0], self.sums + self.sums, self.sums.replace("  ", "x  ", 1)]:
            with self.assertRaises((ValueError, KeyError)):
                packages.render(self.release, sums)
        release = copy.deepcopy(self.release)
        release["assets"][0]["digest"] = "sha256:" + "0" * 64
        with self.assertRaises(ValueError):
            packages.render(release, self.sums)


if __name__ == "__main__":
    unittest.main()
