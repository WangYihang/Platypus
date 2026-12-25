import { execFile } from "node:child_process";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { promisify } from "node:util";

import { type AgentHandle, spawnAgent } from "../fixtures/agent";
import { createProject, getInstallTrust, listProjectHosts, postJSON } from "../fixtures/api";
import { loginAsAdmin } from "../fixtures/auth";
import { REPO_ROOT, backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";

// One's own ssh (#669): the commands of the host's page with the real
// platypus-cli and the ssh of this machine, and the project's switch.
const run = promisify(execFile);
const admin = process.env.PLATYPUS_E2E_ADMIN_TOKEN!;

let agent: AgentHandle | undefined;
test.afterEach(() => agent?.kill());

test("the commands of the page open a host by ssh, until the project turns it off", async ({ page }) => {
    // Setup leaves out a name that two hosts have, as agents of other tests on this machine do.
    const slug = `ssh-${Date.now().toString(36)}`;
    const project = await createProject(backendURL, admin, "SSH", slug);
    agent = await spawnAgent({ projectID: project.id, ownHome: true });
    const [host] = await listProjectHosts(backendURL, admin, project.id);
    const tools = `/projects/${slug}/hosts/${host.id}/ssh-tools`;

    await loginAsAdmin(page);
    await page.goto(tools);
    const setup = await page.getByText(/^platypus-cli ssh setup/).innerText();
    expect(setup).toBe(`platypus-cli ssh setup --project ${slug}`);
    const connect = await page.getByText(/^ssh \S+$/).innerText();
    await expect(page.getByText(/^Recorded, picture and input/)).toBeVisible();

    // A home of its own: setup writes to ~/.ssh. ssh itself looks for that of the user, hence -F.
    const home = mkdtempSync(join(tmpdir(), "platypus-e2e-ssh-"));
    const env = { ...process.env, HOME: home, PATH: `${join(REPO_ROOT, "build")}:${process.env.PATH}` };
    const shell = (command: string) => run("sh", ["-c", command], { env, timeout: 20_000 });
    writeFileSync(join(home, "ca.pem"), (await getInstallTrust(backendURL, admin)).tls_ca_pem!);
    const pat = await postJSON<{ token: string }>(`${backendURL}/api/v1/account/pat`, { name: "ssh", ttl_seconds: 3600 }, admin);
    writeFileSync(join(home, "token"), pat.token, { mode: 0o600 });
    await shell(`platypus-cli login ${backendURL} --token-stdin --ca "$HOME/ca.pem" < "$HOME/token"`);

    await shell(setup);
    const ssh = connect.replace(/^ssh /, 'ssh -F "$HOME/.ssh/platypus_config" ');
    expect((await shell(`${ssh} 'echo from-the-host; exit 0'`)).stdout).toBe("from-the-host\n");
    await expect(shell(`${ssh} 'exit 7'`)).rejects.toMatchObject({ code: 7 });
    await expect(page.getByRole("cell", { name: "Ran echo from-the-host; exit 0" })).toBeVisible();

    const on = page.getByRole("switch", { name: "Allow SSH tools" });
    await page.goto(`/projects/${slug}/settings/ssh-tools`);
    await on.click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Turn off" }).click();
    await expect(on).not.toBeChecked();
    await expect(shell(`${ssh} true`)).rejects.toMatchObject({ stderr: expect.stringContaining("ssh is turned off in this project") });
    await page.goto(tools);
    await expect(page.getByText("SSH tools are off in this project.")).toBeVisible();
    await page.getByRole("link", { name: "Project settings" }).click();
    await on.click();
    await expect(on).toBeChecked();
    await shell(`${ssh} true`);
});
