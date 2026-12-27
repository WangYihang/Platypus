// Spec for the upgrade-agent button + confirmation dialog.
// Mounts the component directly so the spec doesn't pay the cost of
// HostView's full surface (sessions list, terminal context,
// auto-open-shell, etc.).

import { describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";

const openTask = vi.hoisted(() => vi.fn());
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => openTask }));

vi.mock("@/lib/api", () => ({
    startBulkAgentUpgrade: vi.fn(),
}));

import { startBulkAgentUpgrade } from "@/lib/api";
import { UpgradeAgentButton } from "./UpgradeAgentButton";
import { BuildVersionValue } from "./pills";
import { confirmWith } from "@/testing/dialogs";

function makeClient(): QueryClient {
    return new QueryClient({
        defaultOptions: {
            queries: { retry: false, refetchOnMount: false, refetchOnWindowFocus: false },
            mutations: { retry: false },
        },
    });
}

function renderInClient(ui: ReactNode) {
    const client = makeClient();
    function Wrapper({ children }: { children: ReactNode }) {
        return (
            <MemoryRouter>
                <QueryClientProvider client={client}>{children}</QueryClientProvider>
            </MemoryRouter>
        );
    }
    return render(<>{ui}</>, { wrapper: Wrapper });
}

// BuildVersionValue moved to pills.tsx in the host-page refactor.
// Keep the rendering specs here so a future refactor can't silently
// break the mismatch indicator — the upgrade button's UX is built
// on top of the same comparison logic.
describe("<BuildVersionValue>", () => {
    it("renders an em-dash when version is unknown", () => {
        renderInClient(<BuildVersionValue version={undefined} latest="1.6.0" />);
        expect(document.body.textContent).toContain("—");
        expect(screen.queryByText(/up to date/i)).toBeNull();
    });

    it("renders an `up to date` pill when version matches latest", () => {
        renderInClient(<BuildVersionValue version="1.6.0" latest="1.6.0" />);
        expect(screen.getByText(/up to date/i)).toBeInTheDocument();
    });

    it.each([
        ["v0.0.2", "0.0.2"],
        ["0.0.2", "v0.0.2"],
        ["v0.0.3", "v0.0.2"],
    ])("does not call %s outdated when the latest is %s", (version, latest) => {
        renderInClient(<BuildVersionValue version={version} latest={latest} />);
        expect(screen.getByText("up to date")).toBeInTheDocument();
        expect(screen.queryByText(/outdated/)).toBeNull();
    });

    it("renders an outdated pill citing latest when versions differ", () => {
        renderInClient(<BuildVersionValue version="1.5.0" latest="1.6.0" />);
        const pill = screen.getByText(/outdated/i);
        expect(pill.textContent).toMatch(/1\.6\.0/);
    });

    it("says that there is no newer agent for the platform", () => {
        renderInClient(<BuildVersionValue version="1.5.0" latest="1.6.0" missingFor="linux/mips" />);
        expect(screen.getByText("no agent 1.6.0 for linux/mips")).toBeInTheDocument();
        expect(screen.queryByText(/outdated/i)).toBeNull();
    });

    it("omits the pill entirely when there's nothing to compare against", () => {
        renderInClient(<BuildVersionValue version="1.5.0" latest={undefined} />);
        expect(screen.queryByText(/outdated/i)).toBeNull();
        expect(screen.queryByText(/up to date/i)).toBeNull();
    });
});

describe("<UpgradeAgentButton>", () => {
    it("does not render when no manifest version is available", () => {
        renderInClient(
            <UpgradeAgentButton
                projectID="p1"
                hostID="h1"
                currentVersion="1.5.0"
                latestVersion={undefined}
            />,
        );
        expect(screen.queryByTestId("host-upgrade-button")).toBeNull();
    });

    it("renders an `Upgrade` button when host build_version trails latest", () => {
        renderInClient(
            <UpgradeAgentButton
                projectID="p1"
                hostID="h1"
                currentVersion="1.5.0"
                latestVersion="1.6.0"
            />,
        );
        const btn = screen.getByTestId("host-upgrade-button");
        expect(btn.textContent).toMatch(/^Upgrade$/i);
        expect(btn).not.toBeDisabled();
    });

    // The agent refuses its own version and older ones; only a development
    // build takes its own again.
    it.each([
        ["v2.0.0-rc.2", "v2.0.0-rc.2", false],
        ["v2.0.0", "v2.0.0-rc.2", false],
        ["v2.0.0-rc.9", "v2.0.0-rc.10", true],
        ["v0.0.0-dev+abc", "v0.0.0-dev+def", true],
        [undefined, "v2.0.0", true],
    ])("an agent of %s with %s on the server: offered %s", (current, latest, shown) => {
        renderInClient(
            <UpgradeAgentButton projectID="p1" hostID="h1" currentVersion={current} latestVersion={latest} />,
        );
        expect(screen.queryByTestId("host-upgrade-button") !== null).toBe(shown);
    });

    it("opens an AlertDialog naming the target version on click", async () => {
        renderInClient(
            <UpgradeAgentButton
                projectID="p1"
                hostID="h1"
                currentVersion="1.5.0"
                latestVersion="1.6.0"
            />,
        );
        fireEvent.click(screen.getByTestId("host-upgrade-button"));
        const dialog = await screen.findByRole("alertdialog");
        expect(dialog.textContent).toMatch(/1\.6\.0/);
        expect(dialog.textContent).toMatch(/Upgrade agent to/i);
    });

    // By its agent id, not its row id: the server looks for a connected agent.
    it("starts a bulk upgrade of this host and opens its task", async () => {
        vi.mocked(startBulkAgentUpgrade).mockResolvedValueOnce({ id: "task-1" });
        renderInClient(
            <UpgradeAgentButton
                projectID="p1"
                hostID="h1"
                agentID="agent-1"
                currentVersion="1.5.0"
                latestVersion="1.6.0"
            />,
        );
        fireEvent.click(screen.getByTestId("host-upgrade-button"));
        await confirmWith("Upgrade");
        await waitFor(() => expect(openTask).toHaveBeenCalledWith({ id: "task-1" }));
        expect(startBulkAgentUpgrade).toHaveBeenCalledWith("p1", {
            agent_ids: ["agent-1"],
            target_version: "1.6.0",
            channel: "stable",
        });
    });
});
