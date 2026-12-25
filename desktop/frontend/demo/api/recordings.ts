import type * as api from "@/lib/api/schema.gen";

import type { Host } from "../world/host";
import type { Person } from "../world/people";
import { world } from "../world/current";
import { hashOf } from "../world/random";
import { iso, now } from "../world/time";
import type { Visit } from "../world/visits";
import { fleet } from "../world/world";
import { has, lets, page } from "./pages";
import { type Call, P, type Routes, notFound } from "./server";

/** What the screen showed, and when, as in an asciinema cast. */
type Frame = [seconds: number, kind: "o", text: string];

interface Recording {
    view: api.RecordingView;
    frames: Frame[];
}

const encoder = new TextEncoder();
const cast = ({ view, frames }: Recording) =>
    [{ version: 2, width: view.cols, height: view.rows, timestamp: Date.parse(view.started_at) / 1000, env: { TERM: "xterm-256color", SHELL: view.shell } }, ...frames].map((line) => `${JSON.stringify(line)}\n`).join("");

const recordings: Recording[] = [];

function begin(id: string, host: Host, who: Person, at: number, cols: number, rows: number): Recording {
    const view: api.RecordingView = {
        id, kind: "terminal", project_id: host.project.id, host_id: host.id, host_hostname: host.facts.name, agent_id: host.agentID, user_id: who.id, username: who.name, cols, rows, shell: host.kind.shell,
        started_at: iso(at), status: "recording", duration_ms: 0, frame_count: 0, size_bytes: 0,
    };
    const recording = { view, frames: [] };
    recordings.push(recording);
    return recording;
}

function finish(recording: Recording, seconds: number, error?: string) {
    const { view, frames } = recording;
    const ended_at = new Date(Date.parse(view.started_at) + seconds * 1000).toISOString();
    Object.assign(view, { status: error ? "failed" : "completed", error_message: error, ended_at, duration_ms: Math.round(seconds * 1000), frame_count: frames.length, size_bytes: encoder.encode(cast(recording)).length });
}

/** A session of before: each command is typed key by key, just before it ran. */
function replay(host: Host, visit: Visit) {
    const recording = begin(`rec-${visit.id}`, host, visit.who, visit.at, 120, 32);
    let cwd = host.os === "windows" ? "C:\\Windows\\system32" : "~";
    const show = (at: number, text: string) => recording.frames.push([Math.round(Math.max(0, at) * 1000) / 1000, "o", text.replace(/\r?\n/g, "\r\n")]);
    const prompt = () => host.kind.prompt(host.facts.name, cwd);
    show(0.31, prompt());
    for (const { at, command, output } of visit.steps) {
        const keys = Array.from(command);
        const pauses = keys.map((_, i) => 0.035 + 0.11 * hashOf(command, i));
        let time = at - visit.at - pauses.reduce((sum, p) => sum + p, 0);
        keys.forEach((key, i) => show((time += pauses[i]!), key));
        const folder = /^cd (\S+)/.exec(command)?.[1];
        if (folder) cwd = folder;
        show(time + 0.2, `\n${output}${command === "exit" ? "exit\n" : prompt()}`);
    }
    recording.view.title = visit.title;
    finish(recording, visit.end - visit.at + hashOf(visit.id), visit.broken);
}

for (const host of fleet) for (const visit of host.visits) if (visit.via === "platypus") replay(host, visit);

/** Records a terminal that the visitor opens. */
export function record(host: Host, columns: number, rows: number) {
    const start = performance.now();
    const seconds = () => Math.round(performance.now() - start) / 1000;
    const recording = begin(`rec-${host.facts.name}-${now()}-${recordings.length}`, host, world.visitor, now(), columns, rows);
    return { output: (text: string) => void recording.frames.push([seconds(), "o", text]), end: () => finish(recording, seconds()) };
}

const SORTS: Record<string, (v: api.RecordingView) => number | string> = { duration: (v) => v.duration_ms, size: (v) => v.size_bytes, started_at: (v) => v.started_at };

function list({ at, query }: Call): api.RecordingPage {
    const by = SORTS[query.get("sort") ?? ""] ?? SORTS.started_at!;
    const down = query.get("sort") && query.get("desc") !== "true" ? -1 : 1;
    const all = recordings.map((r) => r.view).filter(
        (v) => v.project_id === at.project && lets(query, "status", v.status) && lets(query, "host_id", v.host_id) && lets(query, "user_id", v.user_id) && has(query, v.title, v.shell, v.username, v.host_hostname),
    );
    return { ...page(all.sort((a, b) => (by(a) < by(b) ? down : by(a) > by(b) ? -down : 0)), query), recording_enabled: true, retention_days: 90 };
}

function recordingOf(id = ""): Recording {
    const recording = recordings.find((r) => r.view.id === id);
    if (!recording) throw notFound("recording");
    return recording;
}

const ONE = `${P}/recordings/:recording`;
const castOf = ({ at }: Call) => new Response(cast(recordingOf(at.recording)), { headers: { "Content-Type": "application/x-asciicast" } });

export const recordingRoutes: Routes = {
    [`GET ${P}/recordings`]: list,
    [`GET ${ONE}`]: ({ at }) => recordingOf(at.recording).view,
    [`GET ${ONE}/cast`]: castOf,
    // Only the screen was kept, so there are no keys to show.
    [`GET ${ONE}/cast_with_input`]: castOf,
    // The server would have no address of a bucket either: the page takes the cast.
    [`GET ${ONE}/download_url`]: () => {
        throw notFound("download url");
    },
    [`PATCH ${ONE}`]: async (c) => Object.assign(recordingOf(c.at.recording).view, { title: (await c.json<{ title: string }>()).title }),
    [`DELETE ${ONE}`]: ({ at }) => void recordings.splice(recordings.indexOf(recordingOf(at.recording)), 1),
};
