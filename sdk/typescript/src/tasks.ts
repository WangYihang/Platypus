import type { Client } from "./client.ts";
import { clock } from "./clock.ts";
import { pages } from "./api/http.ts";
import type * as t from "./api/types.gen.ts";

const OUTCOMES = "succeeded,failed,offline,cancelled,unknown";
const INTERVAL = 1; // seconds between two questions about a task

/** What came of a command on one host. */
export interface Result {
    host: string;
    hostId: string;
    /**
     * succeeded or failed. In a task also offline or cancelled, where nothing was
     * sent, and unknown, where the command may have run.
     */
    state: string;
    /** It ran and ended with 0. */
    ok: boolean;
    exitCode: number;
    /** Text: a byte that is none is lost. Use host.download for the contents of a file. */
    stdout: string;
    stderr: string;
    /** The output was longer. A task keeps 16 KiB of each. */
    truncated: boolean;
    /** Why it did not run, or what else went wrong. */
    error: string;
}

/**
 * Something that the server does on many hosts, as it was when it was asked for.
 * It goes on without this program.
 */
export class Task {
    readonly id: string;
    /** exec, agent_upgrade, plugin_install or plugin_upgrade */
    readonly kind: string;
    readonly title: string;
    /** Every host has its outcome. */
    readonly finished: boolean;
    readonly hosts: number;
    /** The hosts in each state (Result.state). */
    readonly counts: Record<string, number>;
    readonly created: Date;
    readonly #client: Client;

    constructor(client: Client, task: t.BulkTaskView) {
        this.id = task.id;
        this.kind = task.kind;
        this.title = task.title;
        this.finished = task.state === "finished";
        this.hosts = task.hosts;
        this.counts = task.counts;
        this.created = new Date(task.created_at_ms);
        this.#client = client;
    }

    /**
     * Waits for the task and gives the result of each host as soon as it is
     * there, until all are. Called again, it gives all of them again.
     */
    async *results(): AsyncGenerator<Result> {
        const { api } = this.#client, project = await this.#client.projectId();
        const seen = new Set<number>();
        for (;;) {
            // Asked before the hosts, so that none is missed at the end.
            const { finished } = await this.#client.task(this.id);
            for await (const page of pages((cursor) => api.bulkTaskHosts(project, this.id, { state: OUTCOMES, limit: 200, cursor }))) {
                for (const row of page.hosts ?? []) {
                    if (seen.has(row.seq)) continue;
                    seen.add(row.seq);
                    yield await this.#result(project, row);
                }
            }
            if (finished) return;
            await clock.sleep(INTERVAL);
        }
    }

    /** Asks for the whole output of a host that ran a command: the list has only its start. */
    async #result(project: string, row: t.BulkTaskHostView): Promise<Result> {
        const ran = this.kind === "exec" && (row.state === "succeeded" || row.state === "failed");
        const out = ran ? (await this.#client.api.bulkTaskHost(project, this.id, row.seq)).result : undefined;
        return {
            host: row.hostname ?? "", hostId: row.host_id ?? "", state: row.state, ok: row.state === "succeeded",
            exitCode: row.exit_code ?? 0, stdout: text(out?.stdout), stderr: text(out?.stderr),
            truncated: Boolean(out?.stdout_truncated || out?.stderr_truncated), error: row.error ?? "",
        };
    }

    /** Stops the task for the hosts that have not started. A command that runs already goes on. */
    async cancel(): Promise<void> {
        await this.#client.api.bulkTaskCancel(await this.#client.projectId(), this.id);
    }

    /** Starts a new task for the hosts that failed or were offline. This one must have finished. */
    async retry(): Promise<Task> {
        return new Task(this.#client, await this.#client.api.bulkTaskRetry(await this.#client.projectId(), this.id));
    }
}

const text = (encoded: string | undefined) => Buffer.from(encoded ?? "", "base64").toString("utf8");
