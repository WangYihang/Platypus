# Publishing a plugin

How to get your plugin into the directory of the Platypus website. Submissions
are **not open yet**: this page describes how they will work. Until then,
people can [install your plugin from its files](USERS.md#web-ui).

You keep your source, your releases and your key. This repository gets one
small file that names them, by pull request. A check looks at the package, a
person reviews every version, and the website then serves its own copy of the
files that were reviewed.

## Before you submit

1. Write, build and sign the plugin: [AUTHORS.md](AUTHORS.md). Use an id under
   a name that is yours, such as `com.example.disk` or `io.github.you.disk`.
   `com.platypus.*` is taken.
2. In `plugin.yaml`, fill in `name`, `author.name` and `license` (60 characters
   each at most) and `description`, say what it is for with
   `runtime.os_targets`, and ask only for what you need. A reviewer will ask
   about `"*"` and `/`.
3. Write `plugin.yaml` as plain YAML, without anchors, tags and fields that
   Platypus does not know.
4. Put `plugin.yaml`, the `.wasm` and its `.minisig` where they can be
   downloaded over https without a login, for example in a GitHub release.
   Limits: 1 MiB, 64 MiB and 8 KiB.

## The file

`website/registry/<id>.yaml`, one per plugin:

```yaml
# yaml-language-server: $schema=schema.json
id: com.example.disk
category: look            # look, manage, audit or other
repository: https://github.com/example/disk
public_key: RW...         # the second line of your .pub file
versions:
  - version: 1.0.0
    manifest:
      url: https://github.com/example/disk/releases/download/v1.0.0/plugin.yaml
      sha256: ...         # sha256sum plugin.yaml
    wasm:
      url: https://github.com/example/disk/releases/download/v1.0.0/disk.wasm
      sha256: ...
    signature:
      url: https://github.com/example/disk/releases/download/v1.0.0/disk.wasm.minisig
      sha256: ...
```

Name, author, description, systems and permissions are not in it: they come
from `plugin.yaml` in the package.

To check it yourself, with Go, Node and pnpm installed:

```sh
cd website
pnpm install
pnpm check:registry --base origin/main
```

Then open a pull request that changes this one file. Add
`?expand=1&template=plugin_submission.md` to the address of the page where you
write it, to get the list of what to say.

**A new version** is a new item in `versions`. Leave the old ones as they are:
a version that was reviewed cannot change.

**A new key** has to replace the old one for the whole file, so versions signed
by the old key have to go. Say in the pull request why it changed.

## What the check does

It downloads the three files of each version and stops if one of these is not
true:

- the entry follows [the schema](https://github.com/WangYihang/Platypus/blob/main/website/registry/schema.json),
  and nobody else uses the key id;
- each file has its sha256, and none of an earlier version has changed;
- the signature is over this wasm, by this key, and `plugin.yaml` names the key;
- `plugin.yaml` has the id and version of the entry, and an agent accepts it;
- the agent and the website read the same permissions in it;
- the current agent has every host function and feature the wasm needs.

It then prints what each new version may do, with every path, command and
address, and what changed since the version before.

It never runs the plugin. It downloads over https only, from public addresses
only, with a limit for size and time.

## For the reviewer

1. **Look at the list of changed files first.** A submission changes one file
   in `website/registry`. If it changes a script or a workflow as well, the
   check may be a different one, and its result says nothing.
2. Read the report in the summary of the *Plugin registry* job, above all what
   is under "Look at".
3. Is the publisher who they say they are? For a new version: did the
   publisher send it? **The signature covers the code, not `plugin.yaml`**
   ([SECURITY.md](SECURITY.md#signature-verification)), so somebody else can
   put another `plugin.yaml` beside signed code. An unchanged key does not
   rule this out. The repository of the plugin should show the same release.
4. Does the plugin need each permission for what it says it does? Is what it
   does in its source?
5. The check cannot tell whether the wasm was built from that source, and it
   does not look for harmful code. The review is of what a plugin may do.

To take a plugin or a version off the website, remove it from the file. Servers
stop offering it when they next read the index; hosts that have it keep it.
