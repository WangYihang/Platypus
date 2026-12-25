import { type RemoteInfo, createSocket } from "node:dgram";
import type { AddressInfo } from "node:net";

import { loginAsAdmin } from "../fixtures/auth";
import { BASELINE_HOST_ID, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// The public address of a host (#679): the real agent asks a STUN server that
// an admin added, and the page of the host says who told it.

const ADDRESS = "203.0.113.7";
const COOKIE = 0x2112a442;

/** The answer to a binding question (RFC 8489): it comes from ADDRESS. */
function answer(question: Buffer, from: RemoteInfo): Buffer {
    const out = Buffer.alloc(32);
    out.writeUInt16BE(0x0101, 0);
    out.writeUInt16BE(12, 2);
    question.copy(out, 4, 4, 20); // the cookie and the ID of the question
    out.writeUInt16BE(0x0020, 20); // XOR-MAPPED-ADDRESS
    out.writeUInt16BE(8, 22);
    out.writeUInt8(1, 25);
    out.writeUInt16BE(from.port ^ (COOKIE >>> 16), 26);
    out.writeUInt32BE((Buffer.from(ADDRESS.split(".").map(Number)).readUInt32BE() ^ COOKIE) >>> 0, 28);
    return out;
}

async function setting(key: string, method: "PUT" | "DELETE", value?: unknown) {
    const r = await fetch(`${backendURL}/api/v1/admin/settings/public_address.${key}`, {
        method,
        headers: { "Content-Type": "application/json", Authorization: `Bearer ${process.env.PLATYPUS_E2E_ADMIN_TOKEN}` },
        body: method === "PUT" ? JSON.stringify({ value }) : undefined,
    });
    expect(r.ok).toBe(true);
}

const stun = createSocket("udp4");
stun.on("message", (question, from) => stun.send(answer(question, from), from.port, from.address));

test.beforeAll(() => new Promise<void>((ok) => stun.bind(0, "127.0.0.1", ok)));
test.afterAll(async () => {
    stun.close();
    await setting("stun_servers", "DELETE");
    await setting("websites", "DELETE");
});

test("a host shows its public address and which STUN server told it", async ({ page }) => {
    const server = `127.0.0.1:${(stun.address() as AddressInfo).port}`;
    await setting("websites", "PUT", false);
    await setting("stun_servers", "PUT", [server]);

    await loginAsAdmin(page);
    await page.goto("/admin/settings");
    await expect(page.getByRole("textbox", { name: "Other STUN servers" })).toHaveValue(server);
    await expect(page.getByRole("switch", { name: "Ask websites" })).not.toBeChecked();

    await page.goto(`/projects/default/hosts/${BASELINE_HOST_ID}/info`);
    await expect(page.getByText(ADDRESS, { exact: true }).first()).toBeVisible();
    await expect(page.getByText(`STUN ${server}`)).toBeVisible();
});
