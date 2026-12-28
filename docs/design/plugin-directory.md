# The official plugin directory

**Status: accepted** (2026-12-23), [#552](https://github.com/WangYihang/Platypus/issues/552). It opens with v2.10.0. See the [decisions](#decisions-of-the-owner) and risk R-8 of the [threat model](threat-model.md).

The registry (`website/registry/<id>.yaml`), its check for pull requests, the pages, and a [signature over code and manifest](signed-manifest.md) of each plugin existed before. New: a signed list, and a server that insists on it.

## 1. The index and its signature

`website/data/plugin-index.json` and its `.minisig`, committed, and served as `/plugins/index.json`. It is the format servers read, plus:

- **both hashes** of each package, code and manifest, so not even the author can replace what was reviewed;
- **addresses relative to the index**, so a copy or a new domain needs no new signature;
- **`withdrawn`**: plugin, version, reason.

**Signature.** minisign over the whole file, by the key of the built-in plugins, which servers already have compiled in. The trusted comment is `platypus-index:1`, so the signature of a plugin is none of an index, and the other way round.

**An old index served again.** A server refuses an index made before the last one it accepted; the date in the file is the serial number.

**When to sign.** Only when the list changes. `task plugins:index` checks every package, shows what changed since the last index (plugins, keys, permissions, withdrawals) and signs after a yes. The step that reads the key runs no npm package.

If a check fails, the server keeps the last good index. It asks once a day, and once an hour after a failure or while the website has no index.

**What stays open.** The index has no end date, so whoever controls the website can go on serving the list a server already has, and a withdrawal does not arrive. Whoever steals the signing key can put code on hosts, as before (R-10), and also offer plugins; a new key needs a new version of servers and agents.

## 2. Packages, submissions, withdrawal

**Packages** stay where they are now: in the author's release, named by address and sha256, with a copy on the website that servers download. Cloudflare serves files up to [25 MiB](https://developers.cloudflare.com/workers/platform/limits/#static-assets), so the registry takes at most 20. The largest built-in plugin has 1.

**Submitting** is a pull request with one file ([PUBLISHING.md](../plugins/PUBLISHING.md)). Its automatic checks exist: schema, hashes, signature, manifest, permissions. New is one for names: the id is `io.github.<account>.<plugin>`, `repository` belongs to that account, and the author's public key is a file in it.

**The author's key** comes with the first submission, and later versions must have the same. A new key is a pull request of its own, waits 14 days, and the reviewer asks the author by another way than GitHub. Hosts that have the plugin ask before they take it (exists).

**The check runs on the maintainer's computer** too: `task plugins:check -- <number>` reads only the entries out of a pull request, never checks it out, and names the commit to merge.

**A human reviews** who the author is, whether each permission is needed, and whether the source does what the text says. That is no promise that the code is harmless, and the pages say so. A merged entry is published only with the next signed index, and does not stop the website's build until then.

**Withdrawing.** The version moves to `withdrawn` with a reason, and the owner signs. Servers read the index once a day. They then stop offering the version, warn before installing it from files, and mark the hosts that have it, with the reason and a button to remove it.

## 3. Servers use it only when asked

Without an index, the *Marketplace* page offers administrators **Use the official directory** and says what it means.

- **What a call reveals:** the network's address, the time, that Platypus runs there, and which plugin is downloaded. No id, name or version is sent. Cloudflare sees it.
- **Without internet:** nothing is asked, so nothing fails. To use the directory, copy index, signature and packages to a host inside and set `PLATYPUS_PLUGIN_INDEX`. The signature is checked the same way.
- **Existing deployments:** nothing changes, and an index that is set wins. One's own index may be unsigned, and the page says so; an address that had a signed one must keep it.
- **Turning it off** also ends the trust in the keys it listed.

The address follows from that of the website, `Address` in `internal/website`. A build without one has no button.

## 4. One source

```
registry + packages → task plugins:index → signed index → website pages, servers
```

The pages show what the signed index lists, with the permissions from the manifest whose hash is in it. The website's build checks and copies the index instead of making one, and stops when the signature does not match, so the site stays as it was. Until v2.10.0 is the newest final release, the build publishes neither index nor packages nor pages of other people's plugins (`directoryIsOpen` in `website/src/lib/data.ts`), so everything can be merged and signed before. Built-in plugins are marked on the website and are not in the index: the check, the signing command and the server refuse `com.platypus.*` and the system key there.

## 5. The smallest first version

1. **Index:** format, `task plugins:index`, the checks in the build.
2. **Server:** signature, date, hashes, reserved ids, the button and its messages.
3. **Withdrawal:** registry, index, marks on hosts.
4. **Trial:** a small plugin of the owner's goes the whole way: pull request, signing, install on a real server, update, withdrawal; also without internet.
5. **Open:** the domain, the first real signing by the owner, submissions. With v2.10.0.

Waits: ids from domains, a key only for the index, an end date, keys for other people's indexes, a second signer, a second store for packages, download numbers (#577).

## 6. Attacks

| Attack | Answer |
|---|---|
| **Hosting or repository taken over** | Neither has the index key, so no plugin can be added or changed. The attacker can hold back a new index, and can change the pages, such as the install commands: this signature does not help there |
| **A contributor's account taken over** | A new version needs the author's key; a new key takes 14 days and a question by another way. With account *and* key stolen, review and withdrawal are left |
| **The same name by somebody else** | The id has the account in it and belongs to its first entry. The check reports similar display names, and pages and server show the id beside the name |
| **Downgrade** | An old index is refused by its date, an old version under a new number by its signature. An old version that is listed can be installed and is called a downgrade; one with a known hole is withdrawn |

## Decisions of the owner

1. The index is signed with the key of the built-in plugins, without a spare and without an end date. The attacks that these would stop are too rare for the work they make.
2. Off by default; an administrator turns it on with one button.
3. A withdrawn plugin is marked on its hosts, with a button to remove it. Nothing is removed by itself.
4. Plugins of other people are named `io.github.<account>.<plugin>`.
5. The directory opens only under a domain of the owner's.
