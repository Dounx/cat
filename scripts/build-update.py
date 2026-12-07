#!/usr/bin/env python3
"""Writes update.json, which a running Cat reads to find and install a newer
version of itself.

    python3 scripts/build-update.py v0.2.0 <base url> <directory> [--channel stable|latest]

The directory (searched with its subdirectories) holds the release's
archives: the desktop app's (cat-<tag>-<os>-<arch>) and catd's
(catd-<tag>-<os>-<arch>). The base URL is where they will be downloaded from,
by file name. update.json is written into the directory.
"""
import argparse, hashlib, json, os, re

NAME = re.compile(r"^(cat|catd)-.+-(macos|darwin|linux|windows)-(amd64|arm64)\.(zip|tar\.gz)$")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("base_url")
    parser.add_argument("root")
    parser.add_argument("--channel", default="", help="Optional release channel name (e.g. latest or stable)")
    args = parser.parse_args()
    tag, base, root = args.version, args.base_url.rstrip("/"), args.root
    packages = {"desktop": {}, "catd": {}}
    for dirpath, _, files in sorted(os.walk(root)):
        for f in sorted(files):
            m = NAME.match(f)
            if not m:
                continue
            kind = "desktop" if m.group(1) == "cat" else "catd"
            platform = m.group(2).replace("macos", "darwin") + "/" + m.group(3)
            digest = hashlib.sha256(open(os.path.join(dirpath, f), "rb").read()).hexdigest()
            packages[kind][platform] = {"url": f"{base}/{f}", "sha256": digest, "format": m.group(4)}
    if not any(packages.values()):
        raise SystemExit(f"no release archives under {root}")
    notes = base.replace("/releases/download/", "/releases/tag/") if "/releases/download/" in base else ""
    manifest = {"version": tag.removeprefix("v"), "notes": notes, "packages": packages}
    if args.channel:
        manifest["channel"] = args.channel
    with open(os.path.join(root, "update.json"), "w", encoding="utf-8") as out:
        json.dump(manifest, out, ensure_ascii=False, indent=2)
    for kind, platforms in packages.items():
        print(f"{kind}: {', '.join(sorted(platforms)) or 'none'}")


if __name__ == "__main__":
    main()
