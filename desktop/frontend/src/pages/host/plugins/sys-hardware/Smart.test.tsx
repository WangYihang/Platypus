import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";

import type { DiskHealth, Host } from "@/lib/api";
import { loadTexts, setLanguage } from "@/i18n";
import { authJSON } from "@/lib/auth";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import { counters } from "./parts";
import { HealthCell, SmartNotice } from "./Smart";

vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));

const cell = (health?: DiskHealth) => render(<HealthCell health={health} />).container.textContent;

describe("HealthCell", () => {
    it("says passed only for a disk that said so", () => {
        expect(cell({ passed: true })).toBe("Passed");
        expect(cell({ passed: false })).toBe("Failing");
        expect(cell({ temperature_c: 40 })).toBe("Not known");
        for (const missing of ["not_installed", "needs_root", "too_old", "virtual", "raid_controller", "standby", "old_plugin", "something_new"]) {
            expect(cell({ missing })).not.toMatch(/Passed|^$/);
        }
    });

    it("says how old kept values are", () => {
        expect(cell({ missing: "standby", passed: true, read_at_unix: Date.now() / 1000 - 3 * 3600 })).toBe("Passed3 hours ago");
    });
});

describe("counters", () => {
    it("shows growth, and leaves out what the disk does not count", () => {
        expect(counters({ pending_sectors: 24, reallocated_sectors: 0, grew: [{ counter: "pending_sectors", from: 0, at_unix: 1 }] })).toEqual([
            { label: "Sectors that wait to be read again", value: "24 (0 before)" },
            { label: "Sectors replaced", value: "0" },
        ]);
    });
});

describe("in Chinese", () => {
    afterEach(() => setLanguage("en-US"));

    it("says why nothing is known, and how much a counter grew", async () => {
        await loadTexts("hardware");
        await setLanguage("zh-CN");
        expect(cell({ missing: "not_installed" })).toBe("未安装 smartctl");
        expect(cell({ missing: "something_new" })).toBe("未知");
        expect(counters({ pending_sectors: 24, grew: [{ counter: "pending_sectors", from: 0, at_unix: 1 }] })).toEqual([
            { label: "等待重新读取的扇区", value: "24（之前 0）" },
        ]);
    });
});

describe("SmartNotice", () => {
    const show = (platform: string, ...healths: DiskHealth[]) => {
        const items = healths.map((health, i) => ({ type: "disk", disk: { name: `sd${i}`, kind: "disk", health } }));
        vi.mocked(authJSON).mockResolvedValue({ items, total: items.length });
        const host = { host: { platform } as Host, sysInfo: null, access: accessAs("viewer") } as HostContextValue;
        return renderWithQueryClient(
            <HostContextProvider value={host}>
                <SmartNotice projectID="p1" hostID="h1" active />
            </HostContextProvider>,
        );
    };
    beforeEach(() => vi.mocked(authJSON).mockReset());

    it("has the command to install smartctl", async () => {
        show("ubuntu", { missing: "not_installed" }, { missing: "not_installed" }, { missing: "virtual" });
        expect(await screen.findByText("SMART: not available, smartctl is not installed (2 disks).")).toBeInTheDocument();
        expect(screen.getByText("apt install smartmontools")).toBeInTheDocument();
    });

    it("says nothing where nothing can be done", async () => {
        const { container } = show("debian", { missing: "virtual" }, { missing: "standby" }, { passed: true });
        await vi.waitFor(() => expect(authJSON).toHaveBeenCalled());
        expect(container).toBeEmptyDOMElement();
    });
});
