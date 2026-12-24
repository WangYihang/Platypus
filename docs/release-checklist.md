# Release checklist

For the maintainer: what to do by hand, in this order. The example is
v2.0.0. What stands behind the steps is in [releasing](releasing.md).

**You need** Go, Rust, Node with pnpm, Docker with buildx, `gh`,
`helm` ([from its own site](https://helm.sh/docs/intro/install/): one built with
`go install` does not know its Kubernetes version) and `goreleaser`
(`go install github.com/goreleaser/goreleaser/v2@latest`), and the
release key at `scripts/.release-signing.secret` with mode 0600
([restore it](releasing.md#back-it-up) if it is not there). In one shell:

```bash
VERSION=v2.0.0
docker login ghcr.io -u WangYihang          # a token with write:packages
helm registry login ghcr.io -u WangYihang   # the same token
gh auth status                              # "Logged in to github.com", scope repo
```

## Before the tag

1. **The checks are green.** `gh run list --branch dev --limit 10` shows
   `completed success` for the last commit in every row. While GitHub Actions
   does not run, every row is red after a few seconds and says nothing: run
   [the same checks yourself](#when-github-actions-does-not-run).
2. **`dev` is in your `main`, and the slow tests pass** here. For a release of
   fixes only, leave out the merge, and look at `--branch main` in step 1:

   ```bash
   git fetch && git switch main && git merge --ff-only origin/main
   git merge origin/dev    # a fast-forward if all fixes of main are in dev
   PLATYPUS_E2E_SLOW=1 scripts/task e2e:run -- --trace off
   ```

3. **A rehearsal works.** It publishes nothing and uses a key of its own:

   ```bash
   scripts/task release:snapshot VERSION=$VERSION
   ```

   It says `verified 39 assets and 20 agent binaries` and ends with
   `snapshot v2.0.0 done`.
4. **Read the release notes** in `build/release/notes.md`. They are made from
   [what is new](whats-new.md): first what an operator must do.
   **If this release fixes a security problem**, write its version into
   `scripts/secure-from`: servers with an older one then tell their administrators
   so. Otherwise leave the file as it is. It says v2.0.0 now; look at it with the
   first release that has a `release.json`, as it must name v2.0.0-rc.3 or later.
5. **An upgrade from the release before works**, server and agent, with a copy
   of real data ([upgrading](upgrading.md)).
6. **Name the version** everywhere, then look at the difference:

   ```bash
   (cd website && pnpm install)
   scripts/set-release.sh $VERSION
   git diff
   ```

   It needs Linux: `sed` and `bash` of macOS are too different. It stops when a
   Chinese page of the site does not follow its English.
7. **Commit and tag, and push only the tag.** Nothing starts from it. `main`
   follows in step 11: its Compose file and pages name images that are not
   there yet. Until then push nothing to `main`, or that push is refused.
   If the commit was made on another branch and picked from there,
   `git rev-parse <commit>^{tree}` must say the same for both.

   ```bash
   git commit -am "chore(release): $VERSION"
   git tag -s $VERSION -m $VERSION           # -a without a GPG key
   git push origin $VERSION
   ```

## The release

**Stop here** until all of this is true. After step 8 people have the files, and
a version cannot be made again.

- Steps 1 to 6 passed, and nothing but step 6 changed since. `git status` is clean
  and `git describe` says `v2.0.0`.
- Nothing else pushes images to `ghcr.io/wangyihang/platypus-server` and
  `-agent` with this version or `latest`: it would replace those of the release.
  Builds of `main` get only the tag `main-<commit>`. Run the two `docker run` of
  step 9 again an hour after the release.
- Release immutability is off (**Settings → General → Releases**): the desktop
  packages are added after the release is public, and GitHub refuses that when
  it is on.

8. **Publish.** This takes an hour or more:

   ```bash
   scripts/task release VERSION=$VERSION
   ```

   It ends with `released v2.0.0`. If it stops before that, nothing is
   announced: fix the cause and run the same command again. It starts from the
   beginning, and only what the build caches hold is faster.

## After it

9. **Look at it as a stranger**, on a machine without your logins:

   ```bash
   curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | PLATYPUS_INSTALL_DIR=/tmp sh
   docker run --rm --pull always ghcr.io/wangyihang/platypus-server:$VERSION --version
   docker run --rm --pull always ghcr.io/wangyihang/platypus-agent:$VERSION --version
   helm show chart oci://ghcr.io/wangyihang/charts/platypus --version ${VERSION#v}
   curl -fsSL https://github.com/WangYihang/Platypus/releases/latest/download/compose.yaml | grep image:
   ```

   The first says `signature on checksums.txt verified` and
   `installed /tmp/platypus-server (v2.0.0)`, both images say `v2.0.0`, and
   the last line names it too; after a repair of an older version it names the
   highest one. If a pull is refused, the package is private: on its page, **Package settings → Change visibility →
   Public**. That is needed once for a new package.
10. **Desktop packages.** `gh run list --workflow desktop.yaml --limit 1` ends as
    `success`; then the release has five more files. If it fails:
    `gh run rerun <id> --failed`. They can also follow
    [later](#desktop-packages-later).
11. **Website, and `main`.** Between the commit of step 7 and this one the
    *Website* check is red, so push both together:

    ```bash
    mkdir -p build/from-release && for p in server agent; do
      gh release download $VERSION -p platypus-${p}_linux_amd64 -O build/from-release/platypus-$p
      chmod +x build/from-release/platypus-$p
    done
    scripts/task build -- go
    cd website
    pnpm test:platforms --versions $VERSION ../build/from-release   # in containers
    pnpm since && pnpm release:save
    pnpm build && pnpm check   # ends with "every file … is in v2.0.0"
    cd .. && git commit -am "docs(website): $VERSION" && git push origin main
    ```

    `test:platforms` needs Linux. Elsewhere leave it out; `pnpm check` then stops
    at `no test of $VERSION`, so run what follows it in the script `check` of
    `website/package.json` by hand, and add the result later.

    Cloudflare builds and publishes the website from `main` by itself, without
    GitHub Actions; when the build fails, the website stays as it was. Step 6 has
    written the version to `versions` in `website/data/docs.yaml`: the web UI of
    the release links to these docs, in both languages. Open one from its user
    menu. After a repair of an older version, `main` needs this line too: change
    `tag` and `label` of its minor version. Then bring all of it back to `dev`:

    ```bash
    git switch dev && git pull && git merge main && git push origin dev
    ```
12. **Python client**, from v2.1.0 on, not before: **Actions → Publish the Python
    client → Run workflow**, from the tag
    ([first time](releasing.md#the-python-client)). Then the
    [TypeScript client](releasing.md#the-typescript-client), the first time by hand.

## When GitHub Actions does not run

For example while the account is locked. A release does not need it:
`scripts/release.sh` builds and publishes everything from your machine and asks
GitHub for no check. What is missing:

| Step | Without Actions |
|---|---|
| 1, 2 | On one machine with Docker, `scripts/task check`, then `PLATYPUS_E2E_SLOW=1 scripts/task e2e:run -- --trace off`, `scripts/task build:targets`, `scripts/task check -- python` and, in `website/`, `pnpm build && pnpm check`. All of them end without an error. Do it before step 6: after it the website does not build until step 11. |
| 10 | The packages follow [later](#desktop-packages-later). The run of `desktop.yaml` fails after a few seconds; that changes nothing in the release. |
| 11 | Works. Look at the check *Workers Builds: platypus* on the commit, and at the website. |
| 12 | [By hand](releasing.md#the-python-client), with a token that is deleted afterwards. |

### Desktop packages later

The release is complete without them: `install.sh`, the images and the website
do not use them, and the release notes say that there is none to download. When
Actions runs again, build them from the tag:

```bash
gh workflow run desktop.yaml --ref $VERSION
gh run list --workflow desktop.yaml --limit 1     # ends as "success"
```

Or by hand, in a clean checkout of the tag on each of Linux, macOS and Windows
(there in Git Bash), as each system builds only its own:

```bash
gh release download $VERSION -p THIRD_PARTY_NOTICES.md --clobber
scripts/task desktop:deps
scripts/task desktop:build LDFLAGS="-s -w -X 'main.Version=$VERSION'"
scripts/package-desktop.sh --version $VERSION     # prints the files it made
gh release upload $VERSION <these files>
```

Afterwards take the sentence *No desktop app to download yet* out of the text of
the release (`gh release edit $VERSION --notes-file <file>`), of
[what is new](whats-new.md) and of its Chinese page.

## Going back

| When | What |
|---|---|
| Before step 7 | Nothing left your machine: `git reset --hard origin/main` throws your changes away. |
| Before step 8 has ended | Delete the draft on the Releases page and the tag: `git push --delete origin $VERSION && git tag -d $VERSION`. Images and chart that were pushed stay under their version until you delete them on their package pages. |
| After it, a fault that people can live with | Fix it and release the next one, v2.0.1. Never publish other files under the same version: servers and agents compare them with what was signed. |
| After it, a fault that does harm | `gh release delete $VERSION` first, so that the install script gives the release before; then delete the image and chart versions, and release the next one. Keep the tag. |
| A server that was upgraded already | [Going back](upgrading.md#from-v200-rc3-to-v200): v2.0.0-rc.3 starts on the same database. The backup is for damaged data. |
