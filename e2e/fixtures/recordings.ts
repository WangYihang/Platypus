import { type Page, expect } from "@playwright/test";
import { readFileSync, statSync } from "node:fs";
import * as path from "node:path";

const MIN = 60_000;
const iso = (ago: number) => new Date(Date.now() - ago).toISOString();

// What internal/rfb and internal/desktoprec made of a real desktop: XFCE under
// TigerVNC at 2560x1080, with a made-up page of metrics and a file of alert rules.
const PICTURES = path.join(import.meta.dirname, "desktop", "recording.desktop");
const INPUT = path.join(import.meta.dirname, "desktop", "recording.input");
const LENGTH = 61_220;

/** When in it the second change of the file has just been saved. */
export const SAVED = 27_150;

/** Moves the player of a recording to a time. */
export async function playAt(page: Page, ms: number): Promise<void> {
    const position = page.getByRole("slider", { name: "Position" });
    const length = async () => Number(await position.getAttribute("max"));
    await expect.poll(length).toBeGreaterThan(ms); // it is 1 until the recording is there
    const box = (await position.boundingBox())!;
    await position.click({ position: { x: (box.width * ms) / (await length()), y: box.height / 2 } });
}

// fakeRecordings answers the list with made-up recordings, and the newest of
// them, that of a desktop, with the files beside this one.
export async function fakeRecordings(page: Page): Promise<void> {
    const recording = (id: string, hostname: string, username: string, ago: number, more: object) => ({
        id, project_id: "p", host_id: `host-${hostname}`, host_hostname: hostname, username, kind: "terminal", shell: "bash",
        status: "completed", cols: 180, rows: 42, frame_count: 400, started_at: iso(ago * MIN), ...more,
    });
    const items = [
        recording("r1", "metrics-fra-01", "vera", 18, {
            kind: "desktop", shell: "vnc:5900", cols: 2560, rows: 1080, duration_ms: LENGTH,
            size_bytes: statSync(PICTURES).size + statSync(INPUT).size,
        }),
        recording("r2", "db-fra-01", "omar", 47, { duration_ms: 412_000, size_bytes: 86_300 }),
        recording("r3", "web-fra-02", "vera", 131, { duration_ms: 96_000, size_bytes: 21_900 }),
        recording("r4", "edge-sin-01", "omar", 1310, { duration_ms: 1_284_000, size_bytes: 402_700, shell: "zsh" }),
        recording("r5", "web-sjc-01", "vera", 1495, { duration_ms: 233_000, size_bytes: 48_100 }),
    ];
    const list = { items, total: items.length, recording_enabled: true, retention_days: 90 };
    await page.route(/\/recordings(\?|$)/, (route) => (route.request().resourceType() === "document" ? route.fallback() : route.fulfill({ json: list })));
    await page.route("**/recordings/r1/desktop_input", (route) => route.fulfill({ contentType: "application/x-ndjson", body: readFileSync(INPUT) }));
    await page.route("**/recordings/r1/desktop", (route) => {
        const all = readFileSync(PICTURES);
        const [, from, to] = /^bytes=(\d*)-(\d*)$/.exec(route.request().headers()["range"] ?? "")!;
        const first = from ? Number(from) : Math.max(0, all.length - Number(to));
        const last = from ? Number(to) : all.length - 1;
        return route.fulfill({
            status: 206, contentType: "application/octet-stream", body: all.subarray(first, last + 1),
            headers: { "Content-Range": `bytes ${first}-${last}/${all.length}` },
        });
    });
}
