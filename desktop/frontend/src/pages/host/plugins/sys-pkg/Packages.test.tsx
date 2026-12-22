import { expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import { invokePluginRPC } from "@/lib/api/agents/plugins";

import { Packages } from "./Packages";

vi.mock("@/lib/api/agents/plugins", () => ({ invokePluginRPC: vi.fn() }));

it("says that a list is cut, from the answer as the plugin sends it", async () => {
    // ListInstalledResponse in examples/plugins/system/sys-pkg-linux.
    vi.mocked(invokePluginRPC).mockResolvedValue({
        packages: [{ name: "bash", version: "5.2", arch: "amd64" }],
        backend: "apt",
        truncated_at: 7000,
    });
    render(
        <MemoryRouter>
            <QueryClientProvider client={new QueryClient()}>
                <Packages projectID="p1" hostID="h1" hostOS="linux" agentID="a1" pluginID="com.platypus.sys-pkg-linux" active />
            </QueryClientProvider>
        </MemoryRouter>,
    );
    expect(await screen.findByText(/The host has 7,000; the first 1 are listed/)).toBeInTheDocument();
});
