import { confirmIdentity, loginAsAdmin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// #550: the whole way, with the real MCP endpoint and the token from the
// configuration the page shows.
interface Server {
    url: string;
    headers: Record<string, string>;
}

// rpc is one MCP request, sent the way an AI client sends it.
async function rpc(server: Server, method: string, params: object) {
    const r = await fetch(server.url, {
        method: "POST",
        headers: { ...server.headers, "Content-Type": "application/json", Accept: "application/json, text/event-stream" },
        body: JSON.stringify({ jsonrpc: "2.0", id: 1, method, params }),
    });
    return { status: r.status, body: r.ok ? await r.json() : undefined };
}

const connect = (server: Server) =>
    rpc(server, "initialize", {
        protocolVersion: "2025-06-18",
        capabilities: {},
        clientInfo: { name: "e2e-client", version: "1.0" },
    });

test("An AI agent is connected, used and revoked", async ({ page }) => {
    const name = `e2e agent ${Date.now()}`;
    await loginAsAdmin(page);
    await page.goto("/account/ai-agents");
    await expect(page.getByTestId("mcp-settings")).toContainText("--mcp-allow-exec");
    await page.getByRole("link", { name: "Connect an AI agent" }).click();

    // The test server is on this computer, and commands are off on it.
    await expect(page.getByText(/works only on the computer the server runs on/)).toBeVisible();
    await expect(page.getByRole("radio", { name: /run commands/ })).toBeDisabled();
    await expect(page.getByRole("radio", { name: /^Look at hosts/ })).toBeChecked();
    await page.getByRole("radio", { name: /^Another client/ }).click();
    await page.getByLabel("Name").fill(name);
    await page.getByRole("button", { name: "Create the configuration" }).click();
    await confirmIdentity(page);

    // In view without scrolling, and it stays there.
    const waiting = page.getByText("Waiting for the first connection");
    await expect(waiting).toBeInViewport();
    await expect(page.getByRole("link", { name: "platypus-ca.pem" })).toBeVisible();
    const shown = await page.locator("code", { hasText: "mcpServers" }).textContent();
    const server: Server = JSON.parse(shown!).mcpServers.platypus;
    expect(server.url).toBe(`${backendURL}/api/v1/mcp`);
    const secret = server.headers.Authorization.replace("Bearer ", "");
    expect(page.url()).not.toContain(secret);
    expect(await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }]))).not.toContain(secret);

    // A REST request with the token is not a connection.
    await fetch(`${backendURL}/api/v1/projects`, { headers: server.headers });
    // The page asks again and again. The second answer from now on was asked
    // for after the request.
    for (let i = 0; i < 2; i++) await page.waitForResponse(/\/account\/pat\/[^/]+$/);
    await expect(waiting).toBeVisible();

    expect((await connect(server)).status).toBe(200);
    await expect(page.getByText("Connected", { exact: true })).toBeVisible();
    await expect(page.getByText(/e2e-client 1\.0 reached this server/)).toBeVisible();

    const hosts = await rpc(server, "tools/call", { name: "list_hosts", arguments: { project: "default" } });
    expect(hosts.body.result.isError).toBeFalsy();
    const files = await rpc(server, "tools/call", {
        name: "fs_list",
        arguments: { host: hosts.body.result.structuredContent.hosts[0].id, path: "/" },
    });
    expect(files.body.result.isError).toBe(true);

    await page.getByRole("link", { name: "Done" }).click();
    const row = page.getByRole("row", { name: new RegExp(name) });
    await expect(row).toContainText("e2e-client 1.0");
    await expect(row).toContainText("Look at hosts");
    await expect(page.getByText(secret)).toHaveCount(0);

    // What it did: the calls of this token, the refused one among them.
    await row.getByRole("button", { name: /^Activity of/ }).click();
    await page.getByRole("menuitem", { name: "Default" }).click();
    await expect(page).toHaveURL(/activity\/events\?token=/);
    const events = page.getByTestId("events-table");
    await expect(events.getByText("host.list")).toBeVisible();
    await expect(events.getByText("file.list")).toBeVisible();
    await page.getByRole("button", { name: `Remove filter Token ${name}` }).click();
    await expect(page).not.toHaveURL(/token=/);

    await page.goto("/account/ai-agents");
    await page.getByRole("button", { name: `Revoke ${name}` }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
    await expect(row).toHaveCount(0);
    expect((await connect(server)).status).toBe(401);
});
