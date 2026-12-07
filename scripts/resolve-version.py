#!/usr/bin/env python3
"""Resolves release version, channel, and publishing metadata for CI/Release.

Usage:
    python3 scripts/resolve-version.py [--github-output PATH]

For a tag push (refs/tags/v*), emits the stable release version and tag.
For a push to main (refs/heads/main), computes a monotonically increasing
post-tag version like 0.1.0-main.85.064f425 targeting the rolling
"main-latest" pre-release. For manual workflow_dispatch runs, builds the
matching version without publishing.
"""
import argparse
import json
import os
import re
import subprocess
import sys

SEMVER_TAG = re.compile(r"^v(\d+)\.(\d+)\.(\d+)$")


def git(*args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        ["git", *args],
        text=True,
        capture_output=True,
        check=check,
    )


def highest_stable_tag() -> tuple[str, str]:
    """Return (tag_name, base_xyz) for the highest vX.Y.Z tag, or ("", "0.0.0")."""
    proc = git("tag", "-l", "v[0-9]*")
    best_key: tuple[int, int, int] | None = None
    best_tag = ""
    best_base = "0.0.0"
    for raw in proc.stdout.splitlines():
        tag = raw.strip()
        m = SEMVER_TAG.match(tag)
        if not m:
            continue
        key = (int(m.group(1)), int(m.group(2)), int(m.group(3)))
        if best_key is None or key > best_key:
            best_key = key
            best_tag = tag
            best_base = f"{key[0]}.{key[1]}.{key[2]}"
    return best_tag, best_base


def resolve() -> dict[str, str]:
    ref = os.environ.get("GITHUB_REF", "")
    ref_name = os.environ.get("GITHUB_REF_NAME", "")
    event = os.environ.get("GITHUB_EVENT_NAME", "")

    if not ref_name:
        ref_name = git("rev-parse", "--abbrev-ref", "HEAD").stdout.strip()
    short_sha = git("rev-parse", "--short=7", "HEAD").stdout.strip()
    full_sha = git("rev-parse", "HEAD").stdout.strip()
    subject = git("log", "-1", "--pretty=%s").stdout.strip().replace("\r", " ").replace("\n", " ")

    if ref.startswith("refs/tags/v"):
        version = ref_name.removeprefix("v")
        return {
            "version": version,
            "asset_version": ref_name,
            "channel": "stable",
            "release_tag": ref_name,
            "is_prerelease": "false",
            "should_publish": "true" if event != "workflow_dispatch" else "false",
            "base_tag": ref_name,
            "short_sha": short_sha,
            "commit_sha": full_sha,
            "commit_subject": subject,
        }

    tag, base = highest_stable_tag()
    if tag and git("merge-base", "--is-ancestor", tag, "HEAD", check=False).returncode == 0:
        count = int(git("rev-list", "--count", f"{tag}..HEAD").stdout.strip())
    else:
        count = int(git("rev-list", "--count", "HEAD").stdout.strip())

    version = f"{base}-main.{count}.{short_sha}"
    should_publish = event == "push" and ref == "refs/heads/main"
    return {
        "version": version,
        "asset_version": version,
        "channel": "latest",
        "release_tag": "main-latest",
        "is_prerelease": "true",
        "should_publish": "true" if should_publish else "false",
        "base_tag": tag,
        "short_sha": short_sha,
        "commit_sha": full_sha,
        "commit_subject": subject,
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--github-output", help="Write key=value outputs to this GitHub Actions output file")
    args = parser.parse_args()

    meta = resolve()
    if args.github_output:
        with open(args.github_output, "a", encoding="utf-8") as out:
            for k, v in meta.items():
                out.write(f"{k}<<__CAT_EOF__\n{v}\n__CAT_EOF__\n")
    print(json.dumps(meta, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
