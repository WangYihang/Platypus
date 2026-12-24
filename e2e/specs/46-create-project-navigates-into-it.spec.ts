import { expect, test } from "../fixtures/test";

import { loginAsAdmin } from "../fixtures/auth";

// Newly-created projects should land the user inside the project
// they just made — they're about to do something in it. The previous
// behaviour kept them on /projects, where they had to click their
// own freshly-made tile to actually enter. The drop-back to the grid
// kills momentum at the only moment in the onboarding chain where
// the user has done a correct thing on their own.
//
// We navigate to /hosts (not /overview) because Hosts is the next
// concrete thing they should do (enrol an agent); /overview is a
// dashboard that's empty until at least one agent exists.
test.describe("project creation — navigates into the new project", () => {
    test("after Create succeeds the user lands on /projects/<slug>/hosts", async ({
        page,
    }) => {
        await loginAsAdmin(page);
        // Enter the Default project so the top-bar project switcher
        // (which hosts the "+ new project" footer action) renders —
        // the trigger is gated on `currentProject != null` and the
        // /projects landing page never mounts it.
        await page.getByRole("button", { name: /Default .*created/i }).click();
        await expect(page).toHaveURL(/\/projects\/default\/overview$/);

        await page.getByTestId("project-switcher-trigger").click();
        await page
            .getByRole("button", { name: /new project/i })
            .first()
            .click();

        const dialog = page.getByRole("dialog");
        await expect(dialog).toBeVisible();

        // Slug is unique per run so we can re-run the spec without
        // colliding with the seeded "default" / "staging".
        const slug = `nav-test-${Date.now().toString(36)}`;
        await dialog.getByLabel(/name/i).fill(`Nav Test ${slug}`);
        await dialog.getByLabel(/slug/i).fill(slug);
        await dialog.getByRole("button", { name: /^create$/i }).click();

        // After creation we should be inside the new project, on Hosts.
        await expect(page).toHaveURL(
            new RegExp(`/projects/${slug}/hosts(?:[?#]|$)`),
            { timeout: 10_000 },
        );
    });
});
