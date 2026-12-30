import * as path from "node:path";
import { DatabaseSync } from "node:sqlite";

import { expect, test } from "../fixtures/test";
import { spawnAgent } from "../fixtures/agent";
import { createProject, listProjectHosts } from "../fixtures/api";
import { loginWithForm } from "../fixtures/auth";
import { BACKEND_HOST, BACKEND_PORT, backendURL } from "../fixtures/env";

// Browsers take every name under localhost to this machine.
const NEW = `new.localhost:${BACKEND_PORT}`;
const token = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;

// The other tests of this server want its own address in their commands.
test.afterAll(async () => {
    const reset = await fetch(`${backendURL}/api/v1/admin/settings/server.addresses`, { method: "DELETE", headers: { Authorization: `Bearer ${token}` } });
    expect(reset.ok).toBe(true);
});

test("a server with a new address asks to use it, and has the commands that bring the hosts back", async ({ page }) => {
    const slug = `moved-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, token, slug, slug);
    const agents = [await spawnAgent({ projectID: project.id }), await spawnAgent({ projectID: project.id })];
    const online = async () => (await listProjectHosts(backendURL, token, project.id)).map((h) => h.online);
    // A host that has only enrolled counts as online for a minute, also without its agent.
    const links = async () => {
        const res = await fetch(`${backendURL}/api/v1/projects/${project.id}/sessions`, { headers: { Authorization: `Bearer ${token}` } });
        return ((await res.json()) as { sessions: unknown[] }).sessions.length;
    };
    await expect.poll(links).toBe(2);
    await expect.poll(online).toEqual([true, true]);
    await Promise.all(agents.map((a) => a.kill()));
    await expect.poll(online).toEqual([false, false]);
    // One of them becomes a host with Windows, named as such an agent names it.
    const db = new DatabaseSync(path.join(process.env.PLATYPUS_E2E_TMPDIR!, "platypus.db"), { timeout: 5_000 });
    db.prepare("UPDATE hosts SET os = 'windows', platform = 'Microsoft Windows Server 2022 Standard Evaluation' WHERE id = (SELECT MIN(id) FROM hosts WHERE project_id = ?)").run(project.id);
    db.close();

    await loginWithForm(page, `https://${NEW}`);
    await page.goto(`/projects/${slug}/hosts`);
    const changed = page.getByRole("alert").filter({ hasText: "Has the address of this server changed?" });
    await changed.getByRole("button", { name: `Use ${NEW} from now on` }).click();
    await expect(changed).toHaveCount(0);

    const lost = page.getByRole("alert").filter({ hasText: "All hosts are offline" });
    await expect(lost).toContainText(`they know this server as ${BACKEND_HOST}:${BACKEND_PORT}, and this page is open at ${NEW}`);
    await lost.getByRole("button", { name: "Make the command" }).click();
    // The server has a CA of its own, so the command carries it (#709).
    await expect(lost).toContainText(new RegExp(`curl .*--cacert .*https://${NEW}/api/v1/install/`));
    await expect(lost).toContainText(new RegExp(`(iwr|irm|Invoke-\\w+).*https://${NEW}/api/v1/install/`, "i"));
});
