import { ApiError } from "@/lib/apiError";
import { StrictMode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider, focusManager } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }),
}));

vi.mock("../lib/api", async (orig) => ({
    ...(await orig<typeof import("../lib/api")>()),
    searchProjectEnvironment: vi.fn(),
    searchProjectCommandHistory: vi.fn(),
    searchProjectSSHKeys: vi.fn(),
    searchProjectAuthEvents: vi.fn(),
}));

import {
    type AuthEventMatch,
    type EnvMatch,
    type HistoryMatch,
    type SSHKeyMatch,
    envSearchParams,
    historySearchParams,
    searchProjectAuthEvents,
    searchProjectCommandHistory,
    searchProjectEnvironment,
    searchProjectSSHKeys,
} from "../lib/api";
import InventorySearchPage from "./InventorySearchPage";
import { dayToUnix } from "@/lib/time";

const envSearch = vi.mocked(searchProjectEnvironment);
const historySearch = vi.mocked(searchProjectCommandHistory);
const keySearch = vi.mocked(searchProjectSSHKeys);
const loginSearch = vi.mocked(searchProjectAuthEvents);

const search = () => fireEvent.click(screen.getByRole("button", { name: "Search" }));
const type = (label: string, value: string) =>
    fireEvent.change(screen.getByLabelText(label), { target: { value } });

const command = (id: number, text: string): HistoryMatch => ({
    id: String(id),
    project_id: "p1",
    host_id: "h1",
    hostname: "alpha",
    username: "root",
    shell: "bash",
    source_path: "/root/.bash_history",
    entry_index: id,
    command: text,
    occurred_at_unix: 1,
    first_seen_at_unix: 1,
    last_seen_at_unix: 1,
});

function renderAt(url: string) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <StrictMode>
            <QueryClientProvider client={client}>
                <MemoryRouter initialEntries={[url]}>
                    <InventorySearchPage />
                </MemoryRouter>
            </QueryClientProvider>
        </StrictMode>,
    );
}

describe("<InventorySearchPage>", () => {
    beforeEach(() => {
        [envSearch, historySearch, keySearch, loginSearch].forEach((m) => m.mockReset());
    });

    it("opens on the first page with one request, however often it is looked at", async () => {
        envSearch.mockResolvedValue({ items: [], hosts_scanned: 0, limit: 200, truncated: false, redaction: "none" });
        keySearch.mockResolvedValue({ items: [], redaction: "none" });
        renderAt("/");
        expect(await screen.findByText("No variable collected yet")).toBeInTheDocument();
        focusManager.setFocused(false);
        focusManager.setFocused(true);
        fireEvent.mouseDown(screen.getByRole("tab", { name: "SSH keys" }));
        expect(await screen.findByText("No SSH key collected yet")).toBeInTheDocument();
        fireEvent.mouseDown(screen.getByRole("tab", { name: "Environment" }));
        expect(await screen.findByText("No variable collected yet")).toBeInTheDocument();
        focusManager.setFocused(undefined);
        expect(envSearch).toHaveBeenCalledTimes(1);
        expect(keySearch).toHaveBeenCalledTimes(1);
        // Asked again, it is another search.
        search();
        await waitFor(() => expect(envSearch).toHaveBeenCalledTimes(2));
    });

    it("applies a choice at once, without the text not submitted yet", async () => {
        keySearch.mockResolvedValue({ items: [], redaction: "none" });
        renderAt("/?kind=ssh-keys");
        await screen.findByText("No SSH key collected yet");
        type("Fingerprint, or part of the comment", "half a sec");
        fireEvent.click(screen.getByRole("combobox", { name: "Kind" }));
        fireEvent.click(await screen.findByRole("option", { name: "Host keys" }));
        expect(await screen.findByText("No SSH key matches")).toBeInTheDocument();
        expect(keySearch).toHaveBeenCalledTimes(2);
        expect(keySearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ comment: "", kind: "host" }));
        search();
        await waitFor(() => expect(keySearch).toHaveBeenCalledTimes(3));
        expect(keySearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ comment: "half a sec", kind: "host" }));
    });

    it("searches environment variables on submit only and links to the host's view", async () => {
        const match = { source: "process", process: "app", name: "API_TOKEN", value: "[redacted]", collected_at_unix: 1 } as const;
        const items: EnvMatch[] = [
            { ...match, host_id: "h1", hostname: "alpha", pid: 7 },
            { ...match, host_id: "h2", hostname: "beta", pid: 9 },
        ];
        envSearch.mockResolvedValue({ items, next_cursor: "2", hosts_scanned: 2, limit: 200, truncated: false, redaction: "all" });
        renderAt("/");
        await screen.findByText("alpha");
        type("Variable name", "token");
        expect(envSearch).toHaveBeenCalledTimes(1);
        search();
        await waitFor(() => expect(envSearch).toHaveBeenCalledTimes(2));
        expect(envSearch).toHaveBeenCalledWith("p1", expect.objectContaining({ name: "token" }));
        expect(screen.getByRole("link", { name: "beta" })).toHaveAttribute("href", "/projects/prod/hosts/h2/environment");
        expect(screen.getByText(/lacks inventory:secrets/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Export CSV" })).toBeEnabled();
        // More are there, so the count does not pass for all of them.
        expect(await screen.findByText("2+ variables")).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Load more" }));
        await waitFor(() => expect(envSearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ cursor: "2" })));
    });

    it("explains a missing permission on the history tab", async () => {
        historySearch.mockRejectedValue(new ApiError(403, '{"error":"forbidden","permission":"inventory:history"}'));
        renderAt("/?kind=history");
        expect(await screen.findByText(/lacks the inventory:history permission/)).toBeInTheDocument();
        expect(screen.getByText("You cannot see commands")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Export CSV" })).toBeNull();
    });

    it("counts commands of archived hosts over the pages loaded", async () => {
        historySearch.mockImplementation(async (_pid, _opts, cursor) =>
            cursor
                ? { items: [command(2, "secret b")], offset: 200, total: 3, withheld: 1, redaction: "policy" }
                : { items: [command(1, "secret a")], next_cursor: "200", offset: 0, total: 2, withheld: 2, redaction: "policy" },
        );
        renderAt("/?kind=history");
        type("Command contains", "secret");
        search();
        expect(await screen.findByText(/2 more commands are hidden/)).toBeInTheDocument();
        expect(screen.getByText("2 commands")).toBeInTheDocument();
        await waitFor(() =>
            expect(historySearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ q: "secret", limit: 200 }), undefined),
        );
        expect(await screen.findByText(/2 more commands are hidden/)).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Load more" }));
        expect(await screen.findByText(/3 more commands are hidden/)).toBeInTheDocument();
        expect(screen.getByText("1 command")).toBeInTheDocument();
    });

    it("searches SSH keys by fingerprint, or else by comment", async () => {
        const fingerprint = `SHA256:${"a".repeat(43)}`;
        const key: SSHKeyMatch = {
            host_id: "h1",
            hostname: "alpha",
            kind: "authorized",
            user: "deploy",
            path: "/home/deploy/.ssh/authorized_keys",
            line: 1,
            key_type: "ssh-ed25519",
            fingerprint,
            options: [{ name: "command", value: "[redacted]", known: true }],
        };
        keySearch.mockResolvedValue({ items: [key, { ...key, kind: "host", user: undefined, line: undefined }], redaction: "all" });
        renderAt("/?kind=ssh-keys");
        type("Fingerprint, or part of the comment", fingerprint);
        search();
        expect(await screen.findByText("deploy")).toBeInTheDocument();
        await waitFor(() => expect(keySearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ fingerprint })));
        expect(screen.getByText("The host itself")).toBeInTheDocument();
        // The masked command and, without inventory:history, the last login;
        // a host key never logs in.
        expect(screen.getByText("Does not log in")).toBeInTheDocument();
        expect(screen.getAllByText("Hidden").length).toBe(3);

        type("Fingerprint, or part of the comment", "alice@laptop");
        search();
        await waitFor(() =>
            expect(keySearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ comment: "alice@laptop" })),
        );
    });

    it("searches logins, with hidden names said to be hidden", async () => {
        const event: AuthEventMatch = {
            id: "e1",
            host_id: "h1",
            hostname: "alpha",
            ts_us: 1_700_000_000_000_000,
            kind: "login_failed",
            success: false,
            user: "[redacted]",
            user_hidden: true,
            remote_ip: "203.0.113.9",
            sources: ["btmp"],
        };
        loginSearch.mockResolvedValue({ items: [event], redaction: "none", names_hidden: true });
        renderAt("/?kind=logins");
        type("Address or host", " 203.0.113.9 ");
        search();
        expect(await screen.findByText("203.0.113.9")).toBeInTheDocument();
        await waitFor(() =>
            expect(loginSearch).toHaveBeenLastCalledWith("p1", expect.objectContaining({ remote: "203.0.113.9" }), undefined),
        );
        expect(screen.getByText("Hidden")).toBeInTheDocument();
        expect(screen.getByText(/lacks inventory:secrets/)).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "alpha" })).toHaveAttribute("href", "/projects/prod/hosts/h1/logins");
    });
});

describe("inventory search helpers", () => {
    it("builds query strings without empty filters", () => {
        expect(envSearchParams({ name: " PATH ", exact: true, hosts: ["a", "b"], source: "" }).toString()).toBe(
            "name=PATH&exact=true&host=a&host=b",
        );
        expect(historySearchParams({ q: "curl", since: 10, offset: 0 }).toString()).toBe("q=curl&since=10");
    });

    it("converts date inputs to UTC day bounds", () => {
        expect(dayToUnix("2024-01-02", false)).toBe(1704153600);
        expect(dayToUnix("2024-01-02", true)).toBe(1704239999);
        expect(dayToUnix("", false)).toBeUndefined();
    });
});
