# Release checklist

For the maintainer: what to do by hand, in this order. The example is
v2.0.0-rc.2. What stands behind the steps is in [releasing](releasing.md).

**You need** Go, Rust, Node with pnpm, Docker with buildx, `helm`, `gh` and
`goreleaser` (`go install github.com/goreleaser/goreleaser/v2@latest`), and the
release key at `scripts/.release-signing.secret` with mode 0600
([restore it](releasing.md#back-it-up) if it is not there). In one shell:

```bash
VERSION=v2.0.0-rc.2
docker login ghcr.io -u WangYihang          # a token with write:packages
helm registry login ghcr.io -u WangYihang   # the same token
gh auth status                              # "Logged in to github.com", scope repo
```

## Before the tag

1. **The checks are green.** `gh run list --branch main --limit 10` shows
   `completed success` for the last commit in every row.
2. **The slow tests pass** here:

   ```bash
   git switch main && git pull
   PLATYPUS_E2E_SLOW=1 scripts/task e2e:run
   ```

3. **A rehearsal works.** It publishes nothing and uses a key of its own:

   ```bash
   scripts/task release:snapshot VERSION=$VERSION
   ```

   It says `verified 36 assets and 20 agent binaries` and ends with
   `snapshot v2.0.0-rc.2 done`.
4. **Read the release notes** in `build/release/notes.md`. They are made from
   [what is new](whats-new.md): first what an operator must do.
5. **An upgrade from the release before works**, server and agent, with a copy
   of real data ([upgrading](upgrading.md)).
6. **Name the version** everywhere, then look at the difference:

   ```bash
   scripts/set-release.sh $VERSION
   git diff
   ```

   Change by hand what it cannot know: the sentence about the next release in
   `docs/install.md` and `docs/quickstart.md`, and in `docs/zh/`. Then, in
   `website/`:

   ```bash
   pnpm install && pnpm zh:done && pnpm zh:done docs/zh/deploy-compose.md docs/zh/deploy-kubernetes.md
   ```
7. **Commit and tag.** Nothing starts from the tag.

   ```bash
   git commit -am "chore(release): $VERSION"
   git tag -s $VERSION -m $VERSION           # -a without a GPG key
   git push origin main $VERSION
   ```

## The release

8. **Publish.** First look that release immutability is off (**Settings →
   General → Releases**): the desktop packages are added after the release is
   public, and GitHub refuses that when it is on. This takes half an hour or
   more:

   ```bash
   scripts/task release VERSION=$VERSION
   ```

   It ends with `released v2.0.0-rc.2`. If it stops before that, nothing is
   announced: fix the cause and run the same command again.

## After it

9. **Look at it as a stranger**, on a machine without your logins:

   ```bash
   curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | PLATYPUS_INSTALL_DIR=/tmp sh
   docker pull ghcr.io/wangyihang/platypus-server:$VERSION
   docker pull ghcr.io/wangyihang/platypus-agent:$VERSION
   helm show chart oci://ghcr.io/wangyihang/charts/platypus --version ${VERSION#v}
   ```

   The first says `signature on checksums.txt verified` and
   `installed /tmp/platypus-server (v2.0.0-rc.2)`. If a pull is refused, the
   package is private: on its page, **Package settings → Change visibility →
   Public**. That is needed once for a new package.
10. **Desktop packages.** `gh run list --workflow desktop.yaml --limit 1` ends as
    `success`; then the release has five more files. If it fails:
    `gh run rerun <id> --failed`.
11. **Website.** Until this is pushed, the *Website* check is red:

    ```bash
    mkdir -p build/from-release && for p in server agent; do
      gh release download $VERSION -p platypus-${p}_linux_amd64 -O build/from-release/platypus-$p
      chmod +x build/from-release/platypus-$p
    done
    scripts/task build -- go
    cd website
    pnpm test:platforms --versions $VERSION ../build/from-release   # in containers
    pnpm since && pnpm release:save
    pnpm build && pnpm check   # ends with "every file … is in v2.0.0-rc.2"
    cd .. && git commit -am "docs(website): $VERSION" && git push
    ```

    Then add the version to `versions` in `website/data/docs.yaml` if the
    website should keep its docs, and **Actions → Publish website → Run workflow**.
12. **Python client**, if you want it on PyPI: **Actions → Publish the Python
    client → Run workflow**, from the tag
    ([first time](releasing.md#the-python-client)).

## Going back

| When | What |
|---|---|
| Before step 8 has ended | Delete the draft on the Releases page and the tag: `git push --delete origin $VERSION && git tag -d $VERSION`. Images and chart that were pushed stay under their version until you delete them on their package pages. |
| After it, a fault that people can live with | Fix it and release the next one, v2.0.0-rc.3. Never publish other files under the same version: servers and agents compare them with what was signed. |
| After it, a fault that does harm | `gh release delete $VERSION` first, so that the install script gives the release before; then delete the image and chart versions, and release the next one. Keep the tag. |
| A server that was upgraded already | Stop it, install the old version and [restore the backup](upgrading.md): migrations only go forward. |
