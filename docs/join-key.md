# Let hosts join by themselves

A new host with a **join key** joins its project by itself: it needs no server address, and nobody has to
approve it. This is for images, and for many hosts at once. For a single host an
[install command](hosts.md#a-new-host) does more: it also downloads the agent.

[中文](zh/join-key.md)

## Turn it on

1. *Settings → General → Join keys* in the project (permission `projects:settings`). It is off by default.
2. To let new hosts find the others by themselves, also turn on [hosts behind other hosts](hosts-behind-hosts.md#turn-it-on), for the
   server and the project. The hosts then answer on port 7420. Without it, the key has the server's address, and new hosts have to reach it.

## Make a key

*Hosts → Enrollment → Join keys → New join key* (permission `hosts:enroll`). The key is shown **once**.

| | |
|---|---|
| Hosts | How many can join with it: 100 if you change nothing. *No limit* allows any number |
| Valid for | 30 days if you change nothing. With *No end date*, only revoking ends it |
| Address in the key | Hosts that reach the server then join directly |
| Allowed networks | Compared with the address that the server sees. For a host that came through another one, that is the address of the other one |
| Tags | Every host that joins gets them. A tag that decides [who sees a host](permissions.md) needs `projects:settings` |
| Hosts to ask | Addresses of hosts of the project, 8 at most, for [networks where the search finds nobody](#where-the-search-finds-nobody) |

**Whoever has the key can add machines to the project** until it ends. Keep it like a password. Revoke it on the
same page when you do not need it any more: hosts that have joined stay.

When a key ends or is used up, new machines from an image with it no longer join. The page warns shortly before that:
make a new key then, and replace it in the image.

## On a host

The agent has to be there already. Then:

```bash
platypus-agent join pjoin_...
```

Other users of the host can see what is on a command line. With a file they do not:

```bash
platypus-agent --join-key-file /etc/platypus/join-key
```

If nobody answers, the agent says what it tried and what to check, and tries again: after a few seconds first, then
every 5 minutes at most. Once the host has joined, the same command only connects, and the key is not needed any more.

## In an image

Put three things into the image: the agent, the key in a file that only root can read, and a service.

- **Do not start the agent before you make the image.** An image with the data directory of an agent makes all
  its machines the same host.
- Every machine makes its own identity when it joins. Machines with the same name are hosts of their own.
- Make the key for as many hosts and as long as you need the image, and limit it to your network.

### Linux

`/etc/systemd/system/platypus-agent.service`:

```ini
[Unit]
Description=Platypus agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/platypus-agent --join-key-file /etc/platypus/join-key --data-dir /var/lib/platypus-agent
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
chmod 600 /etc/platypus/join-key
systemctl enable platypus-agent
```

Without `--now`: the service starts with the machines, not in the image.

### Windows

Let the machine install the service at its first start, such as in `C:\Windows\Setup\Scripts\SetupComplete.cmd`:

```bat
C:\Platypus\platypus-agent.exe --service install --join-key-file C:\Platypus\join-key
del C:\Platypus\join-key
```

The service keeps a copy of the key that only SYSTEM and administrators can read, and deletes it when the host has joined.

### macOS

`/Library/LaunchDaemons/platypus-agent.plist`, owned by root:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>platypus-agent</string>
  <key>ProgramArguments</key><array>
    <string>/usr/local/bin/platypus-agent</string>
    <string>--join-key-file</string><string>/etc/platypus/join-key</string>
    <string>--data-dir</string><string>/var/db/platypus-agent</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
</dict></plist>
```

On Linux and macOS the file with the key stays. Delete it on the machines once they have joined.

## Where the search finds nobody

The new host asks its own network segment with a multicast packet, `239.255.74.20`, UDP port 7420.

- **AWS, Azure and Google Cloud do not pass on such packets**, or not by default. Many wireless networks and networks
  of containers do not either. Give the key the addresses of some hosts there, or the server's.
- No router passes it on: at least one online host has to be in the same segment.
- The firewall of a host has to allow TCP and UDP port 7420 from the new ones.
- The firewall of a new host has to let the answer in. It comes from the address of the host, not from the multicast address.

## What to know before

- A host that answers learns the address of the new host, and that it has a key of its project. It learns neither the key nor what is
  said to the server. Other machines in the network only see that somebody looks for Platypus.
- **Remove or reject a host, and revoke its key too**: whoever has a key that is still good can delete the data of the agent and join again. The dialogs that remove or archive a host offer it.
- **Keys belong to the project, not to the person who made them.** They stay valid when that person leaves the project, loses `hosts:enroll` or is
  deleted, as images depend on them. The dialogs that remove a member, change their role or limit their hosts name the keys, if you have `hosts:enroll`
  yourself. Revoke those that the person may have kept.
- **If the certificate of a host has expired** because it was off for long, it joins again at its next start, as a new host in the list, but only if it still
  has the key and the key is good. The Windows service has deleted its copy, and elsewhere you may have deleted the file. Then run `platypus-agent join` with a good key there, as
  root or administrator: the agent of the host takes the key and joins with it.
- On a host that already has an agent of this server, `platypus-agent join` does not add the host again, also as root or administrator. The agent only takes the
  address in the key. If the agent is of another server, the command is refused. For a second agent on purpose, set `PLATYPUS_DATA_DIR` to a directory of its own.
- The address of a key in a file that is read at every start is tried last, when no address answers that the host knows.
- macOS has not been tried on a real machine yet.
- **When the server gets a [new address](agent-link.md#the-server-gets-a-new-address)**, hosts that have joined are told. An image whose key has only the old
  address still works where a host of the project answers in the network. Elsewhere make a new key and replace it in the image.
- With a [new server key](agent-link.md#rotating-the-server-key), make new join keys.
- Turning it off in the project stops all of its keys. They work again when it is on.

[How it works, and why it is safe](design/join-key.md)
