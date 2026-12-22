import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

vi.mock("../../../lib/api/hostLogs", () => ({
    hostLogs: vi.fn(),
}));

import { hostLogs, HostLogs } from "../../../lib/api/hostLogs";
import HostLogsView from "./HostLogsView";
import { pickOption } from "@/testing/dialogs";

const mockedHostLogs = vi.mocked(hostLogs);

function renderView(props: { plugin?: string; active?: boolean } = {}) {
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    return render(
        <HostLogsView
            projectID="p1"
            hostID="h1"
            plugin={props.plugin}
            active={props.active ?? true}
        />,
        { wrapper: Wrapper },
    );
}

function response(over: Partial<HostLogs> = {}): HostLogs {
    return {
        entries: [],
        forwarding: { supported: true, streaming: true, level: "warn" },
        ...over,
    };
}

beforeEach(() => {
    mockedHostLogs.mockReset();
});

describe("<HostLogsView>", () => {
    it("renders forwarded lines from the server window with plugin and attrs", async () => {
        mockedHostLogs.mockResolvedValue(
            response({
                entries: [
                    {
                        time: "2026-12-16T10:00:00.123Z",
                        level: "warn",
                        source: "agent",
                        message: "disk almost full",
                        attrs: { mount: "/var" },
                    },
                    {
                        time: "2026-12-16T10:00:01Z",
                        level: "error",
                        source: "plugin",
                        plugin: "com.example.scan",
                        message: "scan failed",
                    },
                ],
            }),
        );
        renderView();
        expect(await screen.findByText(/disk almost full/)).toBeInTheDocument();
        expect(screen.getByText(/mount=\/var/)).toBeInTheDocument();
        expect(screen.getByText(/\[com\.example\.scan\]/)).toBeInTheDocument();
        expect(screen.getByText("2026-12-16 10:00:00")).toBeInTheDocument();
        expect(screen.getByTestId("host-logs-status")).toHaveTextContent(
            "Forwarding Warning and above",
        );
        expect(mockedHostLogs).toHaveBeenCalledWith("p1", "h1", {
            limit: 200,
            plugin: undefined,
            source: undefined,
        });
    });

    it("explains an agent without log forwarding support", async () => {
        mockedHostLogs.mockResolvedValue(
            response({ forwarding: { supported: false, streaming: false, level: "warn" } }),
        );
        renderView();
        expect(await screen.findByTestId("host-logs-status")).toHaveTextContent(
            /does not forward logs/,
        );
        expect(screen.getByText(/No forwarded log lines yet/)).toBeInTheDocument();
    });

    it("says when forwarding is off or the agent is disconnected", async () => {
        mockedHostLogs.mockResolvedValueOnce(
            response({ forwarding: { supported: true, streaming: true, level: "off" } }),
        );
        const { unmount } = renderView();
        expect(await screen.findByTestId("host-logs-status")).toHaveTextContent(/off for this project/);
        unmount();

        mockedHostLogs.mockResolvedValueOnce(
            response({ forwarding: { supported: true, streaming: false, level: "warn" } }),
        );
        renderView();
        expect(await screen.findByTestId("host-logs-status")).toHaveTextContent(/not connected/);
    });

    it("filters by source through the server query", async () => {
        mockedHostLogs.mockResolvedValue(response());
        renderView();
        const select = await screen.findByRole("combobox");
        await pickOption(select, /plugin/i);
        await waitFor(() =>
            expect(mockedHostLogs).toHaveBeenLastCalledWith("p1", "h1", {
                limit: 200,
                plugin: undefined,
                source: "plugin",
            }),
        );
    });

    it("asks only for one plugin's lines and hides the source filter", async () => {
        mockedHostLogs.mockResolvedValue(response());
        renderView({ plugin: "com.example.scan" });
        await screen.findByTestId("host-logs-status");
        expect(screen.queryByRole("combobox")).toBeNull();
        expect(mockedHostLogs).toHaveBeenCalledWith("p1", "h1", {
            limit: 200,
            plugin: "com.example.scan",
            source: undefined,
        });
    });

    it("does not fetch while inactive", () => {
        renderView({ active: false });
        expect(mockedHostLogs).not.toHaveBeenCalled();
    });

    it("shows the error when the request fails", async () => {
        mockedHostLogs.mockRejectedValue(new Error("boom"));
        renderView();
        expect(await screen.findByRole("alert")).toHaveTextContent(/boom/i);
    });
});
