// What a host is asked to do from its page: read something now, or stop, start or restart
// a service or container. Like the server: what takes longer than 2 seconds is a task.

import type * as api from "@/lib/api/schema.gen";

import { changed } from "../world/changes";
import { world } from "../world/current";
import type { Host } from "../world/host";
import { now } from "../world/time";
import type { Task } from "./bulk_tasks";
import { Refusal } from "./server";

const TASK_AFTER = 2000;
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Does it at the end of ms. An error in the answer is that of the host. */
async function takes<T>(h: Host, ms: number, kind: Task["kind"], title: string, end: () => T | Promise<T>): Promise<T> {
    if (ms <= TASK_AFTER) {
        await sleep(ms);
        return end();
    }
    await sleep(TASK_AFTER);
    // Later: the tasks need the shell, and what it runs needs this.
    const { addTask } = await import("./bulk_tasks");
    return new Promise((resolve) => {
        addTask(world.visitor, [h], {
            kind, title,
            work: async () => {
                await sleep(ms - TASK_AFTER);
                const answer = await end();
                resolve(answer);
                const { error } = (answer ?? {}) as { error?: string };
                return error ? { state: "failed", error } : { state: "succeeded" };
            },
        });
    });
}

const reads = new Map<string, number>();
const READ_TAKES = 5000;

export const readingSince = (h: Host, read: string) => reads.get(`${h.id} ${read}`);

/** Reads it, and answers after 2 seconds that it goes on. */
export async function readNow(h: Host, read: string, end: () => void): Promise<Response> {
    const key = `${h.id} ${read}`;
    if (!reads.has(key)) {
        reads.set(key, now());
        void takes(h, READ_TAKES, "inventory_read", read, () => {
            reads.delete(key);
            end();
            changed();
        });
    }
    const reading: api.StillReading = { read, reading_since_unix: reads.get(key)! };
    await sleep(TASK_AFTER);
    return Response.json({ reading } satisfies api.StillReadingJSON, { status: 202 });
}

const acting = new Map<string, api.Acting[]>();

export const actionsOn = (h: Host) => acting.get(h.id) ?? [];

const TAKES: Partial<Record<api.Acting["action"], number>> = { stop: 4000, restart: 5000 };

/** Does it to the target, which people call name. */
export async function act<T>(h: Host, { kind, target, action }: Pick<api.Acting, "kind" | "target" | "action">, name: string, end: () => T | Promise<T>): Promise<T> {
    if (actionsOn(h).some((a) => a.kind === kind && a.target === target)) throw new Refusal(409, "conflict", `something is being done to this ${kind}`);
    const own = { kind, target, action, since_unix: now() };
    acting.set(h.id, [...actionsOn(h), own]);
    try {
        return await takes(h, TAKES[action] ?? 0, `${kind}_action`, `${action} ${name}`, end);
    } finally {
        acting.set(h.id, actionsOn(h).filter((a) => a !== own));
        changed();
    }
}
