# What is new in 2.4.0

What the next release has for you, if you come from v2.3.0. Every change, with its routes and
settings, is in the [changelog](../CHANGELOG.md).

- **From v2.2.0 or older**: read
  [what v2.3.0 brought](https://github.com/WangYihang/Platypus/blob/v2.3.0/docs/whats-new.md#before-you-upgrade)
  as well.
- **From version 1**: version 2 is a different program, and there is no upgrade. The
  last part of this page is for you.

## Before you upgrade

[Upgrading](upgrading.md#from-v230-to-v240) has the steps, and how to go back.

- **Do you use access tokens from before v2.0.0?** A few of them could do more than their permissions say, and now cannot. *Account → Tokens* of
  v2.3.0 calls them older tokens. Add the permissions they need, or revoke them.
- **Scripts that sign in with the secret of the first start** need an [access token](api.md#tokens) now.
- **Back up first**, as always. [One command](upgrading.md#with-one-command) backs up and upgrades the server; with PostgreSQL, make a dump yourself before.
- **With several replicas** this is a rolling update again, from v2.3.0.
- **The agents you have go on working.** Upgrade them to see why a host took another way.
- **No desktop app to download yet.** Use the web UI, or
  [build the app](../desktop/README.md#build) from the source.

### What is different without your doing

- **The rule *Disk filling up* is on in all projects**, so a disk can alert right after the upgrade. No channel sends it until you choose the rule there.
- **The rule *High usage* is on in new projects.** The projects that you have keep what they have.
- **After a stop of the server the topology, the host list and the overview say *Reconnecting***, and *Offline* only for hosts that are not back a minute after the first one.

## What is new since v2.3.0

### Hosts

- [How the network changed](hosts.md#the-network-in-the-past): a bar under *Hosts → Topology* shows when hosts went offline, came back or took another
  way. Drag it to see the network at that time, play it, or read the changes in words with their reason. It tells you, for example, that 20 hosts went
  offline together because all were connected through the same one.
- [When a disk will be full](hosts.md#when-a-disk-will-be-full): *Usage* and *Disk space* say it for a disk that has grown steadily and will be full within
  14 days. The rule alerts 7 days before, and the [weekly summary](alerts.md#weekly-summary) lists these disks.
- In the topology of now, a host that takes another way moves there, and an offline host stays behind the one it was last connected through.

### What is gone

- Signing in with the secret of the first start. It still makes the first administrator.
- Two settings for the life of a sign-in that had no effect since v2.0.0.
- Plugins whose signature does not cover `plugin.yaml`, on agents of v2.4.0. Only agents that came from v2.0.0-rc.1 can have one.
- The guides for v2.0.0 and its release candidates. From these, upgrade to v2.2.0 first.
- As long as version 2 is young, a minor version may remove parts of the API. [The changelog names each](api.md#what-stays-stable).

## If you know version 1

Version 1 was a reverse shell manager. Version 2 is a different program, for
administering your own hosts. There is no upgrade: nothing from version 1 is
taken over, neither its `config.yml` nor its connections. [Install](install.md)
version 2 as a new program and add each host with **Enroll agent**.

- **An agent runs on each host** and connects to the server over TLS. A new host
  waits until you approve it. The server no longer listens for reverse shells.
- **You work in the browser**, with users, roles and projects. The prompt of
  version 1, with commands such as `Jump` and `Interact`, is gone.
- **The REST API is a different one.** Scripts for version 1 and its Python SDK do
  not work with it. See [Using the REST API](api.md).

Version 1 gets no more fixes. Its last release,
[v1.5.1](https://github.com/WangYihang/Platypus/releases/tag/v1.5.1), stays on
GitHub. So do the talks about it, at
[KCon 2019](https://github.com/WangYihang/Presentations/blob/master/2019-08-24%20Introduction%20to%20Platypus%20(KCon)/Introduction%20to%20Platypus%20on%20KCon%202019.pdf) and
[GCSIS 2021](https://github.com/WangYihang/Presentations/blob/master/2021-04-24%20Introduction%20to%20Platypus%20(GCSIS)/Introduction%20to%20Platypus%20on%20GCSIS%202021.pptx).
