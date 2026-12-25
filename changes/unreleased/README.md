# Unreleased changes

Each pull request describes its change here, in a file of its own, instead
of editing `CHANGELOG.md`. Pull requests then never conflict over the
changelog. When a release is cut, `scripts/changelog.py release <version>`
gathers these files into a dated section of `CHANGELOG.md` and removes them.

## Writing one

Name the file after the change, such as `ntfy-push.md` or `fix-pdf-spaces.md`.
Use [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) headings
(`Added`, `Changed`, `Deprecated`, `Removed`, `Fixed`, `Security`) and one
bullet per change, written for the people who use Toskar:

```markdown
### Added

- Push notifications through ntfy, on ntfy.sh or your own server.

### Fixed

- PDFs keep the spaces between bold and plain words.
```

A bullet can continue on indented lines. `scripts/changelog.py check`, run
in CI, checks every file; `scripts/changelog.py preview` shows the next
release's section.

## Thanking the person who reported it

When the change fixes something a person outside the project reported, end
the file with a `Thanks:` line. The release's notes then thank everyone named
in its fragments, once each:

```markdown
### Fixed

- Answers no longer stop halfway when a source page is slow.

Thanks: @octocat, App Store reviewer "Hikerdad"
```

- **On GitHub:** `@` and their GitHub name, unless the issue's "Name in the
  release notes" gives another name or says "none".
- **In a store review:** `App Store reviewer "nickname"` or
  `Google Play reviewer "name"`, as the store shows it.
- **By email or another way:** only a name they said we may use.

Never write an email address, and leave out anyone who asks. When you file an
issue for someone else's report, put `Reported-by:` and the same kind of name
on a line of its own in the issue. A pull request that says "Fixes #123" gets
a warning in its checks when #123's reporter isn't thanked.
