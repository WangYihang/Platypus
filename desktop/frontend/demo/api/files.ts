import type * as api from "@/lib/api/schema.gen";
import { type V2FileEntry } from "@/platform/App.web";

import { DIR_SIZE, type Node, bytesOf, nameOf } from "../world/files";
import { changed } from "../world/changes";
import { world } from "../world/current";
import type { Host } from "../world/host";
import { inside } from "../world/paths";
import { GB, iso, now } from "../world/time";
import { type Work, addTask, viewOf } from "./bulk_tasks";
import { AGENT, type Call, Refusal, type Routes, liveHost } from "./server";

const DIRECTORY = 0o040000;
const REGULAR = 0o100000;
// A browser would have to hold the whole file.
const MOST_READ = 0.05 * GB;

function entry(name: string, node: Node, { os }: Host): V2FileEntry {
    const dir = node.kind === "dir";
    return { name, mode: (dir ? DIRECTORY : REGULAR) | node.mode, mode_known: os !== "windows", size: dir ? DIR_SIZE : node.size, mtime_unix_nano: node.mtime * 1e9 };
}

const path = ({ query }: Call, name = "path") => {
    const p = inside(query.get(name) ?? "");
    if (!p.startsWith("/")) throw new Refusal(400, "invalid_argument", `${name} is not absolute`);
    return p === "/" ? p : p.replace(/\/+$/, "");
};
const on = ({ query }: Call, name: string) => ["1", "true"].includes(query.get(name) ?? "");
const extension = (name: string) => (name.includes(".", 1) ? name.slice(name.lastIndexOf(".") + 1) : "");

const SORTS: Record<string, (e: V2FileEntry) => string | number> = {
    name: (e) => e.name, size: (e) => e.size, mtime: (e) => e.mtime_unix_nano, mode: (e) => e.mode, type: (e) => extension(e.name),
};

function list(c: Call) {
    const at = path(c);
    const h = liveHost(c);
    const dir = h.files.dir(at);
    const q = (c.query.get("q") ?? "").toLowerCase();
    const all = [...dir.entries].map(([name, node]) => entry(name, node, h)).filter((e) => e.name.toLowerCase().includes(q) && !(on(c, "hide_hidden") && e.name.startsWith(".")));
    const by = SORTS[c.query.get("sort") ?? "name"] ?? SORTS.name!;
    const down = on(c, "desc") ? -1 : 1;
    const isDir = (e: V2FileEntry) => (e.mode & DIRECTORY && !(e.mode & REGULAR) ? 0 : 1);
    all.sort((a, b) => (on(c, "dirs_first") && isDir(a) - isDir(b)) || (by(a) < by(b) ? -down : by(a) > by(b) ? down : a.name < b.name ? -1 : 1));
    const offset = Number(c.query.get("offset")) || 0;
    const entries = all.slice(offset, offset + (Number(c.query.get("limit")) || 10_000));
    return {
        entries, complete: true, paged: true, browse: on(c, "browse"), snapshot: `${at} ${dir.mtime}`, total: all.length, dir_total: dir.entries.size, offset,
        has_more: offset + entries.length < all.length, taken_at: iso(now()),
    };
}

function read(c: Call) {
    const file = liveHost(c).files.file(path(c));
    const [offset, length] = [Number(c.query.get("offset")) || 0, Number(c.query.get("length")) || file.size];
    if (Math.min(length, file.size - offset) > MOST_READ) throw new Refusal(400, "too_large", "The demo has only the size of this file, not its content.");
    const bytes = bytesOf(file, offset, length);
    return new Response(bytes, { headers: { "Content-Type": "application/octet-stream", "Content-Length": String(bytes.length) } });
}

const TRASH = "/tmp/.platypus-trash";

/** So that one sees how it goes on, and can stop it. */
const ONE_TAKES = 250;

/** A task that takes paths away one after another and goes on after a failure. */
function removal(c: Call, kind: "file_delete" | "file_trash", paths: string[], take: (h: Host, path: string, i: number) => void) {
    const work: Work = async (h, _request, row) => {
        const failures: api.PathFailure[] = [];
        const removed: api.PathsRemoved = { total: paths.length, done: 0, left: 0, failures, ...(kind === "file_trash" && { trash: TRASH }) };
        row.removed = removed;
        for (const [i, path] of paths.entries()) {
            await new Promise((r) => setTimeout(r, ONE_TAKES));
            if (row.state !== "running") return {}; // stopped
            try {
                take(h, path, i);
                removed.done++;
            } catch (err) {
                failures.push({ path, error: err instanceof Error ? err.message : String(err) });
                removed.left++;
            }
            changed();
        }
        return failures.length > 0 ? { state: "failed", code: "some_left", removed } : { state: "succeeded", removed };
    };
    const title = paths.length > 1 ? `${paths.length} in ${paths[0]!.slice(0, paths[0]!.lastIndexOf("/") + 1)}` : paths[0]!;
    return viewOf(addTask(world.visitor, [liveHost(c)], { kind, title, request: { paths }, work }));
}

export const fileRoutes: Routes = {
    [`GET ${AGENT}/fs/list`]: list,
    [`GET ${AGENT}/fs/read`]: read,
    [`GET ${AGENT}/fs/stat`]: (c) => ({ entry: entry(nameOf(path(c)), liveHost(c).files.get(path(c)), liveHost(c)) }),
    [`DELETE ${AGENT}/fs/remove`]: (c) => {
        liveHost(c).files.remove(path(c), { recursive: on(c, "recursive") });
        return { ok: true };
    },
    [`POST ${AGENT}/fs/delete`]: async (c) => {
        const { paths } = await c.json<api.PathsToDelete>();
        return removal(c, "file_delete", paths, (h, p) => h.files.remove(p, { recursive: true }));
    },
    [`POST ${AGENT}/fs/trash`]: async (c) => {
        const { paths } = await c.json<api.PathsToTrash>();
        const at = Date.now();
        return removal(c, "file_trash", paths, (h, p, i) => {
            h.files.mkdir(TRASH, { parents: true, mode: 0o700 });
            h.files.rename(p, `${TRASH}/${at + i}-${nameOf(p)}`);
        });
    },
    [`POST ${AGENT}/fs/rename`]: (c) => {
        liveHost(c).files.rename(path(c, "from"), path(c, "to"));
        return { ok: true };
    },
    [`POST ${AGENT}/fs/mkdir`]: (c) => {
        liveHost(c).files.mkdir(path(c), { parents: on(c, "mkdirs"), mode: Number(c.query.get("mode")) || 0o755 });
        return { ok: true };
    },
    [`PATCH ${AGENT}/fs/mode`]: (c) => {
        liveHost(c).files.get(path(c)).mode = Number(c.query.get("mode")) & 0o7777;
        return { ok: true };
    },
};

