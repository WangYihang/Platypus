import type { UploadStatus } from "@/lib/upload-parts";

import { FileError, parentOf } from "../world/files";
import type { Host } from "../world/host";
import { inside } from "../world/paths";
import { iso } from "../world/time";
import { AGENT, type Call, Refusal, type Routes, liveHost, notFound } from "./server";

const PART = 4 * 1024 ** 2;
const MOST = 100 * 1024 ** 2;

interface Upload {
    host: Host;
    path: string;
    parts: Blob[];
    status: UploadStatus;
}

const uploads = new Map<string, Upload>();

function uploadOf({ at }: Call): Upload {
    const upload = uploads.get(at.upload!);
    if (!upload) throw notFound("upload");
    return upload;
}

async function start(c: Call): Promise<UploadStatus> {
    const host = liveHost(c);
    const { size, replace, ...to } = await c.json<{ path?: string; folder?: string; name?: string; size: number; replace: boolean }>();
    const asked = to.path ?? `${to.folder}/${to.name}`;
    const path = inside(asked);
    const there = host.files.find(path);
    if (there?.kind === "dir") throw new FileError("EISDIR", path);
    if (there && !replace) throw new Refusal(409, "already_exists", `${asked} exists`, { path: asked, target: { size: there.size, modified_at: iso(there.mtime) } });
    if (size > host.files.free(host.files.diskOf(path))) throw new FileError("ENOSPC", path);
    if (size > MOST) throw new Refusal(400, "too_large", "The demo takes files of up to 100 MB.");
    const status: UploadStatus = { transfer_id: `upload-${uploads.size + 1}`, status: "running", state: "open", size, received: 0, part_size: PART, chain: "0".repeat(64) };
    uploads.set(status.transfer_id, { host, path, parts: [], status });
    return status;
}

async function part(c: Call): Promise<UploadStatus> {
    const { parts, status } = uploadOf(c);
    parts.push(await new Response(c.body).blob());
    const sent = new Blob(parts);
    const { chainOf } = await import("@/lib/upload-parts");
    return Object.assign(status, { received: sent.size, chain: await chainOf(sent, sent.size, PART) });
}

async function put({ files }: Host, path: string, sent: Blob) {
    files.mkdir(parentOf(path), { parents: true });
    files.write(path, new Uint8Array(await sent.arrayBuffer()));
}

/** A small file, also one from the editor. */
async function atOnce(c: Call) {
    const sent = await new Response(c.body).blob();
    await put(liveHost(c), inside(c.query.get("path")!), sent);
    return { bytes_written: sent.size };
}

async function finish(c: Call): Promise<UploadStatus> {
    const { host, path, parts, status } = uploadOf(c);
    await put(host, path, new Blob(parts));
    return Object.assign(status, { status: "done" });
}

export const uploadRoutes: Routes = {
    [`PUT ${AGENT}/fs/upload`]: atOnce,
    [`POST ${AGENT}/fs/uploads`]: start,
    [`GET ${AGENT}/fs/uploads/:upload`]: (c) => uploadOf(c).status,
    [`PUT ${AGENT}/fs/uploads/:upload`]: part,
    [`POST ${AGENT}/fs/uploads/:upload/finish`]: finish,
};
