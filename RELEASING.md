# Publishing MaxPanel

The maintained source directory is the repository root. Keep administrator state, site data, test outputs, previous installers and release binaries outside Git. Only publish code and documentation you have reviewed. The offline ZIP and the online release installer serve different purposes.

## Before the first release

1. Use the public [MaxPanel repository](https://github.com/ctrlActrlV/MaxPanel) or your own fork with a `main` branch. Commit only the contents of the source directory, including the hidden GitHub workflows, license and security policy. The Go module name does not set the download URL.
2. Restrict changes to main, require CI and review release workflow changes. Limit creation and modification of `v*` tags to maintainers. Enable private vulnerability reporting, secret scanning and push protection where available.
3. Configure the `release` environment to allow protected version tags. Add a reviewer when available. Use [immutable releases](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases) before publishing the first version. Check repository and organization policies permit GitHub-hosted Linux runners, official actions by commit hash, write access for releases, and public artifact attestations.
4. Review the pinned commits and Dependabot updates against the [official GitHub Actions guidance](https://docs.github.com/en/actions/reference/security/secure-use). Keep signing keys and personal access tokens out of the repository. The workflow uses the job token and GitHub OIDC.

## Qualify a version

Update the version in Makefile, cmd/maxpanel/main.go, scripts/release.py and the guides together. Review CHANGELOG.md. On a disposable Linux runner with Docker, ShellCheck, Make, Python 3.10+ and a patched Go 1.26 toolchain, run the following from a clean checkout. Substitute the exact GitHub owner and repository.

```sh
make vet test
GITHUB_REPOSITORY=ctrlActrlV/MaxPanel make release VERSION=v0.5.0
shellcheck dist/install.sh dist/offline.sh tests/*.sh tests/fixtures/*
(cd dist && sha256sum --strict -c SHA256SUMS.txt)
bash tests/install.sh
```

The command printed by the build is valid only after that build's matching assets are online. Publish the one printed in the GitHub release notes. It embeds a tagged URL and the digest for that exact build. Do not substitute a local installer generated without GITHUB_REPOSITORY. It expects adjacent binaries. The production ZIP always contains an offline installer. Use [the isolation tests](tests/README.md) for real service checks and upgrades.

## Tag and verify

To publish from the browser after CI passes, open **Actions → Release → Run workflow**, select **main** and enter the matching version. This creates a new tag at the exact commit the workflow built. It refuses to reuse a tag. For this route, allow the main branch in the release environment and verify provenance with `--source-ref refs/heads/main` and the workflow’s exact `--source-digest` commit. The commands below describe the alternative tag-push route.

After a green CI run, confirm the target commit and tag that exact commit. For example, from the reviewed commit on main run `git tag -a v0.5.0 -m "MaxPanel v0.5.0"` and `git push origin refs/tags/v0.5.0`. Use signed tags if configured. This triggers publication. The build stage tests the installers with synthetic downloads. Only the publish job has repository write access. It downloads the selected artifacts without checking out or running project code, verifies the manifest and requests provenance on public repositories.

Download the assets into a new private directory and check them before use. Replace ctrlActrlV/MaxPanel below with the exact trusted repository. Use a recent GitHub CLI on a trusted workstation for [attestation verification](https://cli.github.com/manual/gh_attestation_verify).

```sh
repo=ctrlActrlV/MaxPanel
gh release download v0.5.0 --repo "$repo"
gh attestation verify install.sh --repo "$repo" --signer-workflow "$repo/.github/workflows/release.yml" --source-ref refs/tags/v0.5.0
gh attestation verify SHA256SUMS.txt --repo "$repo" --signer-workflow "$repo/.github/workflows/release.yml" --source-ref refs/tags/v0.5.0
sha256sum --strict -c SHA256SUMS.txt
```

Before announcing, run the published command on a fresh disposable Debian and Ubuntu server, confirm the fingerprint over SSH, complete setup and serve a test site. Check the Nginx bootstrap, upgrade, recovery and removal. Test ARM builds on the hardware you intend to support. Record the version, operating systems and any limitations. Keep credentials and setup tokens out of issues and build logs.

For a failed release, pause promotion and document the failure. Restore backed-up state with the matching trusted installer when needed. Publish a new patch version for corrections. Never overwrite a released tag or reuse its checksums.
