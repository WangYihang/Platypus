import type { Client } from "./client.ts";
import { type CopyOptions, download } from "./download.ts";
import { NotRun, PlatypusError } from "./errors.ts";
import { pages } from "./api/http.ts";
import type * as t from "./api/types.gen.ts";
import type { Result } from "./tasks.ts";
import { Terminal } from "./terminal.ts";
import { upload } from "./upload.ts";

export type { CopyOptions } from "./download.ts";

/** How long a command may run, the most that the server allows. */
export const EXEC_TIMEOUT_MS = 5 * 60 * 1000;
const MAX_READ_FILE = 16 << 20;

/** An entry of a directory. */
export interface File {
    name: string;
    size: number;
    /** Type and permissions, as in fs.Stats. 0 if the host has none. */
    mode: number;
    isDir: boolean;
    modified: Date;
    /** Where a symbolic link leads. */
    linkTo: string;
}

const newFile = (e: t.RestFileEntry): File => ({
    name: e.name ?? "", size: e.size ?? 0, mode: e.mode ?? 0, isDir: ((e.mode ?? 0) & 0o170000) === 0o040000,
    modified: new Date((e.mtime_unix_nano ?? 0) / 1e6), linkTo: e.symlink_target ?? "",
});

/** One host, as it was when it was asked for. */
export class Host {
    readonly id: string;
    /** What some operations of client.api want in place of id. */
    readonly agentId: string;
    /** Its alias, or else its hostname. */
    readonly name: string;
    readonly os: string;
    readonly address: string;
    readonly online: boolean;
    /** By key; the value may be empty. */
    readonly tags: Record<string, string>;
    readonly lastSeen: Date | undefined;
    readonly #client: Client;

    constructor(client: Client, h: t.HostResponse) {
        this.id = h.id;
        this.agentId = h.agent_id ?? "";
        this.name = h.primary_alias || h.hostname || h.id;
        this.os = h.os ?? "";
        this.address = h.primary_ip ?? "";
        this.online = h.online;
        this.tags = Object.fromEntries((h.tags ?? []).map((tag) => [tag.key, tag.value ?? ""]));
        this.lastSeen = h.last_seen_at ? new Date(h.last_seen_at) : undefined;
        this.#client = client;
    }

    /**
     * Runs a program and waits for it. After 5 minutes it is stopped, with exit
     * code -1. There is no shell: use exec("sh", "-c", line) for one. An exit code
     * other than 0 is a result, no error.
     */
    async exec(command: string, ...args: string[]): Promise<Result> {
        const r = await this.#client.api.exec(await this.#client.projectId(), this.agentId, { command, args, timeout_ms: EXEC_TIMEOUT_MS });
        if (r.error) throw new NotRun(`${this.name}: the command did not run: ${r.error}`);
        const exitCode = r.exit_code ?? 0;
        return {
            host: this.name, hostId: this.id, state: exitCode === 0 ? "succeeded" : "failed", ok: exitCode === 0, exitCode,
            stdout: r.stdout ?? "", stderr: r.stderr ?? "",
            truncated: Boolean(r.stdout_truncated || r.stderr_truncated), error: "",
        };
    }

    /**
     * Starts a shell in a terminal of this size, for a program that answers
     * questions or stays in a directory. For one command take exec; a person takes
     * platypus-cli terminal. It resolves once the shell runs, so nothing that is
     * written gets lost. shell is a program such as /bin/zsh; without it the usual
     * one of the host starts. container is the name or the full ID of a container of
     * the host to start it in.
     */
    async terminal(columns: number, rows: number, { shell, container }: { shell?: string; container?: string } = {}): Promise<Terminal> {
        return Terminal.start(await this.#client.openTerminal(this.agentId, { shell, container }), columns, rows);
    }

    /** The entries of a directory. */
    async *files(dir: string): AsyncGenerator<File> {
        const project = await this.#client.projectId();
        for await (const page of pages((cursor) => this.#client.api.fsList(project, this.agentId, dir, { limit: 200, cursor }))) {
            if (!page.complete && !page.next_cursor) throw new PlatypusError(`${this.name}: the agent is too old to list all of ${dir}`);
            for (const e of page.entries ?? []) yield newFile(e);
        }
    }

    /** The contents of a file of at most 16 MiB. */
    async readFile(path: string): Promise<Uint8Array> {
        const project = await this.#client.projectId();
        const data = await (await this.#client.api.fsDownload(project, this.agentId, path, { length: MAX_READ_FILE + 1 })).bytes();
        if (data.length > MAX_READ_FILE) throw new PlatypusError(`${path}: larger than 16 MiB; use download`);
        return data;
    }

    /**
     * Copies the file local to remote, an absolute path on the host. It is sent in
     * parts and goes on after a broken connection. remote appears once all of it
     * is there. If there is one already, the error has the code already_exists,
     * unless replace is set.
     */
    async upload(local: string, remote: string, options: CopyOptions = {}): Promise<void> {
        await upload(this.#client.api, [await this.#client.projectId(), this.agentId], local, remote, options);
    }

    /**
     * Copies the file remote on the host to local. It goes on after a broken
     * connection, unless the file changed meanwhile. local appears once all of it
     * is there. If there is one already, the error has the code EEXIST, unless
     * replace is set; then it keeps its permissions.
     */
    async download(remote: string, local: string, options: CopyOptions = {}): Promise<void> {
        await download(this.#client.api, [await this.#client.projectId(), this.agentId], remote, local, options);
    }
}
