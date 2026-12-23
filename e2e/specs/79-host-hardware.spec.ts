import { expect, test } from "../fixtures/test";
import { loginAsAdmin, loginAsMember } from "../fixtures/auth";
import { fakeFleet } from "../fixtures/fleet";

// The Hardware view (#449).
const URL = "/projects/default/hosts/host-web/hardware";

test("Hardware says what the host is made of and how its kernel does", async ({ page }) => {
    const fleet = await fakeFleet(page);
    await loginAsAdmin(page);
    await page.goto(URL);
    const view = page.getByTestId("host-view-body-hardware");
    const machine = view.getByRole("region", { name: "Machine" });

    await expect(view.getByRole("button", { name: /A RAID is missing a disk/ })).toBeVisible();
    await expect(machine).toContainText("Supermicro AS-1015A-MT");
    await expect(machine).toContainText("1 socket, 16 cores, 32 threads");
    await expect(machine).toContainText("tsa: Vulnerable");
    await expect(machine).not.toContainText("meltdown");
    await expect(view.getByTestId("hardware-dimms-table").locator("tbody tr")).toHaveCount(3);
    await expect(view.getByTestId("hardware-disks-table").locator("tbody tr").first()).toContainText("Disk missing");

    const array = view.getByTestId("hardware-arrays-table").locator("tbody tr");
    await expect(array).toContainText("1 of 2 missing");
    await expect(array.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "40");
    const disks = view.getByTestId("hardware-disks-table").locator("tbody tr");
    await expect(disks.filter({ hasText: "nvme0n1" })).toContainText("Passed41 °C12 %");
    await expect(disks.filter({ hasText: "sdb" })).toContainText("smartctl missing");
    await expect(view).toContainText("SMART: not available, smartctl is not installed (1 disk)");
    const asleep = disks.filter({ hasText: "Samsung 870" });
    await expect(asleep).toContainText("9 hours ago");
    await expect(asleep).toContainText("Unreadable sectors");
    await asleep.click();
    await expect(view).toContainText("The disk sleeps and was not woken");
    await expect(view).toContainText("24 (0 before)");
    await expect(view).toContainText("not verified on a physical disk");

    const devices = view.getByTestId("hardware-devices-table").locator("tbody tr");
    await expect(devices).toHaveCount(3);
    await view.getByRole("button", { name: "Bus", exact: true }).click();
    await page.getByRole("menuitemcheckbox", { name: "USB" }).click();
    await page.keyboard.press("Escape");
    await expect(devices).toHaveCount(1);
    await expect(page).toHaveURL(/bus=usb/);

    // From a finding to the module, on the other tab.
    await view.getByRole("button", { name: /A kernel module without a valid signature/ }).click();
    await view.getByRole("button", { name: "Show the modules" }).click();
    const modules = view.getByTestId("hardware-modules-table").locator("tbody tr");
    await expect(modules).toHaveCount(1);
    await expect(modules).toContainText("zfs");

    await expect(view.getByRole("region", { name: "Running kernel" })).toContainText("a module without a valid signature is loaded");
    const starts = view.getByRole("region", { name: "Starts" });
    await expect(starts).toContainText("after a shutdown at");
    await expect(starts.getByText("No shutdown before")).toHaveCount(1);
    const log = view.getByTestId("system-log-table").locator("tbody tr");
    await expect(log).toHaveCount(3);
    await expect(log.first()).toContainText("Disk failure on nvme1n1p2");

    await view.getByRole("button", { name: "Collect now" }).click();
    await expect(page.getByText(/Collected 19 parts, 5 findings/)).toBeVisible();
    expect(fleet.calls).toContain("POST /hosts/host-web/hardware/refresh");
});

test("a viewer sees that there is a serial number, not which", async ({ page }) => {
    await fakeFleet(page, { role: "viewer" });
    await loginAsMember(page, "viewer");
    await page.goto(URL);
    const view = page.getByTestId("host-view-body-hardware");
    await expect(view.getByText(/^Serial numbers, module parameters/)).toBeVisible();
    await expect(view.getByRole("region", { name: "Machine" })).toContainText("Serial numberHidden");
    await view.getByTestId("hardware-dimms-table").locator("tbody tr").first().click();
    await expect(view).not.toContainText("80CE012316045B2F1A");
    await expect(view.getByRole("button", { name: "Collect now" })).toBeDisabled();
});
