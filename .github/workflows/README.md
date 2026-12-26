# CI/CD workflows

## Layout

```
check.yml    push to main · workflow_call · workflow_dispatch → every check · coverage and test results to Codecov
pr.yml       pull_request → check.yml · dependency review → auto-merge (Dependabot)
release.yml  v* tag · workflow_call → check.yml → build each image per architecture, smoke-check → push to GHCR
nightly.yml  00:23 Taipei · workflow_dispatch → next version, if any → release.yml → push the v* tag
```

Each workflow's header comment says what it does and why; each check is a Task target, described in `task --list`. Coverage settings are in [`../../codecov.yml`](../../codecov.yml).

## Release

Every night at 00:23 Taipei, `nightly.yml` releases `main` when what the images are built from changed since the last release, and pushes the tag once the release has passed. `.github/scripts/next-version.sh` picks the version: minor when one of those changes is a `feat`, patch otherwise. The homelab's Dependabot deploys new images at 02:00. A breaking change (`!:` or a `BREAKING CHANGE:` footer) fails the night until a major is tagged. To release at another time, or a major, push a tag: `git tag v2.0.0 && git push origin v2.0.0`. `.github/scripts/smoke.sh backend <image>` runs the release's smoke check on a local image. Deploy release tags (`2.0.0`, `2.0`) only: a failed release can leave `<version>-<arch>` tags behind.

## Repository settings

What the workflows need from GitHub's settings rather than from this tree:

- **Dependency graph**: on with Dependabot alerts (Settings → Advanced Security). Until it is, `pr.yml`'s `dependency-review` fails every PR with "Dependency review is not supported on this repository", and no Dependabot PR merges itself, since `auto-merge` waits on it.
- **Dependabot security updates**: on (Settings → Advanced Security). [`../dependabot.yml`](../dependabot.yml) groups them; they merge themselves like version updates.
- **`CODECOV_TOKEN`**: an **Actions** secret, which a Dependabot PR cannot read (`check.yml` says what that leaves out).
- **`AUTOMERGE_TOKEN`**: what `auto-merge` merges with. [hsin19/actions](https://github.com/hsin19/actions#token) says how to make it.
- **GHCR packages**: new ones are private. Make each public once in its package settings, or grant the deploying repository read access.

## Dependabot

`pr.yml`'s `auto-merge` hands a Dependabot PR whose `check` and `dependency-review` are green to the shared [`dependabot-automerge.yml`](https://github.com/hsin19/actions), which squash-merges it, except a group whose name ends in `-manual`: those are left for a human, each for the reason commented next to it in [`../dependabot.yml`](../dependabot.yml).

Dependabot does not track the tool versions pinned in Taskfiles (`buf`, `golangci-lint`, `sqlc`, `oapi-codegen`, `gotestsum`) or the buf plugin versions in `buf.gen.yaml`; bump them by hand.
