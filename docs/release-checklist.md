# Release checklist

For the maintainer: a release, in this order. The example is v2.14.0. What stands
behind the steps is in [releasing](releasing.md).

**You need** Go, Rust, Node with pnpm, Python 3.11, Java 11, Docker with buildx, `gh`,
`helm` ([from its own site](https://helm.sh/docs/intro/install/): one built with
`go install` does not know its Kubernetes version) and `goreleaser`
(`go install github.com/goreleaser/goreleaser/v2@latest`), and the
release key at `scripts/.release-signing.secret` with mode 0600
([restore it](releasing.md#back-it-up) if it is not there).

## The short list

1. **Bring `dev` into your `main`**, and [test it](#what-to-test). For a release of
   fixes only, leave out the merge:

   ```bash
   git fetch && git switch main && git merge --ff-only origin/main
   git merge origin/dev    # a fast-forward if all fixes of main are in dev
   ```

2. **If it fixes a security problem**, write its version into `scripts/secure-from`:
   servers with an older one then tell their administrators so. Otherwise leave it.
3. **Name the version**, read the difference, commit. This needs Linux: `sed`
   and `bash` of macOS are too different.

   ```bash
   VERSION=v2.14.0
   (cd website && pnpm install) && scripts/set-release.sh $VERSION
   git diff
   git commit -am "chore(release): $VERSION"
   ```

   From here to the end push nothing else to `main`: its Compose file and pages
   name images that are not there yet.
4. **Log in**, and have a [token of PyPI](releasing.md#the-token-of-pypi) at hand:

   ```bash
   gh auth login
   docker login ghcr.io -u WangYihang          # a token with write:packages
   helm registry login ghcr.io -u WangYihang   # the same token
   npm login
   ```

5. **Release:**

   ```bash
   scripts/task release:all VERSION=$VERSION
   ```

   It makes all checks, a rehearsal and the packages, and stops. Then read
   `build/release/notes.md` and its list of what goes where, and type the version.
   The release takes an hour or more; at the very end npm asks for your one-time
   code. To see every step without publishing: `-- --dry-run` behind it.
6. **Afterwards**, by hand: [upgrade your servers](upgrading.md); delete the tokens,
   `npm logout`; bring `main` back to `dev`; look at the website and at the check
   *Workers Builds: platypus* on the commit.

   ```bash
   git switch dev && git pull && git merge main && git push origin dev
   ```

## When it stops

**Repair what it names, and run the same command again.** It looks up what is public
on GitHub, ghcr.io, PyPI and npm, skips that, and goes on. It asks for the version
again if something is still to be published.

| It says | What to do |
|---|---|
| a list of problems | Nothing was published. Each has its remedy beside it. `scripts/task release:check VERSION=…` makes only these checks. |
| a fault in the rehearsal | Nothing was published. After a new commit it starts from the beginning. |
| FAILED at *GitHub Release, images, chart* | The release is still a draft. Run it again: what was uploaded is replaced. If the repair needs another commit, [go back](#going-back) first. |
| FAILED at *Seen from outside* | `… is not public`: open the package on GitHub, **Package settings → Change visibility → Public**, once for a new package. `something else pushed it`: find out what; a build of `main` may only push `main-<commit>`. Then `scripts/task release:verify VERSION=…`. |
| FAILED at *Website and main* | The release is fine. `release:website` does only this. If `main` has new commits: `git merge origin/main`, and again. |
| FAILED at *PyPI* or *npm* | The release is fine. `release:clients` does only this, also days later. |
| `this version is there with other content` | Stop. Find out who uploaded it, from **Manage → History** on PyPI or from npm. A version can never be replaced; the next one is the way out. |

## What to test

`gh run list --branch dev --limit 10` shows `completed success` for the last commit in
every row. While GitHub Actions does not run, every row is red after a few seconds and
says nothing. Then run the checks on a machine with Docker, before step 3:

```bash
scripts/task check && scripts/task check -- python && scripts/task build:targets
(cd website && pnpm build && pnpm check)
```

In both cases:

```bash
PLATYPUS_E2E_SLOW=1 scripts/task e2e:run -- --trace off
scripts/task test:many-hosts      # Linux with Docker, about four minutes
```

The last one says so if the server makes people wait while
[many hosts connect at once](releasing.md#many-hosts-at-once). **Try the upgrade**
from the release before too, server and agent, with a copy of real data
([upgrading](upgrading.md)). After an update of `ironrdp-connector`, look at
`desktop/rdp-client/osv-scanner.toml`: its exceptions may no longer be needed.

## Desktop packages

When the release is public, `desktop.yaml` adds five files to it. The release is complete
without them, and its notes say that there is none to download. If the run fails, or
once Actions runs again:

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

## A repair of an older version, or a pre-release

`release:all` leaves `main`, the website and everything called *latest* alone. For a
repair, change `tag` and `label` of its minor version in `versions` of
`website/data/docs.yaml` on `main` afterwards.

## Going back

| When | What |
|---|---|
| Before you typed the version | Nothing left your machine: `git reset --hard origin/main` throws your changes away. |
| Before the release is public | Delete the draft on the Releases page and the tag: `git push --delete origin $VERSION && git tag -d $VERSION`. Images and chart that were pushed stay under their version until you delete them on their package pages. If `sdk/go/$VERSION` is on GitHub, the version is used up: Go never forgets it. |
| After it, a fault that people can live with | Fix it and release the next one, v2.14.1. Never publish other files under the same version: servers and agents compare them with what was signed. |
| After it, a fault that does harm | `gh release delete $VERSION` first, so that the install script gives the release before; then delete the image and chart versions, and release the next one. Keep the tag. On PyPI **yank** the version, and on npm `npm deprecate platypus-client@<version> "<why>"`. |
| A server that was upgraded already | [Upgrading](upgrading.md) says for each version whether the one before starts on the same database. If not, restore the backup. |
