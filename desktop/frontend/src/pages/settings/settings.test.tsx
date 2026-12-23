import { ApiError } from "@/lib/apiError";
import { describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const refresh = vi.fn();

vi.mock("../../lib/api/projects", async (orig) => ({
    ...(await orig<typeof import("../../lib/api/projects")>()),
    setProjectLogForwardLevel: vi.fn(),
}));

vi.mock("../../lib/api/hosts", async (orig) => ({
    ...(await orig<typeof import("../../lib/api/hosts")>()),
    getInventoryPolicy: vi.fn(),
    setInventoryPolicy: vi.fn(),
}));

const as = vi.hoisted(() => ({ role: "admin", signs: false }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listProjectMembers: vi.fn(async () => [{ user_id: "u2", username: "vera", role: "viewer" }]),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("../../layout/ProjectShell", () => {
    return {
        useCurrentProject: () => ({
            id: "p1",
            slug: "test-project",
            name: "Test Project",
            log_forward_level: "warn",
            signs_server_certificate: as.signs,
        }),
        useShell: () => ({
            projects: [],
            project: { id: "p1", slug: "test-project", name: "Test Project" },
            refresh,
            loading: false,
        }),
    };
});

import { setProjectLogForwardLevel } from "../../lib/api/projects";
import { type InventoryPolicy, getInventoryPolicy, setInventoryPolicy } from "../../lib/api/hosts";
import { toast } from "sonner";
import CollectionSettings from "./CollectionSettings";
import GeneralSettings from "./GeneralSettings";
import { pickOption } from "@/testing/dialogs";

const basePolicy = {
    project_id: "p1",
    mode: "full" as const,
    redact_patterns: [],
    inherited: true,
    default_redact_patterns: ["*TOKEN*"],
    collect: { environment: true, command_history: true },
    collect_env: true,
    collect_history: true,
};

function renderInRouter(ui: React.ReactElement, policy: InventoryPolicy = basePolicy) {
    vi.mocked(getInventoryPolicy).mockResolvedValue(policy);
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>{ui}</MemoryRouter>
        </QueryClientProvider>,
    );
}

describe("project settings", () => {
    it("shows who the project is, and its deletion to who may delete it", () => {
        renderInRouter(<GeneralSettings />);
        expect(screen.getByText("test-project")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /delete project/i })).toBeEnabled();
        cleanup();

        as.role = "viewer";
        renderInRouter(<GeneralSettings />);
        expect(screen.getByText("test-project")).toBeInTheDocument();
        expect(screen.queryByText(/danger zone/i)).not.toBeInTheDocument();
        as.role = "admin";
    });

    it("says why the project whose CA the server uses cannot be deleted", () => {
        as.signs = true;
        renderInRouter(<GeneralSettings />);
        expect(screen.getByRole("button", { name: /delete project/i })).toBeDisabled();
        expect(screen.getByText(/signs the certificate of this server/)).toBeInTheDocument();
        as.signs = false;
    });

    it("sets the project's log forwarding level and explains what is forwarded", async () => {
        vi.mocked(setProjectLogForwardLevel).mockResolvedValue({} as never);
        renderInRouter(<CollectionSettings />);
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
        renderInRouter(<CollectionSettings />);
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
        renderInRouter(<CollectionSettings />);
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
        renderInRouter(<CollectionSettings />);
        const toggle = () =>
            screen.getByRole("checkbox", { name: "Command history" });
        await waitFor(() => expect(toggle()).not.toBeDisabled());
        expect(toggle()).not.toBeChecked();
        expect(screen.getByRole("checkbox", { name: "Environment" })).toBeChecked();
    });

    it("offers every kind the server knows, and sends no other", async () => {
        vi.mocked(setInventoryPolicy).mockResolvedValue(basePolicy);
        const collect = { environment: true, command_history: true, ssh_audit: false, auth_events: true, autostart: true, containers: true, credential_files: true, network_security: true, package_audit: true, hardware: true, developer_tools: true, git_repositories: true, file_integrity: true };
        renderInRouter(<CollectionSettings />, { ...basePolicy, collect });
        const ssh = () => screen.getByRole("checkbox", { name: /SSH/ });
        await waitFor(() => expect(ssh()).not.toBeDisabled());
        expect(ssh()).not.toBeChecked();
        fireEvent.click(ssh());
        fireEvent.click(screen.getByRole("checkbox", { name: "Logins" }));
        fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
        await waitFor(() =>
            expect(setInventoryPolicy).toHaveBeenCalledWith(
                "p1",
                expect.objectContaining({ collect: { ...collect, ssh_audit: true, auth_events: false } }),
            ),
        );
    });

    it("shows neighbours as off, unless they were switched on", async () => {
        const collect = { environment: true, file_integrity: true, neighbours: false };
        renderInRouter(<CollectionSettings />, { ...basePolicy, collect });
        const box = await screen.findByRole("checkbox", { name: /^Neighbours/ });
        expect(box).not.toBeChecked();
        expect(screen.getByRole("checkbox", { name: "File integrity" })).toBeChecked();
        expect(screen.getByText(/also those of other people/)).toBeInTheDocument();
    });

    it("names the missing permission when saving is refused", async () => {
        vi.mocked(setInventoryPolicy).mockRejectedValue(
            new ApiError(403, '{"error":"insufficient project role","permission":"inventory:policy"}'),
        );
        renderInRouter(<CollectionSettings />);
        const save = () => screen.getByRole("button", { name: /^save$/i });
        await waitFor(() => expect(save()).not.toBeDisabled());
        fireEvent.click(save());
        await waitFor(() =>
            expect(toast.error).toHaveBeenCalledWith(expect.stringContaining("lacks the inventory:policy permission")),
        );
    });
});
