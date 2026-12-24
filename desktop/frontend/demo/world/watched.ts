// The files whose changes Platypus reports, and what they were when somebody last agreed.

import { type File, type Node, isWithin, newFile, textOf } from "./files";
import type { Host } from "./host";
import { shopConf } from "./story";
import { DAY, OPENED } from "./time";

export type Weight = "high" | "medium";

export const DEFAULTS: { path: string; severity: Weight }[] = [
    { path: "/etc/passwd", severity: "high" }, { path: "/etc/group", severity: "high" }, { path: "/etc/sudoers", severity: "high" }, { path: "/etc/sudoers.d", severity: "high" },
    { path: "/etc/ssh/sshd_config", severity: "high" }, { path: "/root/.ssh/authorized_keys", severity: "high" }, { path: "/etc/shadow", severity: "medium" }, { path: "/etc/crontab", severity: "medium" },
    { path: "/etc/systemd/system", severity: "medium" },
];

/** What this project watches beside those. */
export const OWN: { path: string; severity: Weight }[] = [{ path: "/etc/nginx/conf.d", severity: "medium" }, { path: "/etc/haproxy", severity: "medium" }];

export interface Change {
    path: string;
    severity: Weight;
    before?: File;
    after?: File;
    /** Between these two looks at the file. */
    from: number;
    seen: number;
}

/** What a file was before the story changed it. */
const FORMER: Record<string, (text: string) => string> = {
    "web-01:/etc/nginx/conf.d/shop.conf": () => shopConf(false),
    "mail-01:/etc/ssh/sshd_config": (text) => text.replace("PasswordAuthentication yes", "PasswordAuthentication no"),
};

/** How long after a change it was looked at, for one of the story. */
const LOOKED_AFTER = 23 * 60 + 17;

export class Watched {
    readonly since: number;
    private readonly agreed = new Map<string, File>();

    constructor(private readonly host: Host) {
        this.since = Math.max(host.facts.installedAt + 2 * DAY, OPENED - 176 * DAY - host.seed * 5411);
        for (const { path, file } of this.now()) {
            const former = FORMER[`${host.facts.name}:${path}`];
            this.agreed.set(path, former ? newFile(former(textOf(file)), this.since, file.owner, file.mode) : file);
        }
    }

    now(): { path: string; file: File; severity: Weight }[] {
        const { files } = this.host;
        return [...DEFAULTS, ...OWN].flatMap(({ path: root, severity }) =>
            files.find(root) ? [...files.walk(root)].filter((f): f is [string, File] => isFile(f[1])).map(([path, file]) => ({ path, file, severity })) : [],
        );
    }

    /** What is not as somebody agreed to, the newest first. */
    changes(): Change[] {
        const there = new Map(this.now().map((w) => [w.path, w]));
        const paths = new Set([...there.keys(), ...this.agreed.keys()]);
        return [...paths].flatMap((path): Change[] => {
            const [before, now] = [this.agreed.get(path), there.get(path)];
            if (before && now && same(before, now.file)) return [];
            const changedAt = now?.file.mtime ?? this.host.files.dir(nearest(this.host, path)).mtime;
            const seen = Math.min(changedAt + (changedAt < OPENED ? LOOKED_AFTER : 0), this.host.lastSeen() + 2);
            return [{ path, severity: now?.severity ?? weightOf(path), before, after: now?.file, from: seen - 3600, seen }];
        }).sort((a, b) => b.seen - a.seen);
    }

    accept(path: string) {
        const now = this.now().find((w) => w.path === path);
        if (now) this.agreed.set(path, now.file);
        else this.agreed.delete(path);
    }
}

const isFile = (node: Node): node is File => node.kind === "file";
const weightOf = (path: string) => [...DEFAULTS, ...OWN].find((w) => isWithin(path, w.path))?.severity ?? "medium";
const same = (a: File, b: File) => a === b || (a.mode === b.mode && a.owner === b.owner && a.size === b.size && textOf(a) === textOf(b));

function nearest(host: Host, path: string): string {
    let at = path;
    while (host.files.find(at)?.kind !== "dir") at = at.slice(0, at.lastIndexOf("/")) || "/";
    return at;
}
