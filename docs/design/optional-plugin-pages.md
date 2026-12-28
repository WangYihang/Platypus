# How a plugin without a page shows what it found (#604, #605)

**Status:** the view is built; the [pages of a plugin's own](#proposal-pages-of-a-plugins-own) are a proposal.

**Today.** The views of a host are a table in the web UI (`pages/host/views.ts`), one line and
one component for each built-in plugin. A plugin from the directory has none: it can be installed,
switched off and removed, and its answers are for the API only
(`POST …/agents/bulk/plugin_call`).

**Built: one view for all of them.** A plugin may have a method
`report`. It takes `{"lang": "en"}`, changes nothing and answers in JSON. *Plugins* on the host then has
**Show report** beside it. The view knows nothing of the plugin:

| In the JSON | On the page |
|---|---|
| A key with a list of objects | A table under that heading, a column for each key |
| Any other key | A line with its name and value |
| `…_unix`, `…_bytes`, `…_percent`, `…_seconds` | A date, a size, a share, a duration |
| `level`: `ok`, `warning`, `critical` | A coloured dot; any other word, such as `unknown`, is text |

Keys and codes are English. The web UI has words in both languages for those of the plugins of this
project (`pluginReport.json`); others bring their own ([how](../plugins/AUTHORS.md#a-page-for-what-your-plugin-finds)), or it shows the
key in plain letters. Everything is shown as text: no links, no pictures, no HTML.

**Languages of plugins by others (#690).** The page asks `report` with `{"lang": "zh"}`, and the plugin writes its sentences itself. A table of
fixed texts in the manifest would need templates, as notes have numbers in them. Headings come as `_labels` in the answer; name and
description are in the manifest, under the signature.

For this the agent now says which methods a plugin has (`methods` in the list of plugins). It needs
`rpc:invoke` and is recorded as `plugin.call.bulk`, as every call of a plugin is.

| Decision for the owner | Price |
|---|---|
| Only a method called `report` is offered | Plugins that exist need a new version for it |
| The words of our plugins are in the web UI | A new column shows its English key until the server is upgraded |
| An entry in the side list of the host while the plugin is installed, also for who may call plugins but not see them | One more question to the agent when the page of a host opens |

## Proposal: pages of a plugin's own

Not built. When the directory has plugins of other people, `plugin.yaml` could describe a page:

```yaml
views:
  - id: web-servers
    group: system              # of the sidebar
    title: { en: Web servers, zh: 网站服务器 }
    method: report
    tables:
      sites: { title: { en: Sites, zh: 网站 }, columns: { names: { en: Names, zh: 域名 } } }
```

It stays data that the same view shows, signed with the manifest. Never code or HTML of a plugin in the
web UI: that would run with the rights of whoever looks at it. Price: a format that has to
stay, a check for it, and texts that nobody of this project has read in the interface.
