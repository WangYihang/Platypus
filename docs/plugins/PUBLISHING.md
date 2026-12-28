# Publishing a plugin

How to get your plugin into the directory of the Platypus website. Servers can
use the directory from v2.10.0 on, once an administrator
[turns it on](USERS.md#the-official-directory). The website lists plugins of
other people from the release of v2.10.0 on. Without the directory, people can
[install your plugin from its files](USERS.md#web-ui).

You keep your source, your releases and your key. This repository gets one
small file that names them, by pull request. A check looks at the package, a
person reviews every version, and the maintainer signs the list of what was
accepted. The website then serves that list, with its own copy of the files
that were reviewed. So a merged pull request shows up with the next signed list,
not at once.

## Before you submit

1. Write, build and sign the plugin: [AUTHORS.md](AUTHORS.md). The id is
   `io.github.<account>.<plugin>`, with your GitHub account in lower case, such
   as `io.github.anna.disk`. Choose it before you install the plugin anywhere: with
   another id it is another plugin.
2. In `plugin.yaml`, fill in `name`, `author.name` and `license` (60 characters
   each at most) and `description`, say what it is for with
   `runtime.os_targets`, and ask only for what you need. A reviewer will ask
   about `"*"` and `/`.
3. Write `plugin.yaml` as plain YAML, without anchors, aliases, tags and fields
   that Platypus does not know.
4. Say in the README how to build the wasm, with the version of the compiler, and commit `Cargo.lock`, so that others
   [can repeat it](AUTHORS.md#a-build-that-others-can-repeat).
5. Put `plugin.yaml`, the `.wasm` and its `.minisig` where they can be
   downloaded over https without a login, for example in a GitHub release.
   Limits: 1 MiB, 20 MiB and 8 KiB.
6. Put your public key, the whole `.pub` file, as `platypus-plugin.pub` at the top of the default branch of
   the plugin's repository, which belongs to the same GitHub account. This shows that the
   key is yours.

**Several plugins in one repository** are fine, each in a folder and with an entry of its own, all signed by the one
key. Every package has a file `plugin.yaml`, and a GitHub release takes a name only once: make one release for each
plugin and version, with a tag such as `disk-v1.0.0`.

Write the name and the description in English. A Chinese translation is welcome and goes into the same file
([how](AUTHORS.md#a-page-for-what-your-plugin-finds)).

## The file

`website/registry/<id>.yaml`, one per plugin:

```yaml
# yaml-language-server: $schema=schema.json
id: io.github.anna.disk
category: look            # look, manage, audit or other
repository: https://github.com/anna/disk
public_key: RW...         # the second line of your .pub file
versions:
  - version: 1.0.0
    manifest:
      url: https://github.com/anna/disk/releases/download/v1.0.0/plugin.yaml
      sha256: ...         # sha256sum plugin.yaml
    wasm:
      url: https://github.com/anna/disk/releases/download/v1.0.0/disk.wasm
      sha256: ...
    signature:
      url: https://github.com/anna/disk/releases/download/v1.0.0/disk.wasm.minisig
      sha256: ...
```

Name, author, description, systems and permissions are not in it: they come
from `plugin.yaml` in the package.

To check it yourself, once the release and the key are public, in a clone of this repository with Go, Node and pnpm installed:

```sh
cd website
pnpm install
pnpm check:registry --base origin/main
```

Then open a pull request that changes this one file. Add
`?expand=1&template=plugin_submission.md` to the address of the page where you
write it, to get the list of what to say. The check may not start by itself on
GitHub; a maintainer then runs it.

**A new version** is a new item in `versions`. Leave the old ones as they are:
a version that was reviewed cannot change.

**A version that must not be used any more**, because of a security hole for
example, moves from `versions` to `withdrawn`, with a reason that people see:

```yaml
withdrawn:
  - version: 1.0.0
    reason: Shows files of other users. Use 1.0.1.
```

It stays there for good.

**A new key** has to replace the old one for the whole file, so versions signed
by the old key have to go. Make it a pull request of its own and say why the key
changed. It waits 14 days, and the reviewer asks you by another way than GitHub.

## What the check does

It downloads the three files of each version and stops if one of these is not
true:

- the entry follows [the schema](https://github.com/WangYihang/Platypus/blob/main/website/registry/schema.json),
  and nobody else uses the key id;
- the repository belongs to the account in the id and has the key in
  `platypus-plugin.pub`;
- each file has its sha256, and none of an earlier version has changed;
- what was withdrawn is still withdrawn;
- the signature is over this wasm and this `plugin.yaml`, by this key, and
  `plugin.yaml` names the key;
- `plugin.yaml` has the id and version of the entry, and an agent accepts it;
- the agent and the website read the same permissions in it;
- the current agent has every host function and feature the wasm needs.

It then prints what each new version may do, with every path, command and
address, which secrets it can be given, what changed since the version before,
which other plugins have the same name, and names with letters that look like others.

It never runs the plugin. It downloads over https only, from public addresses
only, with a limit for size and time.

## For the reviewer

1. On an up-to-date `main`, run the check on your own computer, with the number
   of the pull request:

   ```sh
   scripts/task plugins:check -- 123
   ```

   It reads only the entries out of the pull request and checks them with the
   scripts of your `main`, so a script that the pull request changes is not run.
   It checks out nothing, and its downloads go to a temporary folder that is
   deleted at the end. A pull request that changes anything but one entry is
   wrong.
2. Read the report, above all what is under "Look at". The *Plugin registry*
   job on GitHub, when it runs, prints the same. It uses the scripts of the pull
   request, so look at the list of changed files before you believe it.
3. Is the publisher who they say they are? For a new version: did the
   publisher send it? The signature shows that the owner of the key made both
   files, not that they asked for this listing. The repository of the plugin
   should show the same release.
4. Does the plugin need each permission for what it says it does? Is what it
   does in its source?
5. The check cannot tell whether the wasm was built from that source, and it
   does not look for harmful code. The review is of what a plugin may do.
   If the README says how to repeat the build, compare the sha256.
6. Does the Chinese text, if there is one, say the same as the English? The
   report has both, one below the other. People type the last part of an id to
   install a plugin, so do not take one that can be mistaken for another.
7. Merge the commit that the report names, not a later one:

   ```sh
   gh pr merge 123 --squash --match-head-commit <commit>
   ```

Merging publishes nothing. The maintainer does that with
[a new signed index](SIGNING.md#the-index-of-the-plugin-directory).

To take a version back, move it to `withdrawn` with a reason and have the index
signed. Removing it from the file only ends the offer: hosts that have it are
not marked.
