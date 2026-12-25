#!/usr/bin/env python3
"""Changelog fragments.

Each pull request describes its change in its own file under
changes/unreleased/ instead of editing CHANGELOG.md, so pull requests do not
conflict over the changelog. A release gathers the fragments into a dated
section of CHANGELOG.md.

site/highlights.json holds the few highlights toskar.ai shows as "New in
1.6" for the latest minor release. A release of a new minor version updates
it in the same pull request; check fails until it does.

A fragment is Markdown with Keep a Changelog section headings and bullets:

    ### Added

    - Push notifications through ntfy, ...

It can end with a line that thanks the people who reported what it fixes:

    Thanks: @octocat, App Store reviewer "Hikerdad"

Usage:
    scripts/changelog.py check              validate every fragment, and that
                                            site/highlights.json is for the
                                            latest release
    scripts/changelog.py preview            print the Unreleased section
    scripts/changelog.py release 1.5.0 [--date 2026-10-02]
                                            write the release into CHANGELOG.md
                                            and remove the fragments
    scripts/changelog.py reporters --base origin/main
                                            in a pull request's CI: warn when it
                                            fixes someone's report and no
                                            fragment thanks them. PR_BODY and
                                            GITHUB_REPOSITORY are in the
                                            environment
"""

from __future__ import annotations

import argparse
import datetime
import json
import os
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
FRAGMENTS = ROOT / "changes" / "unreleased"
CHANGELOG = ROOT / "CHANGELOG.md"
HIGHLIGHTS = ROOT / "site" / "highlights.json"

# Keep a Changelog's sections, in the order they are written.
SECTIONS = ["Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"]

HEADING = re.compile(r"^###\s+(.+?)\s*$")
VERSION = re.compile(r"^\d+\.\d+\.\d+(-(alpha|beta|rc)\.\d+)?$")
UNRELEASED = "## [Unreleased]"
# A stable release's heading; the newest is first in CHANGELOG.md.
STABLE_RELEASE = re.compile(r"^## \[(\d+)\.(\d+)\.\d+\]", re.M)
THANKS = re.compile(r"^Thanks:\s*(.*)$", re.I)
# A GitHub name, a store reviewer's nickname in quotes, or a name someone gave.
THANKED = re.compile(r"""@[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?|(?:App Store|Google Play) reviewer "[^"@]+"|[^",@<>\[\]()`*]+""")
HIGHLIGHT_COUNT = (3, 9)
HIGHLIGHT_TITLE_MAX = 60
HIGHLIGHT_TEXT_MAX = 280


class FragmentError(Exception):
    pass


def fragment_files(directory: pathlib.Path = FRAGMENTS) -> list[pathlib.Path]:
    """Every fragment, in name order (the README is not one)."""
    if not directory.is_dir():
        return []
    return sorted(p for p in directory.glob("*.md") if p.name.lower() != "readme.md")


def names(value: str) -> list[str]:
    """The people in a Thanks: line, split at the commas outside quotes."""
    found = [n.strip() for n in re.findall(r'(?:"[^"]*"|[^,"])+', value)]
    for person in found:
        if not THANKED.fullmatch(person):
            raise FragmentError(
                f"can't thank {person!r}: write @github-name, App Store reviewer \"name\", "
                "Google Play reviewer \"name\", or a plain name, and never an email address"
            )
    if not found:
        raise FragmentError("Thanks: has no names")
    return found


def split_thanks(text: str, name: str = "fragment") -> tuple[str, list[str]]:
    """A fragment without its Thanks: line, and the people that line names."""
    lines = text.rstrip().splitlines()
    for number, line in enumerate(lines, 1):
        m = THANKS.match(line)
        if not m:
            continue
        if number != len(lines):
            raise FragmentError(f"{name}:{number}: Thanks: is the last line of a fragment")
        try:
            return "\n".join(lines[:-1]), names(m.group(1))
        except FragmentError as err:
            raise FragmentError(f"{name}:{number}: {err}") from err
    return text, []


def parse(text: str, name: str = "fragment") -> dict[str, list[str]]:
    """A fragment's bullets by section. A bullet keeps its continuation lines."""
    text, _ = split_thanks(text, name)
    sections: dict[str, list[str]] = {}
    current: str | None = None
    for number, raw in enumerate(text.splitlines(), 1):
        line = raw.rstrip()
        m = HEADING.match(line)
        if m:
            current = m.group(1).strip().capitalize()
            if current not in SECTIONS:
                raise FragmentError(f"{name}:{number}: unknown section {m.group(1)!r}; use one of {', '.join(SECTIONS)}")
            sections.setdefault(current, [])
            continue
        if not line.strip():
            continue
        if current is None:
            raise FragmentError(f"{name}:{number}: text before a section heading such as '### Added'")
        if line.startswith("- "):
            sections[current].append(line)
        elif sections[current] and (line.startswith("  ") or line.startswith("\t")):
            sections[current][-1] += "\n" + line
        else:
            raise FragmentError(f"{name}:{number}: each entry is a bullet starting with '- '")
    if not any(sections.values()):
        raise FragmentError(f"{name}: no entries")
    for section, bullets in sections.items():
        if not bullets:
            raise FragmentError(f"{name}: '### {section}' has no entries")
    return sections


def gather(paths: list[pathlib.Path]) -> dict[str, list[str]]:
    merged: dict[str, list[str]] = {s: [] for s in SECTIONS}
    for path in paths:
        for section, bullets in parse(path.read_text(encoding="utf-8"), path.name).items():
            merged[section].extend(bullets)
    return merged


def gather_thanks(paths: list[pathlib.Path]) -> list[str]:
    """Everyone the fragments thank, each once, in the fragments' order."""
    people: dict[str, str] = {}
    for path in paths:
        for person in split_thanks(path.read_text(encoding="utf-8"), path.name)[1]:
            people.setdefault(person.lower(), person)
    return list(people.values())


def render(merged: dict[str, list[str]], thanks: list[str] | None = None) -> str:
    parts = []
    for section in SECTIONS:
        if merged.get(section):
            parts.append(f"### {section}\n\n" + "\n".join(merged[section]))
    if parts and thanks:
        # A heading and a bullet, like the rest, so toskar.ai's What's new page
        # shows it on its own instead of joined to the last change.
        people = thanks[0] if len(thanks) == 1 else ", ".join(thanks[:-1]) + " and " + thanks[-1]
        parts.append(f"### Thanks\n\n- To {people} for reporting problems fixed in this release.")
    return "\n\n".join(parts)


def release(changelog: str, version: str, date: str, body: str) -> str:
    """CHANGELOG.md with a new version section under Unreleased."""
    if not VERSION.match(version):
        raise FragmentError(f"{version!r} is not a version such as 1.5.0 or 1.5.0-beta.1")
    if f"## [{version}]" in changelog:
        raise FragmentError(f"CHANGELOG.md already has {version}")
    if UNRELEASED not in changelog:
        raise FragmentError(f"CHANGELOG.md has no '{UNRELEASED}' heading")
    if not body.strip():
        raise FragmentError("there are no changes to release")
    head, rest = changelog.split(UNRELEASED, 1)
    # Whatever sits under Unreleased (the pointer to the fragments) stays there.
    m = re.search(r"^## \[", rest, re.M)
    pointer, older = (rest[: m.start()], rest[m.start():]) if m else (rest, "")
    section = f"## [{version}] - {date}\n\n{body.strip()}\n\n"
    return head + UNRELEASED + pointer.rstrip() + "\n\n" + section + older


def latest_minor(changelog: str) -> str | None:
    """The newest stable release's minor version in CHANGELOG.md, such as 1.6."""
    m = STABLE_RELEASE.search(changelog)
    return f"{m.group(1)}.{m.group(2)}" if m else None


def check_highlights(changelog: str, highlights_text: str | None) -> None:
    """site/highlights.json is valid and describes the latest minor release."""
    minor = latest_minor(changelog)
    if minor is None:
        return
    name = "site/highlights.json"
    if highlights_text is None:
        raise FragmentError(f"{name} is missing; write the highlights of {minor}")
    try:
        data = json.loads(highlights_text)
    except json.JSONDecodeError as err:
        raise FragmentError(f"{name} is not valid JSON: {err}") from err
    if not isinstance(data, dict) or data.get("schemaVersion") != 1:
        raise FragmentError(f"{name} needs \"schemaVersion\": 1")
    if data.get("version") != minor:
        raise FragmentError(
            f"{name} is for {data.get('version')!r}, but the latest release in CHANGELOG.md is {minor}: "
            f"write the {minor} highlights that toskar.ai shows as \"New in {minor}\""
        )
    items = data.get("items")
    low, high = HIGHLIGHT_COUNT
    if not isinstance(items, list) or not low <= len(items) <= high:
        raise FragmentError(f"{name} needs {low} to {high} items")
    for number, item in enumerate(items, 1):
        if not isinstance(item, dict):
            raise FragmentError(f"{name}: item {number} is not an object")
        for key in ("realm", "title", "text"):
            if not isinstance(item.get(key), str) or not item[key].strip():
                raise FragmentError(f"{name}: item {number} needs a {key}")
        if len(item["title"]) > HIGHLIGHT_TITLE_MAX:
            raise FragmentError(f"{name}: item {number}'s title is over {HIGHLIGHT_TITLE_MAX} characters")
        if len(item["text"]) > HIGHLIGHT_TEXT_MAX:
            raise FragmentError(f"{name}: item {number}'s text is over {HIGHLIGHT_TEXT_MAX} characters")


FIXES = re.compile(r"\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?\s+#(\d+)\b", re.I)
REPORTED_BY = re.compile(r"^Reported-by:\s*(.+?)\s*$", re.I | re.M)
# The bug report form's question, as GitHub writes its answer in the issue.
THANKS_ANSWER = re.compile(r"^### Name in the release notes\s*\n+(.*?)\s*$", re.M)
INSIDERS = {"OWNER", "MEMBER", "COLLABORATOR"}


def reporter(issue: dict) -> str | None:
    """Who to thank for an issue, or None for our own, a bot's, or a "none".

    A Reported-by: line wins, since a maintainer can file someone's report.
    Then the answer in the bug report form, then whoever opened the issue.
    """
    body = (issue.get("body") or "").replace("\r\n", "\n")
    user = issue.get("user") or {}
    said = REPORTED_BY.search(body)
    if not said:
        if issue.get("author_association") in INSIDERS or user.get("type") == "Bot" or not user.get("login"):
            return None
        said = THANKS_ANSWER.search(body)
    answer = said.group(1).strip() if said else ""
    if answer.lower().rstrip(".") in ("none", "nobody"):
        return None
    if not answer or answer == "_No response_":
        return f"@{user['login']}" if user.get("login") else None
    try:
        return ", ".join(names(answer))
    except FragmentError:
        # Something this can't print as a name, such as an email address.
        return f"@{user['login']}" if user.get("login") and issue.get("author_association") not in INSIDERS else None


def missing_thanks(pr_body: str, fetch, thanked: list[str]) -> list[str]:
    """What to add: one message for each fixed report whose reporter isn't thanked."""
    have = {person.lower() for person in thanked}
    out = []
    for number in sorted({int(n) for n in FIXES.findall(pr_body)}):
        who = reporter(fetch(number))
        if who and not {n.lower() for n in names(who)} <= have:
            out.append(f"#{number} was reported by {who}. Add 'Thanks: {who}' as the last line of this change's file in changes/unreleased/.")
    return out


def fetch_issue(number: int) -> dict:
    out = subprocess.run(
        ["gh", "api", f"repos/{os.environ['GITHUB_REPOSITORY']}/issues/{number}"],
        capture_output=True, text=True, check=True, timeout=30,
    )
    return json.loads(out.stdout)


def changed_fragments(base: str) -> list[pathlib.Path]:
    out = subprocess.run(
        ["git", "diff", "--name-only", "--diff-filter=d", f"{base}...HEAD", "--", str(FRAGMENTS)],
        capture_output=True, text=True, check=True, cwd=ROOT,
    )
    return [p for p in fragment_files() if str(p.relative_to(ROOT)) in out.stdout.splitlines()]


def warn(message: str) -> None:
    """A note on the pull request's checks, which doesn't fail them."""
    text = message.replace("%", "%25").replace("\r", "%0D").replace("\n", "%0A")
    print(f"::warning title=Thank the reporter::{text}")


def read_highlights() -> str | None:
    return HIGHLIGHTS.read_text(encoding="utf-8") if HIGHLIGHTS.is_file() else None


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("check")
    sub.add_parser("preview")
    rel = sub.add_parser("release")
    rel.add_argument("version")
    rel.add_argument("--date", default=datetime.date.today().isoformat())
    rep = sub.add_parser("reporters")
    rep.add_argument("--base", required=True)
    args = parser.parse_args(argv)

    paths = fragment_files()
    try:
        if args.command == "reporters":
            try:
                missing = missing_thanks(os.environ.get("PR_BODY", ""), fetch_issue, gather_thanks(changed_fragments(args.base)))
            except (subprocess.SubprocessError, OSError, ValueError) as err:
                # A reminder is not worth a failed pull request.
                print(f"Couldn't look up who reported this: {err}")
                return 0
            for message in missing:
                warn(message)
            if not missing:
                print("Nobody is left to thank.")
            return 0
        merged = gather(paths)
        thanks = gather_thanks(paths)
        if args.command == "check":
            check_highlights(CHANGELOG.read_text(encoding="utf-8"), read_highlights())
            print(f"{len(paths)} changelog fragment(s) are valid, and site/highlights.json is current")
        elif args.command == "preview":
            print(render(merged, thanks) or "No unreleased changes.")
        elif args.command == "release":
            text = release(CHANGELOG.read_text(encoding="utf-8"), args.version, args.date, render(merged, thanks))
            CHANGELOG.write_text(text, encoding="utf-8")
            for path in paths:
                path.unlink()
            print(f"Wrote {args.version} to CHANGELOG.md from {len(paths)} fragment(s)")
            try:
                check_highlights(text, read_highlights())
            except FragmentError as err:
                print(f"next: {err}. CI fails until it is updated.", file=sys.stderr)
    except FragmentError as err:
        print(f"error: {err}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
