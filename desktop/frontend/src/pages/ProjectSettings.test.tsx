import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

// ProjectSettings used to host four tabs — Identity (project-scoped) and
// three browser-local tabs (Display / Terminal / Behaviour). The
// browser-local trio actually has nothing to do with the active project
// (they live in localStorage and don't reset on project switch), so they
// moved to /preferences. ProjectSettings is now a single-purpose
// project-scoped surface: project identity + danger zone, no browser
// preferences leaking in.

const refresh = vi.fn();

vi.mock("../lib/api/projects", async (orig) => ({
    ...(await orig<typeof import("../lib/api/projects")>()),
    setProjectLogForwardLevel: vi.fn(),
}));

vi.mock("../lib/api/hosts", async (orig) => ({
    ...(await orig<typeof import("../lib/api/hosts")>()),
    getInventoryPolicy: vi.fn(),
    setInventoryPolicy: vi.fn(),
}));

// Settings are for admins.
vi.mock("@/lib/auth", async (orig) => ({
    ...(await orig<typeof import("@/lib/auth")>()),
    getSessionUser: vi.fn(() => ({ id: "u1", username: "ada", role: "admin" })),
}));

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listProjectMembers: vi.fn(async () => [{ user_id: "u2", username: "vera", role: "viewer" }]),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("../layout/ProjectShell", () => {
    return {
        useCurrentProject: () => ({
            id: "p1",
            slug: "test-project",
            name: "Test Project",
            log_forward_level: "warn",
        }),
        useShell: () => ({
            projects: [],
            project: { id: "p1", slug: "test-project", name: "Test Project" },
            refresh,
            loading: false,
        }),
    };
});

import { setProjectLogForwardLevel } from "../lib/api/projects";
import { getInventoryPolicy, setInventoryPolicy } from "../lib/api/hosts";
import { toast } from "sonner";
import ProjectSettings from "./ProjectSettings";
import { getSessionUser } from "@/lib/auth";
import { pickOption } from "@/testing/dialogs";

const basePolicy = {
    project_id: "p1",
    mode: "full" as const,
    redact_patterns: [],
    inherited: true,
    default_redact_patterns: ["*TOKEN*"],
};

function renderInRouter(ui: React.ReactElement) {
    vi.mocked(getInventoryPolicy).mockResolvedValue(basePolicy);
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>{ui}</MemoryRouter>
        </QueryClientProvider>,
    );
}

describe("<ProjectSettings>", () => {
    it("tells a viewer which role is needed instead of showing the editors", async () => {
        vi.mocked(getSessionUser).mockReturnValue({ id: "u2", username: "vera", role: "viewer" });
        renderInRouter(<ProjectSettings />);
        expect(await screen.findByText(/admin role/i)).toBeInTheDocument();
        expect(screen.queryByText(/danger zone/i)).not.toBeInTheDocument();
        vi.mocked(getSessionUser).mockReturnValue({ id: "u1", username: "ada", role: "admin" });
    });

    it("renders the Identity card with project metadata", () => {
        renderInRouter(<ProjectSettings />);
        expect(screen.getByText(/identity/i)).toBeInTheDocument();
        // The slug appears twice: once in the page subtitle
        // ("Project · test-project") and once in the Identity card's
        // Mono. Just assert at least one match.
        expect(screen.getAllByText(/test-project/i).length).toBeGreaterThan(0);
    });

    it("renders the Danger zone with a Delete project button", () => {
        renderInRouter(<ProjectSettings />);
        expect(screen.getByText(/danger zone/i)).toBeInTheDocument();
        expect(
            screen.getByRole("button", { name: /delete project/i }),
        ).toBeInTheDocument();
    });

    it("does NOT render Display, Terminal, or Behaviour tabs (those moved to /preferences)", () => {
        renderInRouter(<ProjectSettings />);
        // After Batch 0, browser-local prefs no longer live here. A
        // regression that brings them back would re-introduce the
        // scope confusion the user explicitly called out.
        expect(screen.queryByRole("tab", { name: /display/i })).toBeNull();
        expect(screen.queryByRole("tab", { name: /^terminal$/i })).toBeNull();
        expect(screen.queryByRole("tab", { name: /behaviour/i })).toBeNull();
    });

    it("sets the project's log forwarding level and explains what is forwarded", async () => {
        vi.mocked(setProjectLogForwardLevel).mockResolvedValue({} as never);
        renderInRouter(<ProjectSettings />);
        expect(screen.getByText("Log forwarding")).toBeInTheDocument();
        expect(screen.getByText(/encrypted agent link/)).toBeInTheDocument();
        const select = screen.getByRole("combobox", { name: /forward agent/i });
        expect(select).toHaveTextContent(/warn/i);
        await pickOption(select, /info/i);
        await waitFor(() =>
            expect(setProjectLogForwardLevel).toHaveBeenCalledWith("p1", "info"),
        );
        await waitFor(() => expect(refresh).toHaveBeenCalled());
        expect(select).toHaveTextContent(/info/i);
    });

    it("saves a masked inventory policy with custom patterns", async () => {
        vi.mocked(setInventoryPolicy).mockResolvedValue({
            ...basePolicy,
            mode: "masked",
            redact_patterns: ["DB_*"],
            inherited: false,
        });
        renderInRouter(<ProjectSettings />);
        const modeSelect = () => screen.getByRole("combobox", { name: /inventory policy mode/i });
        await waitFor(() => expect(modeSelect()).not.toBeDisabled());
        await pickOption(modeSelect(), /mask/i);
        const patterns = screen.getByRole("textbox", { name: /redact patterns/i });
        fireEvent.change(patterns, { target: { value: "DB_*\n\n" } });
        fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
        await waitFor(() =>
            expect(setInventoryPolicy).toHaveBeenCalledWith("p1", {
                mode: "masked",
                redact_patterns: ["DB_*"],
                collect: { environment: true, command_history: true },
                collect_env: true,
                collect_history: true,
            }),
        );
        expect(toast.success).toHaveBeenCalledWith("Inventory policy saved");
    });

    it("turns off automatic command history collection", async () => {
        vi.mocked(setInventoryPolicy).mockResolvedValue({ ...basePolicy, collect_history: false });
        renderInRouter(<ProjectSettings />);
        const toggle = () =>
            screen.getByRole("checkbox", { name: "Command history" });
        await waitFor(() => expect(toggle()).not.toBeDisabled());
        expect(toggle()).toBeChecked();
        fireEvent.click(toggle());
        fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
        await waitFor(() =>
            expect(setInventoryPolicy).toHaveBeenCalledWith("p1", {
                mode: "full",
                redact_patterns: [],
                collect: { environment: true, command_history: false },
                collect_env: true,
                collect_history: false,
            }),
        );
    });

    it("reads the per-kind collection switches", async () => {
        vi.mocked(getInventoryPolicy).mockResolvedValueOnce({
            ...basePolicy,
            collect: { environment: true, command_history: false },
        });
        renderInRouter(<ProjectSettings />);
        const toggle = () =>
            screen.getByRole("checkbox", { name: "Command history" });
        await waitFor(() => expect(toggle()).not.toBeDisabled());
        expect(toggle()).not.toBeChecked();
        expect(screen.getByRole("checkbox", { name: "Environment" })).toBeChecked();
    });

    it("names the missing permission when saving is refused", async () => {
        vi.mocked(setInventoryPolicy).mockRejectedValue(
            new Error('403: {"error":"insufficient project role","permission":"inventory:policy"}'),
        );
        renderInRouter(<ProjectSettings />);
        const save = () => screen.getByRole("button", { name: /^save$/i });
        await waitFor(() => expect(save()).not.toBeDisabled());
        fireEvent.click(save());
        await waitFor(() =>
            expect(toast.error).toHaveBeenCalledWith(expect.stringContaining("lacks the inventory:policy permission")),
        );
    });
});
