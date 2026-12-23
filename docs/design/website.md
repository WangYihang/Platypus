# The website

The design of the official website ([#493](https://github.com/WangYihang/Platypus/issues/493)), with the platform matrix ([#551](https://github.com/WangYihang/Platypus/issues/551)) and the plugin directory ([#552](https://github.com/WangYihang/Platypus/issues/552)). The site is in `website/`. Nothing is published yet.

```sh
cd website
pnpm install
sh scripts/example-packages.sh   # optional: two example plugins, signed with a throwaway key; needs Rust
pnpm build && pnpm check && pnpm preview   # http://localhost:4321/
```

The address is in one place, `website/site.config.mjs`. Pages link from the root (`/docs/…`); `src/middleware.mjs` puts the path in front.

## Pages

| Page | What it is for | Where the content comes from |
| --- | --- | --- |
| `/`, `/zh/` | What Platypus is, how to install it, what it cannot do yet | The words in `src/i18n`; the globe from the web UI; the grid of squares comes from the test results; the pictures from `docs/screenshots` |
| `/platforms/` | What works on which system | Manifests, `platforms.yaml`, `results.json`, `since.json`, `.goreleaser.yaml` |
| `/changelog/`, `/zh/changelog/` | What changed in each version, and what to do when upgrading. Each has an Atom feed of the releases, `atom.xml` | `CHANGELOG.md`, and the summaries in `data/changelog.yaml` |
| `/plugins/`, `/plugins/<function>/` | Find a plugin, see what it may do before installing it | The signed bundles the server embeds, and the packages in the registry |
| `/plugins/index.json` | The marketplace index a server reads. Written only when there are packages, so not published yet | The same packages |
| `/download/`, `/zh/download/` | The newest release: every program with size and sha256, and how to check a download | GitHub's release API, asked by the build. `data/release.json` when it does not answer; the words in `src/i18n` |
| `/sponsor/`, `/zh/sponsor/` | How to give money, and other ways to help | The words in `src/i18n`; the supporters by hand from Open Collective |
| `/docs/…`, `/docs/v2.0.0-rc.1/…` | The guides, for main and for each release | `docs/`, in the tree and at the tag. Nothing is copied into the repository |
| `/zh/docs/quickstart/` | The quickstart in Chinese | `docs/zh/quickstart.md` |
| `/v1/`, 404 | Where people with old links end up | Written by hand |

The navigation is four tabs, Overview, Platforms, Plugins and Docs, with search on every page (button or `/`). It uses the web UI's header, fonts and colours; the colours are read from its `style.css` during the build. The first page shows further down one square per recorded check, with the failed and the skipped ones visible.

## The first screen

A globe with example hosts turns until one of them is in the middle, and the terminal of that host opens below it and runs a few commands; then the next host. The globe is the web UI's `MapEngine` (`desktop/frontend/src/components/hostmap`), imported as it is, so the dots, the colours and the projection are the same. `Stage.astro` has the hosts and the commands, `stage.ts` shows them bit by bit. The hosts and the output are made up, and the caption says so.

It costs about 20 KB, compressed. The script is loaded when the picture is seen and the page is idle, so the headline and the install command never wait for it; without it the first terminal is there as plain text. It stops when it is out of view, in a hidden tab and with the button, and stands still when the reader prefers reduced motion. A text for screen readers says what it shows. A phone gets the globe above the text of the terminal, no names of hosts but the picked one, and fewer commands.

## The cells of the platform table

A mark opens a box with the version that first had the feature on that system, the last test and what it saw, or the reason why there is none. There is one box for all marks; `src/lib/cells.mjs` writes its sentences, each of them once in the page. `pnpm since` works the versions out from the git tags and writes `data/since.json`, so a build needs no tags. A feature is in a release when that release has its plugin, for that system, with the methods it uses. The core features, and the two that did not work on one system, have their own rules in `scripts/since.mjs`. The page does not say that something was tested in that version.

## Chinese

The first page, the download page, the sponsor page, the quickstart and the changelog exist in Chinese (`TRANSLATED` in `src/lib/i18n.mjs`). Everything else is English, and links to it from Chinese pages are marked 英文, by the middleware. Search covers the English pages only.

`pnpm check` fails when an English text changed and its Chinese one did not follow: `src/i18n/zh.json` holds a hash of the English text each translation was made from. Change the Chinese, then run `pnpm zh:done`. The check also compares the commands of the quickstart. It cannot tell whether the translation is right.

## At a release

Change `RELEASE` in `site.config.mjs`, and run `pnpm since` with the new tag and `pnpm release:save`, which writes `data/release.json`; `pnpm check` fails when the two name different releases. The download page shows a new release with the next build. In `data/changelog.yaml`, give the summary of `Unreleased` the heading and the slug of the release; `pnpm check` fails while a release of version 2 has none. When the new release is fit for the open internet, take the warning away beside the install command: `warning` in both files of `src/i18n`, and the paragraph after the command in `docs/quickstart.md` and `docs/zh/quickstart.md`.

## Generator: Astro, not Docusaurus

Recommended: a new site in plain Astro, and `docs/platypus` (Docusaurus) goes away. The Docusaurus site holds the documentation of version 1, so there is little to keep.

| Need | Docusaurus | Astro |
| --- | --- | --- |
| Landing page, two pages made from data | React pages and a plugin to load the data | Pages that import the data while building |
| Versioned docs | Copies of the docs are committed | A 70-line loader reads `docs/` from the git tag |
| Search without an outside service | A community plugin | Pagefind, an index inside the site |
| What the reader downloads | A React application | HTML, and small scripts for search and filters |

This compares what each needs. I did not build the site in both.

## The platform matrix

A cell joins three sources, and only the third can say "tested":

1. **Meant for**: `runtime.os_targets` in the plugin's manifest.
2. **Limits**: `platforms.yaml` next to the plugin's source, written by whoever changes the plugin.
3. **Tested**: `website/data/results.json`, written by tests, never by hand.

| Cell | When |
| --- | --- |
| Tested | A recorded test passed and no limit is known |
| Works with limits | A limit is written down, or the test failed |
| Expected, not tested | Meant for it, no recorded test |
| Not supported | Not meant for it, or it needs something the system lacks |

```yaml
# examples/plugins/system/sys-example-linux/platforms.yaml
feature: packages            # a row of website/data/features.yaml, or a list of rows
reads: dpkg, rpm or pacman   # what it asks on the host
needs: [systemd]             # what the host must have
limits:
  - { on: [alpine], status: unsupported, text: Does not know apk. }
  - { on: [suse], text: The list stays empty. }   # `on` is a target or an os
probe:                       # how to test it; may be a list
  seed: echo something >> /etc/known   # run on the host first
  method: list_installed
  request: { max_results: 5 }
  expect: packages           # must not be empty in the answer
  contains: something        # must be in the answer
```

Rows are in `website/data/features.yaml`, columns in `website/data/platforms.yaml`. A plugin whose feature is not a row still appears, under "Other plugins". The table in [CROSS_PLATFORM.md](../plugins/CROSS_PLATFORM.md) is written from the same files by `pnpm docs:matrix`. `pnpm check` fails when that table is out of date, a plugin has no `platforms.yaml`, a limit names an unknown platform, a result is older than the plugin's version, the plugins marked `optional: true` are not those the server leaves out by default, or a failed test has no written reason.

**Tests.** `pnpm test:platforms [target …]` starts a real server and a real agent in one container per distribution and calls every plugin that has a probe. The last run (2026-12-22, amd64, seven distributions) recorded 153 passed checks, 7 failed and 15 skipped. The skipped ones are systemd and the journal, which a container does not run, and containers on Arch, whose Podman does not start on the test machine. The failed ones are the packages of openSUSE and Alpine, and the firewall on hosts that have iptables as well. openSUSE and the firewall are fixed in the source of the plugins; the tests pass only once the new versions are signed and staged. The tests on real machines ([#489](https://github.com/WangYihang/Platypus/issues/489)) can write the same file with `"environment": "vm"`; they are what can fill macOS, Windows, services, reboots and upgrades.

## The plugin directory

One entry is one function, such as "See disk usage", with its packages for each system: plugins with the same `feature` are one entry. Its page shows each package with its own permissions.

The risk badge is the web UI's own (`desktop/frontend/src/lib/capabilities.ts`): the highest risk among the permissions, with the names of the permissions that cause it beside it. The list explains the scale above the entries, folded; the link on a plugin's page opens it.

The index keeps the server's format (`internal/core/plugin/catalog.go`) with two more fields, `manifest_sha256_hex` and `os_targets`, which today's servers ignore. Built-in plugins are shown on the site but are **not in the index**: a server would offer to install what it already has. Permissions come from each manifest, in the words of the web UI, whose `capabilities.ts` is imported.

A real server was pointed at the draft's index and installed the Echo example through its web UI.

**The signature covers the manifest** since #568 ([signed-manifest.md](signed-manifest.md)), so the permissions shown for a plugin in the registry are the ones its publisher signed; the registry takes no others. Before outside plugins are listed:

1. Done: the site keeps its own copy of every reviewed package, instead of linking to the author's files.
2. *(done, #568)* The server refuses plugins whose signature does not cover the manifest, so it needs no `manifest_sha256_hex`.
3. The index is signed with a key of its own, and the server verifies it. The index carries publishers' keys, so whoever can change it can make a server trust a new publisher.

**Submitting a plugin** is a pull request that adds a file to `website/registry`; [PUBLISHING.md](../plugins/PUBLISHING.md) is the guide for authors and reviewers. The registry is empty, and submissions stay closed until points 2 and 3 are done.

| Part | What it does |
| --- | --- |
| `registry/<id>.yaml`, `registry/schema.json` | The addresses and sha256 of the three files of each version, the publisher's key, the category |
| `scripts/registry.mjs` | Reads the entries, downloads, compares and verifies; used by the build and by the check |
| `scripts/download.mjs` | https only, public addresses only, also after a redirect; limits for size and time |
| `scripts/check-registry.mjs` | The report for the reviewer, with the difference to the version before; refuses a changed old version |
| `scripts/inspect-plugin` | A small Go program: the agent's own code reads the manifest, verifies the signature and looks at the imports of the wasm |
| `scripts/registry.test.mjs` | Tests with packages signed by keys made for the test, `pnpm test` |

The reviewed copies are not in git. The sha256 of all three files is, so it does not matter who serves them: the build takes the copy of the published website first and the author's file only when that is missing. A plugin whose author has gone stays installable. A copy exists from the first publishing on; before that, only the author has the files.

The website reads a manifest in JavaScript, the agent in Go. A manifest that means one thing here and another there could hide a permission, so the check compares what both have read and refuses a difference.

## Hosting

The build is a folder of static files, so every option works and moving later is cheap.

| Option | For | Against |
| --- | --- | --- |
| GitHub Pages | No new account, no new service with access to the repository | No preview per pull request, no response headers of our own; deploys through Actions, which has no runners at the moment |
| Cloudflare | Previews, headers, redirects | Another account to look after |
| Vercel | Previews; version 1's site was there | Another account; the free plan is for non-commercial use |

**Publishing** is a workflow that somebody starts by hand, `.github/workflows/pages.yaml`. It takes main, builds and checks it with `website.yaml` and deploys it. Before the first run, set *Settings > Pages > Source* to *GitHub Actions*.

**Cloudflare Workers** serves the site for now, since GitHub Actions has no runners. It is connected to the repository and publishes main by itself: root directory `website`, build command `pnpm build`, deploy command `npx wrangler deploy` and the build variable `NODE_VERSION` 26. GitHub Pages would need `SITE_URL=https://wangyihang.github.io/Platypus`, or styles and pictures are looked for in the wrong place. Everything else is in `website/wrangler.jsonc`.

## Decisions

Made by the owner on 2026-12-22.

| Question | Decision |
| --- | --- |
| Hosting | GitHub Pages |
| Domain | One the owner controls, not named yet. No server is told to use the index before that: the address ends up in servers' settings |
| Languages | English; the first page and the quickstart also in Chinese (2026-12-23) |
| Official index on by default | No. The operator sets `--plugin-index`. On by default also means that every server calls the site every 15 minutes, which is the operator's choice |
| Who may submit plugins | Anyone, by pull request; the owner reviews every version |
| Light mode | No. The web UI and its pictures are dark only |
| Old site | `docs/platypus` and its workflow are removed |

## The old site on Vercel

`platypus-reverse-shell.vercel.app` still shows the documentation of version 1. To redirect it once the new site is live, with the account that owns the Vercel project (not tried):

1. In the project, *Settings > Git*: disconnect the repository, so that no push replaces the redirect.
2. In an empty folder, write `vercel.json`:

   ```json
   { "redirects": [{ "source": "/(.*)", "destination": "https://platypus.execve.workers.dev/v1/", "permanent": false }] }
   ```

3. In that folder run `npx vercel link`, choose the existing project, then `npx vercel deploy --prod`.
4. Open an old address, such as `/getting-started/`: it must end at the new `/v1/` page. When the domain is chosen, change the address and deploy again; `"permanent": true` can wait until then.

## Build order

1. Done: decisions, the CI job, Dependabot, the workflow for GitHub Pages.
2. Publish, when the owner has seen the pages. Then the domain.
3. Matrix results from real machines, with #489.
4. The signed manifest (#568), and the index signature in the server.
5. Done: the registry and its check. Open: the first outside plugins, after 4. Then reconsider the default.
6. When 2.0.0 is out, `/docs/` shows the newest release and main moves to `/docs/next/`.
