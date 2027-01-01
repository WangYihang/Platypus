# The website

The design of the official website ([#493](https://github.com/WangYihang/Platypus/issues/493)), with the platform matrix ([#551](https://github.com/WangYihang/Platypus/issues/551)) and the plugin directory ([#552](https://github.com/WangYihang/Platypus/issues/552)). The site is in `website/`. Cloudflare builds and publishes it from main, at https://platypus.overflow.host.

This is the website of a product. For every element, ask whether a new visitor needs it to decide or to start. What is still being built, what is missing and how the project works inside belong in the docs, the changelog or the issues. A limit that a user has to know stands where the choice is made: the test version beside the commands and on the download page, a system without a recorded test beside that system in the quick start and on the Compatibility page.

Wording: plain. Headings are names of things ("Terminal and files"), sentences say what it does; no slogans, no promises, no phrases for effect.

```sh
cd website
pnpm install
sh scripts/example-packages.sh   # optional: two example plugins, signed with a throwaway key; needs Rust
pnpm build && pnpm check && pnpm preview   # http://localhost:4321/
```

The address is in one place, `website/site.config.ts`. Pages link from the root (`/docs/…`); `src/middleware.ts` puts the path in front.

## TypeScript

The pages and the scripts are TypeScript. `pnpm check` runs `astro check` and `tsc -b`, with `strict` and `noUncheckedIndexedAccess`.

- Node runs the scripts as they are, by removing the types, so there is no build step. That needs Node 22.18 or newer, and only syntax that can be removed: no `enum`, no parameter properties.
- `src/lib/data.ts` reads the files the site is made from. Each is compared with a schema once, there; everything else uses the types. A new file or field goes there first.
- The words of a page are YAML. `scripts/texts.ts` writes them all to `.texts.json` whenever Astro starts, and TypeScript reads the keys from it: a key that is misspelt, or missing in one of the languages, does not compile. What is left over in the Chinese is found by `scripts/zh.ts`, also part of `pnpm check`.
- What comes from the web UI is imported from `desktop/frontend/src` and checked by the web UI's own rules, in `tsconfig.webui.json`. Another file from there has to be added to its list.

## Pages

| Page | What it is for | Where the content comes from |
| --- | --- | --- |
| `/`, `/zh/` | What Platypus is, one look at it, and who is behind it | The words in `src/i18n`; the globe from the web UI; the clips from `MEDIA` |
| `/features/`, `/zh/features/` | What one can do with it, with links to the docs | The words in `src/i18n`; the pictures from `docs/screenshots`; the number of tested distributions from the results |
| `/quickstart/`, `/zh/quickstart/` | Start the server, create the first admin, add a host | The words in `src/i18n`; the commands from `docs/install.md` |
| `/demo/` | Try the web UI in the browser, on invented data | `desktop/frontend/demo`, from the same commit; see [below](#the-demo-in-the-browser) |
| `/try/`, `/zh/try/` | Look at Platypus in containers, without installing anything | The words in `src/i18n`; the commands from `docs/install.md` |
| `/platforms/`, `/zh/platforms/` (Compatibility) | Does it run on my system, which versions work together, what does each feature do there | `.goreleaser.yaml`, `desktop.yaml`, `.release.json`, manifests, `platforms.yaml`, `results.json`, `since.json`; the words in `src/i18n` |
| `/changelog/`, `/zh/changelog/` | What changed in each version, and what to do when upgrading. Each has an Atom feed of the releases, `atom.xml` | `CHANGELOG.md`, and the summaries in `data/changelog.yaml` |
| `/blog/`, `/blog/<slug>/`, and both below `/zh/` | News, such as a release. Each language has an Atom feed, `atom.xml`. Not there, and not linked, while no post is published | `website/blog/`, see [writing a post](#writing-a-post) |
| `/plugins/`, `/plugins/<function>/`, and both below `/zh/` | Find a plugin, see what it may do before installing it | The signed bundles the server embeds, and the packages in the signed index; the words in `src/i18n` |
| `/plugins/index.json`, `.minisig` | The signed index a server reads. There is none yet | `data/plugin-index.json`, which the maintainer signs ([plugin-directory.md](plugin-directory.md)) |
| `/plugins/downloads.json` | How often servers downloaded each plugin, from 20 on, for the next build ([plugin-downloads.md](plugin-downloads.md)) | The database `platypus-downloads`, read by `worker.ts` |
| `/download/`, `/zh/download/` | The newest release: every program with size and sha256, and how to check a download | GitHub's release API, asked by the build. `data/release.json` when it does not answer; the words in `src/i18n` |
| `/sponsor/`, `/zh/sponsor/` | How to give money, and other ways to help | The words in `src/i18n`; the sponsors from Open Collective |
| `/usage-statistics/`, `/zh/usage-statistics/` | What a server sends if its administrator agrees, the totals, and the privacy notice for it ([design](usage-statistics.md)). Not linked and not in search engines until releases have an address to send to | The totals from the receiver, asked by the build; the fields from `internal/usage/fields.json`; the words in `src/i18n` |
| `/docs/…`, `/docs/v2.0.0-rc.1/…`, and below `/zh/` where the tag has `docs/zh` | The guides, for main and for each release ([versions](#the-docs-of-a-release)) | `docs/`, in the tree and at the tag. Nothing is copied into the repository |
| `/docs/install/` | The shortest commands for each way to run the server | `docs/install.md`; the quick start takes its commands from it |
| `/zh/docs/install/`, `/zh/docs/quickstart/` | The same page and the quickstart in Chinese | `docs/zh/` |
| `/v1/`, 404, and both below `/zh/` | Where people with old links end up | The words in `src/i18n`. The build moves the Chinese one to `zh/404.html`, where Cloudflare looks for it |

The navigation is eight tabs, Overview, Features, Demo, Quick start, Platforms, Plugins, Docs and Download, with search on every page (button or `/`). It uses the web UI's header, fonts and colours; the colours are read from its `style.css` during the build. On a phone the tabs take up to two rows, and Overview is left out: the name above them leads there.

The first page has, in this order: the first screen with the buttons and the figures, six functions, the section on cloud agents, a film if there is one in the language, the comparison, the comments, the contributors and sponsors.

## The first screen

A globe with example hosts turns until one of them is in the middle, and the terminal of that host opens below it and runs a few commands; then the next host. The globe is the web UI's `MapEngine` (`desktop/frontend/src/components/hostmap`), imported as it is, so the dots, the colours and the projection are the same. `Stage.astro` has the hosts and the commands, `stage.ts` shows them bit by bit. The hosts and the output are made up, and the caption says so.

It costs about 20 KB, compressed. The script is loaded when the picture is seen and the page is idle, so the headline and the buttons never wait for it; without it the first terminal is there as plain text. It stops when it is out of view, in a hidden tab and with the button, and stands still when the reader prefers reduced motion. A text for screen readers says what it shows. A phone gets the globe above the text of the terminal, no names of hosts but the picked one, and fewer commands.

## Pictures

Under the first screen, `Screens.astro` shows six functions, each with one sentence, a link to its guide, and a silent clip of 6 to 8 seconds of the web interface. On a wide window the clip stays in the middle while the texts go by; on a phone it is a plain sequence that shows a square part of each clip.

The clips are at `MEDIA`, as `pain-<name>-<zh|en>-v1.mp4` (1824x1140, H.264, no sound), and their posters, the last frame, are in `website/public/pains` under the same name. One, `task-phone`, is square and only for a phone. A changed clip gets a new version in its name. `MEDIA_URL` sets another address for a preview, and its server must answer range requests. A poster is fetched when it comes near, and a clip when its turn comes: it plays once, ends on its poster, and stops when it is out of view. With reduced motion, with a data saver or when a clip does not come, the poster is all there is; the button beside the marks plays the clip anyway. They are recorded from a released server with made-up data, so a claim in the texts must be true for that release.

The pictures on the other pages are from `docs/screenshots`, taken with `task e2e:screenshots` and made-up data. A Chinese page shows the picture of the same name in `docs/zh/screenshots`, and the English one if there is none. The same run takes both: it changes the language of the page as it stands. It needs a Chinese font on the machine; the ones in the repository were taken with Noto Sans CJK.

## Films

`data/films.yaml` lists the films, with the page of each; its head explains the fields. The files are in a public bucket behind `MEDIA` (`site.config.ts`), not in the repository, and their posters are in `public/films`. The first page shows a diagram from the film instead of its cover, `<name>-diagram.webp`: the covers are made for a list of films and are too loud between the other sections. The player is [teevy](https://www.npmjs.com/package/@agentoria/teevy), one script from `PLAYER` (`site.config.ts`), so a new version of it needs no change here. `Film.astro` puts its element, `<teevy-player>`, around an ordinary video with a cover; without the script the browser plays the film. Nothing of the film is fetched before it plays, and a cover only when it comes near the screen. The styles in `Film.astro` keep the place of the row below the film, so nothing moves when the script comes; they are those of teevy's README. A shared link names the film by its `id`, so a new file name does not break it.

- A film is shown from the release on that it names, by the newest release that the build knows, and not in the docs of older ones. A page shows films in its own language only.
- `/videos/` and `/zh/videos/` list all films (`Videos.astro`). A film with `only_listed` is only there. One with `replaced_by` is not there, and its old address there leads to the other film.
- A film with `on: /#cloud-agent` takes the place of the picture in the section on cloud agents (`docs/screenshots/ai-agents.webp`).
- `Doc.astro` puts a film into a guide. The Markdown does not know of it, so GitHub and *Help* in the web UI, which may have no internet, show none.
- Below a film, visitors mark a moment as useful, funny and so on, and see the marks of others and how long the film was watched. The server that has the player's script keeps this, only as totals; it is asked for it when the film comes near the screen. There a film is `<id>-en` or `<id>-zh`, as the two differ in length. `/videos.json`, written from `films.yaml` in the build, tells the server which films there are.
- `chapters` in `films.yaml` are the sections on the time line. The build writes them to `/films/<name>.vtt` for the player, on this site and not at `MEDIA`, as a browser takes no text track from another one. It stops when the first does not begin at 0:00, a time does not rise or is not before the end, or a title is missing. The player waits for this file; when it is not there, it comes without chapters. When a film is cut anew, its chapters have to follow, in each language by itself.
- For a preview with another server, set `PLAYER_URL` in the build.
- Upload a film before the site that names it is published: the build does not ask whether the file is there.
- For a preview with local files, build with `MEDIA_URL=http://127.0.0.1:4399/platypus`. The server there must answer range requests.

## The cells of the platform table

A mark opens a box with the version that first had the feature on that system, the last test and what it saw, or the reason why there is none. There is one box for all marks; `src/lib/cells.ts` writes its sentences, each of them once in the page. `pnpm since` works the versions out from the git tags and writes `data/since.json`, so a build needs no tags. A feature is in a release when that release has its plugin, for that system, with the methods it uses. The core features, and the two that did not work on one system, have their own rules in `scripts/since.ts`. The page does not say that something was tested in that version.

## Figures and comments

The figures on the first page are in the first screen, below the buttons (`Figures.astro`). They come from the GitHub API during the build (`scripts/figures.ts`), or from `data/figures.json` when GitHub refuses. The comments, further down, are in `data/comments.yaml`, word for word, with a link to the original. All of them were written about version 1, which the page does not say; each has its day, and none that describes the old tool is shown. The pictures of who wrote them come with those of the contributors. To remove one, delete its entry. `pnpm figures:save` saves the present figures and compares the comments with the originals.

## Features that are not released

`/features/` has one sentence for each function, and the first page fewer. What no release has yet is not on them: add it with the release.

## Contributors and sponsors

`scripts/people.ts` asks GitHub and Open Collective during the build and writes `.people.json` and the pictures in `public/people/`, so that a visitor's browser asks nobody else. When one of them does not answer, or a picture is missing, the copy in `data/people.json` and `data/people/` is used; `pnpm people:save` writes it. The number of contributors among the figures is the length of this list. The README shows `/people/contributors.png`, all contributors in one picture, made by the same script.

Contributors are in GitHub's order, without bots. Who gave money without a name, as "Guest" or "Incognito", is only counted.

**Levels.** `scripts/sponsors.ts` works them out from the payments in the public GraphQL API of Open Collective, in US dollars: 5, 25 and 100 a month.

- A monthly payment counts for one month, a yearly one and a one-off one for 12 months at a twelfth. What runs at the same time is added up.
- Of a payment that repeats, only the last one counts. While it goes on, it lasts 7 days longer, for cards that are charged late. A cancelled or paused one ends with the time that was paid.
- Payments that were refunded or are disputed do not count.
- The end is a day of the month in UTC, and the first day without the level.

The level is worked out at the build, and the site is built on a push to main only. Without a push, a level starts late and ends late; the sponsor page says that a change can take some days.

**By hand.** `data/people.yaml` leaves somebody out, changes the name, the link, the logo or the level up to a day, and adds sponsors from outside of Open Collective. It is also for people who ask not to be shown. Everybody who pays appears by himself with the next build, and there are accounts that sponsor projects only to get a link; look at the list in the build log.

Names, links and pictures come from strangers. Pictures are taken from `avatars.githubusercontent.com` and `images.opencollective.com` only, read only as JPEG, PNG, GIF or WebP, and made again as small WebP files, so an SVG is never passed on. Links must be https; those of sponsors have `rel="sponsored"`, as search engines ask for links that came with money. A dark logo without a ground of its own gets a light tile.

## Install

The first page has no commands, only buttons to the quick start, the demo in the browser and the docs. The demo says itself that its data is invented, and the quick start links to the one in containers. A section has a title that names what Platypus does, one sentence, the picture or film and at most one link: limits and conditions are in the guide behind it.

`docs/install.md` is an ordinary page. Each section that begins with commands is one way to run the server, so the one on removing it, which begins with text, is none; `Doc.astro` shows them as tabs and follows the `#` of the address, and without a script they stand one below the other.

`/quickstart/` is the short path for newcomers, in three steps. It has six choices: Linux and macOS are the one file, Windows is the `.exe` of the release, and the others are ways of `docs/install.md`. `src/lib/system.ts` reads the system from the user agent, here and on the download page, and the quick start marks and chooses it. Phones and unknown systems get Linux without the mark. The choices are radio buttons, so they work without a script and with the arrow keys; a choice by hand goes into the address after the `#`, for sharing, and nowhere else.

Under step 3 a container can take the place of the host. Its command, too, is in `docs/install.md`, and the visitor pastes the install command of the server into the shell it opens.

The Compose way downloads `compose.yaml` of the newest release, which is `deploy/compose/quick/compose.yaml` with the version of the release. It has a folder of its own because Docker Compose would take it instead of `docker-compose.yml` beside it.

`scripts/check-install.ts`, part of `pnpm check`, fails when the versions on the page, in both Compose files, in the chart and in `RELEASE` differ, when the quick file is less strict than the full one, when the page names a file or a setting that does not exist, and when the built quick start shows other commands than the page. It runs none of the commands: at a release, run them once from an empty folder.

## The demo in the browser

`/demo/` is the web UI itself, without a server; [browser-demo.md](browser-demo.md) has its world. `pnpm build` ends with `pnpm build:demo`, which installs the packages of the web UI and writes the demo into `dist/demo/`. Nothing of it is committed, and `pnpm dev` does not have it. `pnpm check` fails when it is missing, as every page links to it.

- There is one copy for both languages. The link says which one, `?lang=zh` or `?lang=en`, and without that the browser decides. The canonical address has neither, so search engines see one page. The search of the site does not have it.
- It is of the commit that the site is built from, so between two releases it can show what the newest release does not have.
- Measured on two processors with empty caches: the build of the site takes 44 seconds instead of 31, and 41 MB in 1,100 files instead of 32 MB in 720. No file is larger than 1.3 MB; Cloudflare allows 25 MB. A visitor loads about 700 KB, compressed, and only after the click.
- The files have no rule in `_headers` that keeps them for long: Cloudflare would send it with a 404 too, and a browser would then miss that file for as long.

## The demo in containers

`/try/` is for visitors who want to look, and who do not want to run an unknown program on their machine. It has a page of its own, because none of the three steps of the quick start applies to it, and because it says what the containers may do and what leaves the computer. The quick start links to it; the first page and the navigation do not. The pages call it the local demo. Its commands are the `sh` blocks of `docs/install.md`; the `bash` ones there are the ways to install.

`deploy/compose/demo/compose.yaml` should stay short enough to read before running it. Decisions in it:

- The password and the token for the hosts are made at the first start by a container without a network, and `docker compose logs password` shows the password. The file has neither.
- One container on the internal network fetches the agent and the invitation from the server. So the hosts need no download tool and no internet, and are the plain images of Debian, Rocky Linux and Ubuntu. That first request does not check the certificate, as there is nothing yet to check it against; only the containers of the demo are on that network. All hosts need `bash`: the terminal of 2.0.0-rc.1 does not open without it, for example on Alpine.
- The hosts run the agent as root without any capability. Files, terminal, processes, packages and users work with that.
- `internal` takes the route to the internet from the hosts, and `isolated`, which needs Docker 28, the address of the computer on that network. The server cannot be on an internal network alone, as Docker publishes no port there. Its other network has no masquerading, so no answer from the internet reaches it, and it can look up no names. It can still reach services of the computer that listen on all addresses.
- The hosts hold invented mistakes, so that a visitor finds something. The scripts for them are at the end of the file, as inline `configs`. They run at every start, because the file systems of the hosts begin anew after `down`. A mistake that needs a capability, for example a file with one, is left out. The invented secrets have the form of no provider's keys, as other people's scanners read this repository. The processes with the names of a web server, a database and a cache accept connections and have nothing behind them.
- Some mistakes are there for the release after 2.0.0-rc.1, which finds more by itself: the sudo rule, the cron line that downloads a script, and the certificate about to expire. The page lists only what the pinned release shows. That release has no setting that starts a scan, so the page names the buttons.

`check-install.ts` compares the protections with this list, and `deploy/compose/demo/smoke-test.sh` starts the demo twice, looks for the expected findings on each host and removes it. Run it at a release: it fails when a rule or a title changed, and then the list on the page needs a look too.

## The docs of a release

From v2.2 on the server carries these guides and shows them under *Help*: `desktop/frontend/vite/guides/` takes the pages of `data/docs.yaml` into the web UI. The web UI of v2.1 links to the guides here, those of the version that the server runs, in its language (`desktop/frontend/src/lib/docsLinks.ts`); later ones do so before anyone signed in, and for the upgrade to a new version. v2.1.0, its repairs and its release candidates share `/docs/v2.1/`, which shows the newest of them: so a repair needs no address of its own, and the text gets better, not older. `scripts/set-release.sh` writes the entry into `versions` of `data/docs.yaml`; `scripts/release.sh` and `pnpm check` stop without it. Any other build links to the pages of main. Between the release and the next build of the site, the 404 page leads on to the same page of main.

`pnpm test` finds the page and the section of every link of the UI in `docs/`, and the page in `docs/zh`. To send the links elsewhere, for example to docs inside the server ([#661](https://github.com/WangYihang/Platypus/issues/661)), change `guideURL`.

## Corrections to the docs of a release

The docs of a release come from its tag, so they do not change. When something in them turns out to be wrong, correct the guide on main and add an entry to `corrections` in `data/docs.yaml`: the `version`, its `pages`, what is wrong in English (`en`) and Chinese (`zh`), and the section on main that has it right (`link`), or that of a later release (`in`) when main no longer has it. Each of these pages then shows it at the top, in both languages when the release has no Chinese page. `pnpm check` fails when the release, a page or the section does not exist.

## Chinese

The pages of the site exist in Chinese (`TRANSLATED` in `src/lib/i18n.ts`). So do all docs of the main branch that `data/docs.yaml` lists, as `docs/zh/<file>`, and those of a release whose tag has them. The rest is English. On a Chinese page the middleware leads every link to the Chinese version of its page, or marks it 英文 when there is none.

What is said about one plugin has its Chinese in `src/i18n/directory.zh.yaml`: the functions, what each plugin reads and needs, its limits, what the tests recorded, the permissions and their risk. It cannot be in `plugin.yaml`, which is signed. The text of the author stays English, and so does a plugin by somebody else.

**Search.** Pagefind makes an index for each language. A Chinese page searches the Chinese one first, then the English one for pages that have no Chinese, whose results are marked 英文. It finds Chinese words without spaces between them. All words of a search must be on the page, so a whole question often finds nothing.

**Which language a visitor gets.** A small script in the head of every page that exists in both languages (`Base.astro`) reads `navigator.languages`. If Chinese stands there before English, an English address moves on to the Chinese one, before anything is painted. A Chinese address stays for everybody, as somebody chose the link to it. The language button is remembered in `localStorage` (`platypus-language`) and from then on decides instead of the browser, in both directions. A page reached with Back stays as it was, and so does one reached with the button, by its referrer, so that a click also counts without storage. Crawlers are not moved, and without a script every address shows its own page. `pnpm test:language` checks in Chromium what a visitor would miss most, the place and the search included, on pages of the site and one that exists only for the test. It needs Playwright, which `pnpm install` does not bring.

**The language button keeps the place.** The other page opens at the section that was being read, as far into it as before; for one click, in the same tab. The script finds the section by its number, as both languages have the same headings. If they differ, the page opens at the top.

The headings of the Chinese docs pages get the ids of the English ones, so a link with a `#` leads to the same place in both. In the Markdown, links between Chinese files use the Chinese headings, as GitHub needs them; the build changes them.

**When the English changes.** `src/i18n/zh.json` holds a hash of the English text each translation was made from. For the pages of the site, and for `docs/install.md` and `docs/quickstart.md`, `pnpm check` fails when the English changed and the Chinese did not follow. Change the Chinese, then run `pnpm zh:done`. For the plugin directory it compares each function, plugin and permission by itself, so a new plugin needs its Chinese before the check passes. The check also compares the commands of the docs pages. It cannot tell whether the translation is right.

**The same code in several languages.** Write one block after the other with nothing in between, each with the name of its language after the fence: `python`, `go`, `ts`, in this order. On GitHub they stand below each other. On the website and under *Help* in the web UI they become tabs, and the chosen language stays for the whole page and the next visit (`src/lib/tabs.ts`; the list of languages is `CODE_LANGUAGES` in `desktop/frontend/src/lib/guideText.ts`).

**Adding a guide.** The website is for people who use Platypus. Guides for plugin authors and contributors are not in `data/docs.yaml`: they stay on GitHub, in English only. The other guides change too often for that rule, so a translation of them may stay behind.

1. Translate `docs/<file>` into `docs/zh/<file>`, with the same path below it, the same headings in the same order and the same blocks of commands. The file must be in `data/docs.yaml`. Links are those that work on GitHub; the website leads them to the Chinese pages.
2. Run `pnpm zh:done docs/zh/<file>` in `website/`. It writes the hash and the day into `zh.json`. Without it `pnpm check` fails, once, for whoever adds the guide.
3. Nothing else: the page, the menu, the language button and the links to it follow from the file.

When the English changes later, `pnpm check` passes and lists the guide as older. Its page says at the top that the English version is newer, with a link and the day of the version it was translated from. After bringing it up to date, run step 2 again; `pnpm zh:done` without a name does not touch guides. A link to a heading that moved is listed too, and does not fail, as long as the guide at one end of it is older.

## Writing a post

1. Write `website/blog/<slug>.md` in English and `website/blog/zh/<slug>.md` in Chinese, with the same headings in the same order. The slug is the address: small letters, digits and hyphens. The front matter is `title`, `description`, `date`, `draft` and, if you like, `author`. The title is not repeated in the text.
2. Links to docs and pictures are written as on GitHub, and in both languages to the English file: `../../docs/alerts.md#rules`, from `zh/` with one more `../`. The Chinese page leads to the Chinese guide. Pages of the site are `/features/`. In Chinese, bold text that ends in "…" needs a punctuation mark after it, or the asterisks stay.
3. With `draft: true` only `pnpm dev` shows the post, marked as a draft. A build leaves it out everywhere.
4. To publish it, set the `date` (`2026-12-31`) and `draft: false` in both files, and merge to main. The build fails when a language, the date or the description is missing. The link in the footer comes with the first post. The tabs have none, as it would take a third row on a phone.

## At a release

The commands are in the [release checklist](../release-checklist.md). `RELEASE` in `site.config.ts` names the release. After the release, `task release:website` runs `pnpm since` with the new tag and `pnpm release:save`, which writes `data/release.json`; `pnpm check` fails when the places that name a release differ. The download page shows a new release with the next build. `scripts/set-release.sh` gives the summary of `Unreleased` in `data/changelog.yaml` the heading and the slug of the release; `pnpm check` fails while a release of version 2 has none. When the new release is fit for the open internet, take the warning away beside the commands: `warning` in both files `src/i18n/landing.*.yaml`, which the quick start and the download page show, and the paragraph after the command in `docs/quickstart.md`, also in `docs/zh/`.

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
# plugins/system/sys-example-linux/platforms.yaml
feature: packages            # a row of website/data/features.yaml, or a list of rows
reads: dpkg, rpm or pacman   # what it asks on the host
needs: [systemd]             # what the host must have
limits:
  - { on: [alpine], status: unsupported, text: Does not know apk. }
  - { on: [suse], text: The list stays empty. }   # `on` is a target or an os
probe:                       # how to test it; may be a list
  seed: echo something >> /etc/known   # run on the host first
  method: list_installed     # the call; or `refresh` and `read`, see below
  request: { max_results: 5 }
  expect: packages           # must not be empty in the answer
  contains: something        # must be in the answer
```

For data that the server collects and keeps, such as SSH keys, the server refuses the plain call. There `refresh` is the path under `/hosts/{id}/` that collects, `read` the one that lists, and `expect` and `contains` look at that answer. `method` stays, since `since.json` needs it. A seed that prints `skip: why` marks the test as skipped.

Rows are in `website/data/features.yaml`, columns in `website/data/platforms.yaml`. A plugin whose feature is not a row still appears, under "Other plugins". The table in [CROSS_PLATFORM.md](../plugins/CROSS_PLATFORM.md) is written from the same files by `pnpm docs:matrix`. `pnpm check` fails when that table is out of date, a plugin has no `platforms.yaml`, a limit names an unknown platform, a result is older than the plugin's version, the plugins marked `optional: true` are not those the server leaves out by default, or a failed test has no written reason.

**Tests.** `pnpm test:platforms [target …]` starts a real server and a real agent in one container per distribution and calls every plugin that has a probe. The last run (2026-12-25, amd64, seven distributions) recorded 216 passed checks, 0 failed and 15 skipped. The skipped ones are systemd and the journal, which a container does not run, and containers on Arch, whose Podman does not start on the test machine. The tests on real machines ([#489](https://github.com/WangYihang/Platypus/issues/489)) can write the same file with `"environment": "vm"`; they are what can fill macOS, Windows, services, reboots and upgrades.

**Systems and processors.** The first tables of the page are written by `src/lib/compatibility.ts`. What there is a program for comes from `.goreleaser.yaml` and the matrix of `desktop.yaml`, the rest from `results.json`: `agents` (by `os/arch`) and `programs` (by `server/os/arch` or `cli/os/arch`). A cell is "In emulator" when the run says `"emulated": true`, "Does not work" when the link or its plugins failed, "With limits" when another check failed. A sentence about a system stands under `limits` in `compatibility.*.yaml`. Each has its own run:

- `pnpm test:platforms --arch [processor …]` runs the Linux agent for each of the `architectures` in `platforms.yaml`, one after another: the checks above, a transfer with a checksum, an upgrade, the stop, and what one round of all plugins costs in time and memory. A foreign processor needs QEMU: `apt-get install qemu-user-static` and a mounted `binfmt_misc`. Where QEMU cannot do what a plugin asks, such as netlink for the firewall, the seed says `skip`.
- `pnpm test:platforms --programs` runs the Linux server and platypus-cli of each processor.

The entries of the BSDs were written by hand after a test in `qemu-system-x86_64`, with `"environment": "vm"`; `by` says so. A result on another system, such as Windows, can be added the same way.

## The plugin directory

One entry is one function, such as "See disk usage", with its packages for each system: plugins with the same `feature` are one entry. Its page shows each package with its own permissions.

The risk badge is the web UI's own (`desktop/frontend/src/lib/capabilityData.ts`): the highest risk among the permissions, with the names of the permissions that cause it beside it. The list explains the scale above the entries, folded; the link on a plugin's page opens it.

The index keeps the server's format (`internal/core/plugin/catalog.go`) with two more fields, `manifest_sha256_hex` and `os_targets`, which today's servers ignore. Built-in plugins are shown on the site but are **not in the index**: a server would offer to install what it already has. Permissions come from each manifest, in the words of the web UI, whose `capabilities.ts` is imported.

A real server was pointed at the draft's index and installed the Echo example through its web UI.

**The signature covers the manifest** since #568 ([signed-manifest.md](signed-manifest.md)), so the permissions shown for a plugin in the registry are the ones its publisher signed; the registry takes no others. Before outside plugins are listed:

1. Done: the site keeps its own copy of every reviewed package, instead of linking to the author's files.
2. *(done, #568)* The server refuses plugins whose signature does not cover the manifest, so it needs no `manifest_sha256_hex`.
3. Done: the index is signed, and the server verifies it: [plugin-directory.md](plugin-directory.md).

**Submitting a plugin** is a pull request that adds a file to `website/registry`; [PUBLISHING.md](../plugins/PUBLISHING.md) is the guide for authors and reviewers. The registry is empty, and submissions stay closed until the website has a domain of its own.

| Part | What it does |
| --- | --- |
| `registry/<id>.yaml`, `registry/schema.json` | The addresses and sha256 of the three files of each version, the publisher's key, the category, withdrawn versions |
| `scripts/plugin_index` (at the top of the repository) | `task plugins:index`: checks every package again with the agent's code, shows what is new, signs the index |
| `scripts/registry.ts` | Reads the entries and the index, downloads, compares and verifies; the build takes the index, the check the entries |
| `scripts/download.ts` | https only, public addresses only, also after a redirect; limits for size and time |
| `scripts/check-registry.ts` | The report for the reviewer, with the difference to the version before; refuses a changed old version |
| `scripts/inspect-plugin` | A small Go program: the agent's own code reads the manifest, verifies the signature and looks at the imports of the wasm |
| `scripts/registry.test.ts` | Tests with packages signed by keys made for the test, `pnpm test` |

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

**The address** is https://platypus.overflow.host, a custom domain of the Worker. The one before, `platypus.execve.workers.dev`, stays for ever, because released programs link to it. `website/worker.ts` answers there with a 301 to the same path at the new address; previews, whose names are `<version>-platypus.execve.workers.dev`, are not redirected.

`run_worker_first` in `wrangler.jsonc` sends only pages, whose addresses end in a slash, and `/plugins/downloads.json` to the worker first. Files are served without it, at the old address too. The price: when the worker fails, pages answer with an error at both addresses until it is repaired; files still work. The account is on the paid plan: beyond 10 million requests a month to all its Workers, more [cost money](https://developers.cloudflare.com/workers/platform/pricing/), and files stay free. (On the free plan pages would stop after 100,000 requests in a day.)

**The daily build** brings the figures, the contributors, the sponsors and the newest release up to date. The worker asks for it once a day, at the time in `wrangler.jsonc`. It needs two values, both of the type *Secret*, in the settings of the Worker `platypus` at Cloudflare:

| Name | Where | Value | Without it |
| --- | --- | --- | --- |
| `DEPLOY_HOOK_URL` | *Settings > Variables and Secrets* | The address of a [deploy hook](https://developers.cloudflare.com/workers/ci-cd/builds/deploy-hooks/) for the branch `main`, made in *Settings > Builds > Deploy Hooks*. Whoever has it can start builds | A build only after a push |
| `GITHUB_TOKEN` | *Settings > Build > Build variables and secrets* | A [fine-grained token](https://github.com/settings/personal-access-tokens/new) with read-only access to public repositories and no other permission | GitHub often refuses, and the build takes the copies in `data/` |

**Downloads of plugins** are [read from Cloudflare's figures](plugin-downloads.md) by the same worker, just before it asks for the build. The database is there: `platypus-downloads`, in the EU, with its ID in `wrangler.jsonc`. Without the two secrets nobody counts, the pages look as if there were no count, and the build starts as always. What the owner of the account has to do:

1. At Cloudflare, *My Profile > API Tokens > Create Token > Create Custom Token*: one permission, *Zone > Analytics > Read*, and under *Zone Resources* *Include > Specific zone > overflow.host*. Nothing else, and not the account. Give it an end, such as in a year. It can read the analytics of everything below overflow.host, which include the addresses of visitors, and change nothing.
2. In the settings of the Worker `platypus`, *Settings > Variables and Secrets*, both of the type *Secret*: `ANALYTICS_TOKEN` is the token, `ANALYTICS_ZONE` the *Zone ID*, which is on the overview page of overflow.host.
3. After the next run, in `website/`, `npx wrangler d1 execute DOWNLOADS --remote --command "SELECT * FROM days ORDER BY day"` has ten more days. The first three runs read the last 30 days, each run ten.

To take it back: delete the token under *My Profile > API Tokens*, which works at once, and the two secrets. The numbers stay as they are. To stop showing them too, make `d1_databases` a comment again and empty `data/downloads.json`.

A new table or column is a new file in `migrations/`, and `npx wrangler d1 migrations apply DOWNLOADS --remote` before the push that needs it. Neither a build nor a deploy does it.

When something is wrong, the build starts all the same, the run of that day counts as failed in Cloudflare's list, and the log says why. The next run reads what is missing, up to 30 days back. `node scripts/downloads.ts --save` writes the numbers into `data/downloads.json`, which the build takes when the website does not answer.

When `GITHUB_TOKEN` has expired, the log of the build says `GitHub answered 401`, and the build takes the copies too.

**Old addresses** of guides that left the website lead to their file on GitHub, by `website/public/_redirects`. Cloudflare reads that file, GitHub Pages does not. `pnpm check` looks whether the files exist.

## Decisions

Made by the owner on 2026-12-22.

| Question | Decision |
| --- | --- |
| Hosting | GitHub Pages |
| Domain | `platypus.overflow.host`, the owner's (2026-12-25). Servers know it from v2.10.0 on: `Address` in `internal/website` |
| Languages | English and Chinese for all pages of the site, chosen by the languages of the browser (2026-12-23). The guides one by one |
| What the first page says | What a new visitor needs. No test matrix, no list of what is missing (2026-12-23) |
| Official index on by default | No. An administrator turns it on, or the operator sets an index of their own with `--plugin-index` |
| Who may submit plugins | Anyone, by pull request; the owner reviews every version |
| Light mode | No. The web UI and its pictures are dark only |
| Old site | `docs/platypus` and its workflow are removed |

## The old site on Vercel

`platypus-reverse-shell.vercel.app` still shows the documentation of version 1. To redirect it once the new site is live, with the account that owns the Vercel project (not tried):

1. In the project, *Settings > Git*: disconnect the repository, so that no push replaces the redirect.
2. In an empty folder, write `vercel.json`:

   ```json
   { "redirects": [{ "source": "/(.*)", "destination": "https://platypus.overflow.host/v1/", "permanent": false }] }
   ```

3. In that folder run `npx vercel link`, choose the existing project, then `npx vercel deploy --prod`.
4. Open an old address, such as `/getting-started/`: it must end at the new `/v1/` page. Then `"permanent": true` is possible.

## Build order

1. Done: decisions, the CI job, Dependabot, the workflow for GitHub Pages.
2. Done: published, and the domain.
3. Matrix results from real machines, with #489.
4. The signed manifest (#568), and the index signature in the server.
5. Done: the registry and its check. Open: the first outside plugins, after 4. Then reconsider the default.
6. When 2.0.0 is out, `/docs/` shows the newest release and main moves to `/docs/next/`.
