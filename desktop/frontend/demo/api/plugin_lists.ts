// The lists that plugins read when a page asks for them: packages, users, jobs of cron,
// rules of the firewall and programs with capabilities.

import { groupsOf, usersOf } from "../world/accounts";
import { cronOf } from "../world/cron";
import { textOf } from "../world/files";
import { rulesOf } from "../world/firewall";
import type { Host } from "../world/host";
import { packageOf, packagesOf, pending } from "../world/packages";
import type { Method } from "./plugins";

export const installedPackages: Method = (h) => ({ backend: h.facts.system.family === "rhel" ? "dnf" : "apt", packages: packagesOf(h).map(({ name, version, arch }) => ({ name, version, arch })) });
export const upgradable: Method = (h) => ({ updates: pending(h).map((p) => ({ name: p.name, currentVersion: p.version, availableVersion: p.next })) });

const sudoers = (h: Host) =>
    ["/etc/sudoers", "/etc/sudoers.d"].flatMap((root) => [...h.files.walk(root)]).flatMap(([source, node]) =>
        (node.kind === "file" ? textOf(node).split("\n") : []).flatMap((line) => {
            const [, who, how] = /^([\w%][\w-]*)\s+(.*=.*)$/.exec(line.trim()) ?? [];
            return who && how ? [{ source, who, how }] : [];
        }));

const isPerson = (uid: number) => uid === 0 || (uid >= 1000 && uid < 60_000);

export const users: Method = (h, { include_system: all }) => ({
    users: usersOf(h).filter((u) => all || isPerson(u.uid)).map(({ gid: _gid, ...u }) => u),
    groups: groupsOf(h).filter((g) => all || isPerson(g.gid) || g.members.length > 0), sudoers: sudoers(h),
});

const CADENCES = ["hourly", "daily", "weekly", "monthly"];

export const cronJobs: Method = (h) => ({
    jobs: [
        ...cronOf(h).map((j) => ({ source: j.path, user: j.user, schedule: j.schedule, command: j.command, kind: j.path === "/etc/crontab" ? "system_crontab" : "cron_d", lineNo: j.line, enabled: true })),
        ...CADENCES.flatMap((schedule) => {
            const source = `/etc/cron.${schedule}`;
            return h.files.find(source) ? [...h.files.walk(source)].filter(([, n]) => n.kind === "file").map(([command]) => ({ source, user: "root", schedule, command, kind: "run_parts", enabled: true })) : [];
        }),
    ],
});

const DIRECTIONS: Record<string, string> = { input: "in", output: "out", forward: "both" };

export const firewall: Method = (h) => ({
    rules: rulesOf(h).map(({ chain, text }, i) => {
        const after = (word: string) => new RegExp(`\\b${word} "?([^\\s"]+)`).exec(text)?.[1] ?? "";
        const action = text.split(" ").at(-1)!;
        return { id: `inet-filter-${i}`, name: text, chain: `inet filter/${chain}`, direction: DIRECTIONS[chain], action: action === "accept" ? "allow" : action, protocol: /\b(tcp|udp|icmp|ipv6-icmp)\b/.exec(text)?.[1] ?? "", src: after("saddr"), dst: after("daddr"), srcPort: after("sport"), dstPort: after("dport"), enabled: true };
    }),
});

/** Those that the packages give to a program. */
const CAPS: [path: string, caps: string, from: string][] = [["/usr/bin/ping", "cap_net_raw=ep", "iputils-ping"], ["/usr/bin/mtr-packet", "cap_net_raw=ep", "mtr-tiny"], ["/usr/bin/newuidmap", "cap_setuid=ep", "shadow-utils"], ["/usr/bin/newgidmap", "cap_setgid=ep", "shadow-utils"]];

export const caps: Method = (h, { include_allowlisted: all }) => ({ entries: all ? CAPS.filter(([, , from]) => packageOf(h, from)).map(([path, c]) => ({ path, caps: c, allowlisted: true, risk: "low" })) : [] });
