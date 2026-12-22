import { fillLogin } from "../fixtures/auth";
import { backendURL } from "../fixtures/env";
import { expect, test } from "../fixtures/test";
import { topology } from "../fixtures/topology";

// The UI as the server serves it: with its Content-Security-Policy, which
// has to let the worker that arranges a large topology start.
test.use({ baseURL: backendURL });

test("a large topology is arranged on the server's own page", async ({ page }) => {
    await page.goto("/login");
    await fillLogin(page, undefined, undefined, backendURL);
    await expect(page).toHaveURL(/\/projects/);
    await page.route(/\/api\/v1\/projects\/[^/]+\/topology$/, (r) => r.fulfill({ json: topology(300) }));
    const worker = page.waitForEvent("worker");
    const served = await page.goto("/projects/default/hosts/topology");
    expect(served!.headers()["content-security-policy"]).toContain("worker-src 'self'");
    expect((await worker).url()).toContain(`${backendURL}/assets/linkLayout.worker-`);
    await expect(page.locator("[aria-label^='Topology of'] canvas").first()).toBeVisible();
    await expect(page.getByText(/^Arranging/)).toHaveCount(0, { timeout: 30_000 });
});
