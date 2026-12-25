import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

vi.mock("@/lib/api", () => ({ stopAgent: vi.fn(), removeHost: vi.fn(), joinKeysOfHost: vi.fn(), revokeJoinKey: vi.fn() }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs("admin") };
});

import { type Host, type JoinKey, joinKeysOfHost, removeHost, revokeJoinKey, stopAgent } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { RemoveHostDialog, StopAgentDialog } from "./AgentEnd";
import { cleanupCommand, supervisorCommand } from "./agentEndCommands";

const host = { id: "h1", project_id: "p1", hostname: "web-1", os: "linux" } as Host;
const onDone = vi.fn();
const click = (name: string) => userEvent.click(screen.getByRole("button", { name }));

beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(joinKeysOfHost).mockResolvedValue([]);
});

describe("<StopAgentDialog>", () => {
    const show = () => renderWithQueryClient(<StopAgentDialog host={host} open onOpenChange={vi.fn()} onDone={onDone} />);

    it("shows how to start the agent again", async () => {
        vi.mocked(stopAgent).mockResolvedValue({ start_command: "start it", run_as: "alice" });
        show();
        await click("Stop agent");
        expect(await screen.findByText("start it")).toBeInTheDocument();
        expect(screen.getByText(/as alice/)).toBeInTheDocument();
        expect(onDone).toHaveBeenCalled();
    });

    it("says what would start the agent again", async () => {
        const supervisor = { kind: "systemd", name: "plat.service" };
        vi.mocked(stopAgent).mockRejectedValue(new ApiError(409, JSON.stringify({ code: "conflict", supervisor })));
        show();
        await click("Stop agent");
        expect(await screen.findByText("sudo systemctl disable --now plat.service")).toBeInTheDocument();
        expect(onDone).not.toHaveBeenCalled();
    });
});

describe("<RemoveHostDialog>", () => {
    const remove = async (live = true) => {
        renderWithQueryClient(<RemoveHostDialog host={host} live={live} open onOpenChange={vi.fn()} onDone={onDone} />);
        expect(screen.getByRole("button", { name: "Remove host" })).toBeDisabled();
        await userEvent.type(screen.getByRole("textbox"), "web-1");
        await click("Remove host");
    };

    it("lists what the agent left", async () => {
        const left = [{ path: "/opt/agent", reason: "program" as const }];
        vi.mocked(removeHost).mockResolvedValue({ agent: "removed", left, supervisor: { kind: "container" } });
        await remove();
        expect(await screen.findByText("/opt/agent")).toBeInTheDocument();
        expect(screen.getByText(/Delete the container/)).toBeInTheDocument();
    });

    it("says that the host can join again with its key, and revokes the key first if asked to", async () => {
        const key = { key_id: "plt_one", description: "Web image" } as JoinKey;
        vi.mocked(joinKeysOfHost).mockResolvedValue([key]);
        vi.mocked(removeHost).mockResolvedValue({ agent: "removed", left: [] });
        renderWithQueryClient(<RemoveHostDialog host={host} live open onOpenChange={vi.fn()} onDone={onDone} />);
        expect(await screen.findByText(/Web image/)).toBeInTheDocument();
        await userEvent.click(screen.getByRole("checkbox", { name: /Revoke the key/ }));
        await userEvent.type(screen.getByRole("textbox"), "web-1");
        await click("Remove host");
        expect(revokeJoinKey).toHaveBeenCalledWith("p1", "plt_one");
        expect(vi.mocked(revokeJoinKey).mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(removeHost).mock.invocationCallOrder[0]!);
    });

    it("gives the command for files that are still there", async () => {
        vi.mocked(removeHost).mockResolvedValue({ agent: "offline", left: [] });
        await remove(false);
        expect(await screen.findByText(cleanupCommand("linux"))).toBeInTheDocument();
    });
});

it("puts no name into a command that a shell would read as more", () => {
    expect(supervisorCommand({ kind: "systemd", name: "a.service; reboot" })).toBe("");
    expect(supervisorCommand({ kind: "systemd", name: "--force" })).toBe("");
});
