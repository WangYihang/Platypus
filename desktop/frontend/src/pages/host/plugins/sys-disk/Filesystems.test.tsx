import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { getHostSysInfo } from "@/lib/api";
import { accessAs } from "@/testing/access";

import { HostContextProvider, type HostContextValue } from "../../HostContext";
import { Filesystems } from "./Filesystems";

vi.mock("@/lib/api", async (original) => ({ ...(await original<object>()), getHostSysInfo: vi.fn() }));
vi.mock("@/lib/api/agents/plugins", () => ({
    invokePluginRPC: async () => ({
        filesystems: [{ mountpoint: "C:\\", source: "C", fstype: "", sizeBytes: 100, usedBytes: 50, availableBytes: 50, percentUsed: 50 }],
    }),
}));

beforeEach(() => {
    vi.mocked(getHostSysInfo).mockReset().mockResolvedValue({
        disks: [
            { mountpoint: "C:", device: "C:", total_bytes: 100, used_bytes: 50 },
            { mountpoint: "C:\\data\\volume\\", device: "C:\\data\\volume\\", total_bytes: 200, used_bytes: 50 },
        ],
    } as Awaited<ReturnType<typeof getHostSysInfo>>);
});

const show = (hostOS: string) =>
    render(
        <MemoryRouter>
            <QueryClientProvider client={new QueryClient()}>
                <HostContextProvider value={{ host: { os: hostOS }, access: accessAs("viewer") } as HostContextValue}>
                    <Filesystems projectID="p" hostID="h" agentID="a" pluginID="x" active hostOS={hostOS} />
                </HostContextProvider>
            </QueryClientProvider>
        </MemoryRouter>,
    );

it("lists the volumes of Windows that have a folder instead of a letter", async () => {
    show("windows");
    expect(await screen.findByText("C:\\data\\volume\\")).toBeInTheDocument();
    expect(screen.getByText("C:\\")).toBeInTheDocument();
    expect(screen.queryByText("C:")).toBeNull();
    expect(screen.getByRole("progressbar", { name: /volume/ })).toHaveAttribute("aria-valuenow", "25");
});

it("asks only the plugin elsewhere", async () => {
    show("linux");
    await screen.findByText("C:\\");
    expect(getHostSysInfo).not.toHaveBeenCalled();
});
