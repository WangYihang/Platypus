import type { DropPlacesJSON } from "@/lib/api/schema.gen";

import type { Session } from "../shell/session";
import type { Host } from "../world/host";
import { outside } from "../world/paths";
import { P, type Routes, notFound } from "./server";

// Files that are dropped on a terminal: where they belong.

const open = new Map<string, { host: Host; session: Session }>();
let last = 0;

/** Gives an open terminal the ID that it is asked by. */
export function opened(host: Host, session: Session): { id: string; closed: () => void } {
    const id = `terminal-${++last}`;
    open.set(id, { host, session });
    return { id, closed: () => open.delete(id) };
}

function placeOf(id: string): DropPlacesJSON {
    const at = open.get(id);
    if (!at) throw notFound("terminal");
    const { host, session } = at;
    const answer = { agent_id: host.id, os: host.os, drop_ticket: "demo" };
    // As an agent, which can only tell on Linux.
    if (host.os !== "linux") return { ...answer, folder: "", user: "", sure: false, why: host.os === "windows" ? "windows" : "system" };
    if (session.busy) return { ...answer, folder: outside(session.shell.cwd), user: "root", sure: false, why: "program" };
    return { ...answer, folder: outside(session.shell.cwd), user: "root", sure: true };
}

export const dropRoutes: Routes = {
    [`POST ${P}/shared/:shared/drop`]: ({ at }) => placeOf(at.shared!),
};
