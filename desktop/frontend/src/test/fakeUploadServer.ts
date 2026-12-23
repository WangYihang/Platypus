// A server for the upload tests: the routes under /fs/uploads as
// docs/design/resumable-upload.md has them, with a host in memory.
import { ApiError } from "../lib/apiError";
import type { UploadStatus } from "../lib/upload-parts";

type Fault = (method: string, path: string) => void;
type OpenRequest = { path: string; size: number; replace?: boolean };

const sha = async (...b: Uint8Array<ArrayBuffer>[]) => bytes(new Blob([await crypto.subtle.digest("SHA-256", await bytes(new Blob(b)))]));

export const refuse = (status: number, code?: string, more: object = {}) =>
    new ApiError(status, JSON.stringify({ error: code ?? "no", code, ...more }));

export const lost = () => new TypeError("Failed to fetch");

export class FakeUploadServer {
    readonly calls: string[] = [];
    readonly servers = new Set<string>();
    /** Files on the host. */
    readonly files = new Map<string, Uint8Array>();
    /** Links on the host; one to a file that is not there leads nowhere. */
    readonly links = new Map<string, string>();
    /** Run before and after each request; they throw what goes wrong. */
    before: Fault = () => {};
    after: Fault = () => {};
    st?: UploadStatus & { path: string };
    data = new Uint8Array();
    private chain = new Uint8Array(32);

    constructor(readonly partSize: number) {}

    fetch = async (serverId: string, path: string, init: RequestInit = {}): Promise<Response> => {
        this.servers.add(serverId);
        init.signal?.throwIfAborted();
        const url = new URL(path, "http://x");
        const method = init.method ?? "GET";
        const short = url.pathname.replace(/^.*\/agents\/[^/]+\/fs/, "").replace(/^.*\/transfers/, "/transfers");
        this.calls.push(`${method} ${short}${url.searchParams.has("offset") ? `@${url.searchParams.get("offset")}` : ""}`);
        this.before(method, short);
        const answer = await this.answer(method, short, url, init);
        this.after(method, short);
        return new Response(JSON.stringify(answer), { status: 200 });
    };

    private async answer(method: string, path: string, url: URL, init: RequestInit): Promise<unknown> {
        const body = () => JSON.parse(init.body as string) as OpenRequest;
        if (path === "/stat") {
            const path = url.searchParams.get("path")!;
            const link_to = this.links.get(path);
            const f = this.files.get(link_to ?? path);
            if (!f && link_to) return { entry: { size: 7, mtime_unix_nano: 1.7e18, symlink_target: link_to } };
            if (!f) throw refuse(502, "upstream");
            return { entry: { size: f.length, mtime_unix_nano: 1.7e18 }, link_to };
        }
        if (path === "/upload") {
            const f = await bytes(init.body as Blob);
            this.files.set(this.real(url.searchParams.get("path")!), f);
            return { bytes_written: f.length };
        }
        if (path === "/uploads") return this.open(body());
        return this.goOn(method, path, url, init);
    }

    /** The file at a path, which may be a link. */
    private real(path: string): string {
        const link = this.links.get(path);
        if (link && !this.files.has(link)) throw refuse(409, "conflict");
        return link ?? path;
    }

    private open({ path, size, replace }: OpenRequest) {
        const target = this.real(path);
        if (this.files.has(target) && !replace) {
            throw refuse(409, "already_exists", { target: { size: 1, modified_at: "2026-12-01T00:00:00Z", link_to: this.links.get(path) } });
        }
        this.st = { path: target, transfer_id: "t1", status: "running", state: "open", size, part_size: this.partSize, received: 0, chain: "0".repeat(64) };
        this.data = new Uint8Array(size);
        this.chain = new Uint8Array(32);
        return this.st;
    }

    private async goOn(method: string, path: string, url: URL, init: RequestInit) {
        const st = this.st!;
        if (path === "/transfers/t1/cancel") {
            Object.assign(st, { status: "canceled", state: undefined });
            return {};
        }
        if (method === "GET") return this.settle();
        if (st.status !== "running") throw refuse(410, "gone");
        if (path.endsWith("/finish")) {
            const target = this.files.has(st.path) && !(JSON.parse(init.body as string) as { replace: boolean }).replace && this.changed;
            Object.assign(st, target ? { state: "target_changed", target: { size: 3, modified_at: "2026-12-01T00:00:00Z" } } : { state: "finishing", error: undefined });
            return st;
        }
        if (url.searchParams.get("offset") !== String(st.received) || url.searchParams.get("chain") !== st.chain) {
            throw refuse(409, "upload_position", { upload: st });
        }
        const part = await bytes(init.body as Blob);
        if (part.length !== Math.min(this.partSize, st.size - st.received)) throw refuse(400, "invalid_argument");
        this.data.set(part, st.received);
        this.chain = await sha(this.chain, await sha(part));
        st.received += part.length;
        st.chain = Array.from(this.chain, (x) => x.toString(16).padStart(2, "0")).join("");
        return { ...st };
    }

    /** The target appeared while the upload ran. */
    changed = false;
    /** Why the host cannot finish, once each. */
    finishErrors: string[] = [];

    private settle() {
        const st = this.st!;
        if (st.state === "finishing") {
            const error = this.finishErrors.shift();
            if (error) Object.assign(st, { state: "open", error });
            else {
                this.files.set(st.path, this.data);
                Object.assign(st, { status: "done", state: undefined });
            }
        }
        return { ...st };
    }
}

async function bytes(b: Blob): Promise<Uint8Array<ArrayBuffer>> {
    return new Uint8Array(await b.arrayBuffer());
}
