# Help in the web UI (#661)

**Status: built.** The server carries the user guides of its own version and shows them
under *Help*, in English and Chinese, also without internet access.

![The list of the guides](help/index-1440.webp)

![A guide, with a search beside it](help/guide-1440.webp)

![A guide on a phone](help/guide-390.webp)

## How it works

- **One list.** `website/data/docs.yaml` says which guides there are, for the website and for
  Help. `desktop/frontend/vite/guides/` reads them from `docs/` when the web UI is built. A
  guide without a Chinese text is shown in English, with a note.
- **Loaded when opened.** Each language is a file of its own, about 200 kB compressed. The
  first page of the web UI does not grow. The server is 2.9 MB larger, of which the pictures,
  made smaller, are 1.7 MB.
- **Links.** Those between guides stay in Help. Those to files that are not published lead to
  GitHub, at the tag of the version. The ids of headings are the English ones in both
  languages, as on the website: both take them from `desktop/frontend/src/lib/guideText.ts`.
- **No HTML.** Of the HTML in the Markdown only `<a id="…"></a>` is kept, as a place to link
  to. The content security policy is the same as before.
- **The version** is on every page, with a link to the newest text on the website, as a
  mistake in a released server cannot be corrected there. The desktop app has the guides of
  its own version, whatever the server runs.
- **From the web UI** a `<GuideLink guide="…">` opens Help at its section. Two lead to the
  website instead (`WebsiteGuideLink`): before anyone signed in, and to the upgrade guide of
  a new version, which this server does not have.
- **Code in several languages** has tabs, by the rule of the
  [website](website.md#chinese): blocks directly after each other.

`desktop/frontend/vite/guides/guides.test.ts` follows every link in the guides, and from the
web UI, to its page and heading, in both languages.
