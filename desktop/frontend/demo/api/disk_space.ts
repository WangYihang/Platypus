import type * as api from "@/lib/api/schema.gen";

import { DIR_SIZE, type Dir, type Node, isWithin, joinPath, sizeOf } from "../world/files";
import type { Host } from "../world/host";
import { MB, now } from "../world/time";
import { outside } from "../world/paths";
import type { Disk } from "../world/tree";
import { forecastsOf } from "./forecast";
import { HOST, type Routes, hostOf, liveHost, notFound } from "./server";

const DEPTH = 6;
const KNOWN: [api.DiskSpaceKnown["kind"], string][] = [["logs", "/var/log"], ["journal", "/var/log/journal"], ["package_cache", "/var/cache/apt"], ["containers", "/var/lib/docker"], ["kernels", "/boot"]];

const nodes = (h: Host, disk: Disk) => [...h.files.walk(disk.mountpoint, true)];

function fileSystem(h: Host, disk: Disk): api.DiskSpaceFileSystem {
    return {
        device: disk.device, mountpoint: disk.mountpoint, type: disk.fstype, total_bytes: disk.total, used_bytes: h.files.used(disk),
        inodes: Math.round(disk.total / 16_384), inodes_used: 11 + nodes(h, disk).length,
    };
}

/** What a directory and all below it take, the largest first. */
function treeOf(h: Host, disk: Disk, name: string, path: string, node: Node, depth = 0): api.DiskSpaceTree {
    if (node.kind === "file") return { name, bytes: sizeOf(node) };
    const elsewhere = (p: string) => h.files.disks.some((d) => d !== disk && isWithin(p, d.mountpoint) && !isWithin(disk.mountpoint, d.mountpoint));
    const entries = [...(node as Dir).entries]
        .map(([child, n]): [string, string, Node] => [child, joinPath(path, child), n])
        .filter(([, p]) => !elsewhere(p))
        .map(([child, p, n]) => treeOf(h, disk, child, p, n, depth + 1))
        .sort((a, b) => b.bytes - a.bytes);
    const bytes = DIR_SIZE + entries.reduce((sum, e) => sum + e.bytes, 0);
    const shown = depth < DEPTH ? entries.filter((e) => e.bytes >= MB / 2) : [];
    const rest = entries.slice(shown.length);
    return { name, bytes, directory: true, entries: shown, others: rest.length, others_bytes: rest.reduce((sum, e) => sum + e.bytes, 0), ...(depth >= DEPTH && entries.length > 0 && { cut: true }) };
}

function search(h: Host, disk: Disk): api.DiskSpaceResult {
    const all = nodes(h, disk);
    const files = all.filter(([, n]) => n.kind === "file").map(([path, n]) => ({ path, bytes: sizeOf(n) }));
    const directories = all.flatMap(([path, n]) => (n.kind === "dir" ? [{ path, entries: n.entries.size }] : []));
    const system = fileSystem(h, disk);
    const found = all.reduce((sum, [, n]) => sum + sizeOf(n), 0);
    const known = KNOWN.filter(([, path]) => h.files.find(path) && h.files.diskOf(path) === disk).map(([kind, path]) => ({ kind, path, bytes: h.files.size(path, true) }));
    return {
        searched_at_unix: now(), duration_ms: 900 + files.length * 3, file_system: system, files: files.length, directories: directories.length, unreadable_directories: 0, agent_is_root: true,
        shared_blocks: false, found_bytes: found, unexplained_bytes: system.used_bytes - found, tree: treeOf(h, disk, disk.mountpoint, disk.mountpoint, h.files.dir(disk.mountpoint)),
        largest_files: files.sort((a, b) => b.bytes - a.bytes).slice(0, 20), deleted: [], deleted_bytes: 0, deleted_files: 0, known,
        most_entries: directories.sort((a, b) => b.entries - a.entries).slice(0, 5),
    };
}

// The last search of each file system, as the server keeps it.
const results = new Map<Disk, api.DiskSpaceResult>();

function diskOf(h: Host, mountpoint: string | null): Disk {
    const disk = h.files.disks.find((d) => d.mountpoint === mountpoint);
    if (!disk) throw notFound("file system");
    return disk;
}

function overview(h: Host): api.HostDiskSpace {
    const soon = forecastsOf(h);
    return { host_id: h.id, file_systems: h.files.disks.map((disk) => ({ ...fileSystem(h, disk), last_search: results.get(disk), forecast: soon.find((f) => f.mountpoint === outside(disk.mountpoint)) })) };
}

export const diskSpaceRoutes: Routes = {
    [`GET ${HOST}/disk-space`]: (c) => {
        const h = hostOf(c);
        if (!c.query.has("mountpoint")) return overview(h);
        const result = results.get(diskOf(h, c.query.get("mountpoint")));
        if (!result) throw notFound("result");
        return { host_id: h.id, result };
    },
    [`POST ${HOST}/disk-space/search`]: async (c) => {
        const h = liveHost(c);
        const disk = diskOf(h, (await c.json<{ mountpoint: string }>()).mountpoint);
        const result = search(h, disk);
        results.set(disk, result);
        return new Response(`${JSON.stringify({ result } satisfies api.DiskSpaceEvent)}\n`, { headers: { "Content-Type": "application/x-ndjson" } });
    },
};
