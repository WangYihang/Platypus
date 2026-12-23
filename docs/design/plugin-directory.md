# The official plugin directory

**Status: proposal**, waits for the [decisions](#decisions-for-the-owner). [#552](https://github.com/WangYihang/Platypus/issues/552), risk R-8 of the [threat model](threat-model.md).

The registry (`website/registry/<id>.yaml`), its check for pull requests, the pages, and a [signature over code and manifest](signed-manifest.md) of each plugin exist. Missing: a signed list, and a server that insists on it.

## 1. The index and its signature

`website/data/plugin-index.json` and its `.minisig`, committed, and served as `/plugins/index.json`. It is the format servers read, plus:

- an **expiry date**, beside the date it was made;
- **both hashes** of each package, code and manifest, so not even the author can replace what was reviewed;
- **addresses relative to the index**, so a copy or a new domain needs no new signature;
- **`withdrawn`**: plugin, version, reason.

The signature is minisign over the whole file, with the trusted comment `platypus-index:1`, so one made for something else does not count.

**Key.** A new one, only for the index, on the owner's computer. The plugin key would work, but it can put code on every host; the index key can only *offer* plugins, which an administrator then installs. The key used most often should be the weaker one.

**How a server knows it.** Two public keys are compiled in: the one in use and a spare, whose secret half is kept offline elsewhere. A server that has seen an index signed with the spare never accepts the first key again. So after a loss or theft the owner signs with the spare, and the next release brings a new one. A thief also needs the website; a server kept from the new index believes the old key until it is updated.

**An old index served again.** A server refuses an index older than the last one it accepted; the date is the serial number. A new server remembers nothing, so there the expiry is the limit. After it, nothing can be installed or updated from the directory; installed plugins run on, and files can be installed. If a check fails, the last good index stays in use until it expires.

**How often to sign.** When the list changes, and at least every 180 days. A scheduled GitHub job fails 30 days before the end, which sends a mail. `task plugins:index` checks every package, shows what changed since the last index (plugins, keys, permissions, withdrawals) and signs after a yes. The step that reads the key runs no npm package.

## 2. Packages, submissions, withdrawal

**Packages** stay where they are now: in the author's release, named by address and sha256, with a copy on the website that servers download. Cloudflare serves files up to [25 MiB](https://developers.cloudflare.com/workers/platform/limits/#static-assets), so the registry takes at most 20. The largest built-in plugin has 1.

**Submitting** is a pull request with one file ([PUBLISHING.md](../plugins/PUBLISHING.md)). Its automatic checks exist: schema, hashes, signature, manifest, permissions. New is one for names: the id is `io.github.<account>.<plugin>`, `repository` belongs to that account, and the author's public key is a file in it.

**The author's key** comes with the first submission, and later versions must have the same. A new key is a pull request of its own, waits 14 days, and the reviewer asks the author by another way than GitHub. Hosts that have the plugin ask before they take it (exists).

**A human reviews** who the author is, whether each permission is needed, and whether the source does what the text says. That is no promise that the code is harmless, and the pages say so. A merged entry is published only with the next signed index, and does not stop the website's build until then.

**Withdrawing.** The version moves to `withdrawn` with a reason, and the owner signs. Servers read the index once a day. They then stop offering the version, warn before installing it from files, and mark the hosts that have it, with the reason and a button to remove it.

## 3. Do servers use it by default?

**Recommended: no, but one click away.** Without an index, the *Marketplace* page offers administrators **Use the official directory** and says what it means.

- **What a call reveals:** the network's address, the time, that Platypus runs there, and which plugin is downloaded. No id, name or version is sent. Cloudflare sees it.
- **Without internet:** nothing is asked, so nothing fails. To use the directory, copy index, signature and packages to a host inside and set `PLATYPUS_PLUGIN_INDEX`. The signature is checked the same way; renew the copy before it expires.
- **Existing deployments:** nothing changes, and an index that is set wins. One's own index may be unsigned, and the page says so; an address that had a signed one must keep it.
- **Turning it off** also ends the trust in the keys it listed.

**Alternative:** on for new deployments. The marketplace is full at once, but each new server calls out and trusts the list before anybody was asked.

## 4. One source

```
registry + packages → task plugins:index → signed index → website pages, servers
```

The pages show what the signed index lists, with the permissions from the manifest whose hash is in it. The website's build checks and copies the index instead of making one. Built-in plugins are marked on the website and are not in the index: the check, the signing command and the server refuse `com.platypus.*` and the system key there.

## 5. The smallest first version

1. **Index:** format, `task plugins:index`, both keys, the checks in the build, the reminder.
2. **Server:** signature, dates, hashes, reserved ids, the button and its messages.
3. **Withdrawal:** registry, index, marks on hosts.
4. **Trial:** a small plugin of the owner's goes the whole way: pull request, signing, install on a real server, update, withdrawal; also without internet.
5. **Open** submissions, and change R-8.

Waits: ids from domains, keys for other people's indexes, a second signer, a second store for packages, download numbers (#577).

## 6. Attacks

| Attack | Answer |
|---|---|
| **Hosting or repository taken over** | Neither has the index key, so no plugin can be added or changed. The attacker can hold back a new index until the last one expires, and can change the pages, such as the install commands: this signature does not help there |
| **A contributor's account taken over** | A new version needs the author's key; a new key takes 14 days and a question by another way. With account *and* key stolen, review and withdrawal are left |
| **The same name by somebody else** | The id has the account in it and belongs to its first entry. The check reports similar display names, and pages and server show the id beside the name |
| **Downgrade** | An old index is refused by its date, an old version under a new number by its signature. An old version that is listed can be installed and is called a downgrade; one with a known hole is withdrawn |

## Decisions for the owner

**1. Which key signs the list of plugins?** *Example: your laptop is stolen, with the key on it.*

- **A new key for the list, and a spare in a drawer (recommended).** The thief can at most offer bad plugins, and you switch to the spare. Two more files to keep safe.
- **The key you have for the built-in plugins.** Nothing new to keep, but you use the most powerful key more often, and replacing it means updating every server and agent.
- **A new key without a spare.** One file. If it is lost or stolen, servers get no list they can trust until they are updated.

**2. How long is a signed list valid?** *Example: you withdraw a harmful plugin, and an attacker keeps showing servers the list from before.*

- **180 days (recommended).** The trick works for half a year at most. You sign at least twice a year and get a reminder. If you forget, nobody can install from the directory until you sign; installed plugins run on.
- **30 days.** A month at most, but you sign every month, also on holiday.
- **For ever.** You sign only when something changes, and the trick has no end.

**3. Does a new server use the directory without being asked?** *Example: a company looks at every connection that leaves its network.*

- **No, an administrator presses a button once (recommended).** No surprise for the company. One more click for everybody, and some will not notice the button.
- **Yes, unless it is turned off.** The marketplace is full from the start. The company sees a connection nobody asked for, and servers without internet show an error.

**4. What happens on hosts that have a withdrawn plugin?** *Example: 200 hosts run a plugin that turns out to send data away.*

- **A clear warning and a button to remove it (recommended).** Their administrator decides. Until then the plugin runs.
- **Servers turn it off themselves.** Faster. But you, or a thief of your key, can then stop plugins on other people's hosts, and a mistake breaks their work.

**5. Which names may other people's plugins have?** *Example: somebody who is not from the bank submits `com.bigbank.audit`.*

- **Only names with their GitHub account, such as `io.github.anna.audit`, for now (recommended).** A program can check that. Companies have to use their GitHub name.
- **Any name, checked by you.** Nicer names, but you find out each time who somebody is, and a mistake is hard to undo.

**6. Is the address of the website final?** *Example: a server installed this year still asks at the same address in three years.*

- **Choose a domain before the directory opens (recommended).** It costs a little each year, and you must not lose it.
- **Start with `platypus.execve.workers.dev`.** Free. If you move, the old address has to keep working for old servers.
