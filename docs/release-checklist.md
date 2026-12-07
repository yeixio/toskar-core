# Release checklist

Use this before releasing. [`.github/workflows/release.yml`](../.github/workflows/release.yml) does the release, started either way:

- **Press Run workflow** under Actions → Release, on `main`, from a browser or the GitHub app. With the version left empty, it releases the newest version in [CHANGELOG.md](../CHANGELOG.md), which the Release PR wrote. Type a version, such as `1.16.0-beta.1`, for a pre-release. The run checks the version is new, comes after the last release, and (for a stable one) has its CHANGELOG section, then waits for the commit's checks and the quality gate. Only then does it create the annotated `vX.Y.Z` tag on that commit and publish. A failed run leaves no tag. From a terminal, `gh workflow run release.yml --ref main [-f version=1.16.0-beta.1]` does the same.
- **Push a `v*` tag** by hand, as before.

The pressed run pushes its tag with the workflow's own token, so the tag doesn't start a second Release. `.github/scripts/pick-release-tag.sh` picks and checks the version, and runs from a terminal too, where it only reads.

A tag with a pre-release suffix (`-alpha.N`, `-beta.N`, `-rc.N`) is published as a GitHub pre-release. It does not update the Homebrew formula or the apt repository, so their users stay on the latest stable release, and its release body says so. Its documentation snapshot and the desktop release still run.

After a successful release, the workflow sends a `core-release` event to `yeixio/toskar-apps`, which builds the desktop, Mac App Store, and iOS apps from that core release. Sending it needs the repository secret `TOSKAR_APPS_TOKEN` (`TOSKAR_DESKTOP_TOKEN` and `YGGDRASIL_DESKTOP_TOKEN`, earlier names for it, still work until they're deleted): a fine-grained personal access token (or GitHub App token) for `yeixio/toskar-apps` only, with the **Contents: Read and write** permission. Without the secret, the run shows an "Apps not notified" warning, and the apps repository picks the release up in its daily check, or when its Release workflow is started by hand.

A stable release publishes the Homebrew formula and the documentation snapshot as commits on main (`scripts/release-publish.sh`). main takes changes only by an approved pull request, except from a deploy key, so with the repository secret `RELEASE_DEPLOY_KEY` they go straight to main with no one to approve them. That secret is the private half of a deploy key with write access, titled "Release workflow", on this repository only. Without it, each opens a pull request that needs an approving review, and the run shows a warning. To set it up, or replace the key:

```sh
ssh-keygen -t ed25519 -N '' -C "toskar-core release" -f release-key
gh repo deploy-key add release-key.pub --repo yeixio/toskar-core --allow-write --title "Release workflow"
gh secret set RELEASE_DEPLOY_KEY --repo yeixio/toskar-core < release-key
rm release-key release-key.pub
```

- [ ] Version passed into the release build matches the tag (`scripts/build/package-core-release.sh` strips a leading `v` in CI).
- [ ] The release's section is in [CHANGELOG.md](../CHANGELOG.md): `python3 scripts/changelog.py release <version>` writes it from the fragments in [changes/unreleased/](../changes/unreleased/) and removes them. Edit the section's opening sentence by hand if the release needs one.
- [ ] For a new minor version (1.7.0, not 1.6.2), [site/highlights.json](../site/highlights.json) has its highlights: 3 to 9 short items, each with a realm, a title, and a sentence, written for the people who use Toskar. toskar.ai shows them as "New in 1.7". `python3 scripts/changelog.py check`, which CI runs, fails until the file's `version` matches the latest release in CHANGELOG.md.
- [ ] CI is green on the commit being tagged, including `gofmt`, `go vet`, golangci-lint, `go test`, web lint, the web build, and the cross-compile job.
- [ ] `govulncheck` from the security workflow is green. `pnpm audit` is informational today because that step does not fail the job. Read its output.
- [ ] When the release touches CarPlay, voice in the car, or how the apps connect: the CarPlay check and the relay suite in [testing-carplay-and-relay.md](testing-carplay-and-relay.md) pass.
- [ ] Linux amd64, Linux arm64, macOS amd64, macOS arm64, and Windows amd64 archives or packages built.
- [ ] Docs that describe user-facing behavior match the build. Guide snapshot process is in [user-guide/README.md](user-guide/README.md).
- [ ] API compatibility reviewed against [api.md](api.md) and [api/openapi.yaml](../api/openapi.yaml).
- [ ] GitHub Release contains the `.deb`, `.rpm`, and `.tar.gz` artifacts.
- [ ] `SHA256SUMS.txt` is attached and matches the artifacts.
- [ ] The `screenshots` job attached `screenshot-*.png` and `screenshot-demo.mp4` to the release. toskar.ai shows them. If the job failed, fix it and run the Screenshots workflow by hand with the tag.
- [ ] Release notes written. The workflow's release body is the version's section of [CHANGELOG.md](../CHANGELOG.md) ("What changed in …", including its opening sentence, so put compatibility notes there), followed by [packaging/release-install.md](../packaging/release-install.md). Without a section for the version, the body has install steps only and the run shows a warning.
- [ ] Install tested from a clean environment for each platform you claim in the notes.
- [ ] No secrets, data directories, or private keys in the artifacts or the notes.
- [ ] Known issues listed, including hardware combinations that are still untested.
- [ ] Signing status stated accurately. This workflow does not sign binaries. Do not describe artifacts as signed.

Code signing is planned. It is not implemented in this repository's release workflow.
