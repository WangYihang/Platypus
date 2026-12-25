import { execFile } from "node:child_process";
import { randomBytes } from "node:crypto";
import * as dgram from "node:dgram";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { promisify } from "node:util";

import { loginAsAdmin } from "../fixtures/auth";
import { restartBackend, stopBackend } from "../fixtures/backend";
import { BASELINE_HOST_ID, REPO_ROOT, backendURL } from "../fixtures/env";
import { type Line, openLine } from "../fixtures/line";
import { expect, test } from "../fixtures/test";

// Large files that go directly between a computer and a host (#646), from the
// switch in the page to a real platypus-cli. Its line to the server is slow;
// it and the agent find each other over the machine's own address.
const MiB = 1024 * 1024;
const run = promisify(execFile);
const mine = Object.values(os.networkInterfaces()).flat().find((a) => a && a.family === "IPv4" && !a.internal)?.address;

let dir: string;
let line: Line;
let stun: dgram.Socket;

async function api(method: string, route: string, body?: unknown) {
    const r = await fetch(`${backendURL}/api/v1${route}`, {
        method,
        headers: { "Content-Type": "application/json", Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    expect(r.ok, `${method} ${route}: ${r.status}`).toBe(true);
    return r.status === 204 ? undefined : r.json();
}
const set = (key: string, value: unknown) => api("PUT", `/admin/settings/${key}`, { value });

// answerSTUN says to each side where it comes from (RFC 8489). The server of the
// tests cannot: it listens on loopback only.
async function answerSTUN(address: string) {
    const s = dgram.createSocket("udp4");
    s.on("message", (ask, from) => {
        const answer = Buffer.alloc(32);
        ask.copy(answer, 4, 4, 20); // the magic number and the id of the request
        answer.writeUInt16BE(0x0101, 0);
        answer.writeUInt16BE(12, 2);
        answer.writeUInt32BE(0x00200008, 20); // XOR-MAPPED-ADDRESS
        answer.writeUInt16BE(1, 24);
        answer.writeUInt16BE(from.port ^ 0x2112, 26);
        from.address.split(".").forEach((b, i) => (answer[28 + i] = Number(b) ^ answer[4 + i]));
        s.send(answer, from.port, from.address);
    });
    await new Promise<void>((ok) => s.bind(0, address, ok));
    return s;
}

test.beforeEach(async () => {
    test.skip(!mine, "this machine has no address but loopback");
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "platypus-e2e-direct-"));
    line = await openLine(2 * MiB);
    line.down(MiB);
    stun = await answerSTUN(mine!);
});
test.afterEach(async () => {
    if (!mine) return;
    await api("PUT", "/projects/default/direct_policy", { enabled: false });
    await set("direct.enabled", false);
    await set("public_address.stun_servers", []);
    line.close();
    stun.close();
    fs.rmSync(dir, { recursive: true, force: true });
});

/** Turns both switches on, and returns what runs `platypus-cli cp`. */
async function ready() {
    await api("PUT", "/projects/default/direct_policy", { enabled: true });
    await set("direct.enabled", true);
    await set("public_address.stun_servers", [`${mine}:${stun.address().port}`]);
    fs.writeFileSync(file("ca.pem"), (await api("GET", "/install/trust")).tls_ca_pem);
    const { hostname } = await api("GET", `/projects/default/hosts/${BASELINE_HOST_ID}`);
    const cp = (from: string, to: string) =>
        run(path.join(REPO_ROOT, "build", "platypus-cli"), ["cp", from, to], {
            env: { ...process.env, HOME: dir, PLATYPUS_SERVER: line.url, PLATYPUS_TOKEN: process.env.PLATYPUS_E2E_ADMIN_TOKEN, PLATYPUS_CA: file("ca.pem"), PLATYPUS_PROJECT: "default" },
        });
    return { hostname, cp };
}
const file = (name: string) => path.join(dir, name);
const directCopies = async () => ((await api("GET", "/projects/default/activities?limit=100")).items as { action: string }[]).filter((a) => a.action === "file.direct").length;

test("a large file goes directly once the switches are on", async ({ page }) => {
    await loginAsAdmin(page);
    await page.goto("/projects/default/settings");
    const allow = page.getByRole("switch", { name: "Copy large files directly" });
    await expect(allow).not.toBeChecked();
    await allow.click();
    await expect(allow).toBeChecked();
    const { hostname, cp } = await ready();
    const before = await directCopies();

    const content = randomBytes(64 * MiB);
    fs.writeFileSync(file("here"), content);
    await cp(file("here"), `${hostname}:${file("up")}`);
    expect(content.equals(fs.readFileSync(file("up")))).toBe(true);
    expect(line.sent()).toBeLessThan(content.length / 2);
    await cp(`${hostname}:${file("up")}`, file("down"));
    expect(content.equals(fs.readFileSync(file("down")))).toBe(true);

    expect(await directCopies()).toBe(before + 2);
    await page.goto("/projects/default/activity/events");
    await expect(page.getByText("file.direct").first()).toBeVisible();
});

test("a direct copy goes on after the server was stopped and started", async () => {
    test.setTimeout(180_000);
    // The copy would outlast any grace; the test need not.
    await stopBackend();
    await restartBackend({ PLATYPUS_SHUTDOWN_GRACE: "1s" });
    await expect.poll(async () => (await api("GET", `/projects/default/hosts/${BASELINE_HOST_ID}`)).online, { timeout: 60_000 }).toBe(true);
    const { hostname, cp } = await ready();
    const content = randomBytes(256 * MiB);
    fs.writeFileSync(file("here"), content);
    for (const [from, to] of [[`${hostname}:${file("here")}`, "down"], [file("here"), "up"]] as const) {
        const before = await directCopies();
        const copy = cp(from, to === "up" ? `${hostname}:${file("up")}` : file("down"));
        await expect.poll(directCopies, { intervals: [20], timeout: 60_000 }).toBe(before + 1);
        // It waits, so that it cannot end before the server does.
        copy.child.kill("SIGSTOP");
        await stopBackend();
        expect(fs.existsSync(file(to))).toBe(false);
        await restartBackend({ PLATYPUS_SHUTDOWN_GRACE: "1s" });
        copy.child.kill("SIGCONT");
        await copy;
        expect(content.equals(fs.readFileSync(file(to)))).toBe(true);
    }
});
