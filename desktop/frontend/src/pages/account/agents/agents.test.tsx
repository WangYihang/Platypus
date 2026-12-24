import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AccountPAT, MCPInfo, MCPPermission } from "@/lib/api";
import { nth } from "@/lib/list";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

const getMCPInfo = vi.fn();
const listAccountPATs = vi.fn();
const getAccountPAT = vi.fn();
const issueAccountPAT = vi.fn();
const revokeAccountPAT = vi.fn();
vi.mock("@/lib/api", () => ({
    getMCPInfo: () => getMCPInfo(),
    listAccountPATs: (all: boolean) => listAccountPATs(all),
    getAccountPAT: (id: string) => getAccountPAT(id),
    issueAccountPAT: (req: unknown) => issueAccountPAT(req),
    revokeAccountPAT: (id: string) => revokeAccountPAT(id),
}));
vi.mock("@/layout/ProjectShell", () => ({
    useShell: () => ({ projects: [{ id: "p1", slug: "prod", name: "Production" }] }),
}));

import AIAgentsTab from "./AIAgentsTab";
import { presetChoices } from "./access";
import { CLIENTS, addressProblem, hostedProblem, trustCommand } from "./clients";
import ConnectAgentPage from "./ConnectAgentPage";

const perm = (slug: string, setting?: string, on = !setting): MCPPermission => ({
    slug,
    resource: nth(slug.split(":"), 0),
    description: `About ${slug}`,
    held: true,
    setting,
    on,
});
const READ = ["hosts:read", "files:read"];
const info: MCPInfo = {
    enabled: true,
    url: "https://platypus.example.com",
    settings: { exec: true, actions: false, secret_values: false },
    permissions: [
        ...READ.map((s) => perm(s)),
        perm("hosts:exec", "--mcp-allow-exec", true),
        perm("inventory:refresh", "--mcp-allow-actions"),
    ],
    presets: [
        { id: "look", scopes: ["hosts:read"] },
        { id: "read", scopes: READ },
        { id: "run", scopes: [...READ, "hosts:exec"] },
    ],
};
const TOKEN = "pat_abc.SECRETSECRET";
const pat = (over: Partial<AccountPAT>): AccountPAT => ({
    token_id: "pat_abc",
    name: "laptop",
    scopes: ["hosts:read"],
    scopes_enforced: true,
    all_projects: true,
    created_at: "2026-12-01T00:00:00Z",
    expires_at: "2099-01-01T00:00:00Z",
    revoked: false,
    ...over,
});

beforeEach(() => {
    vi.clearAllMocks();
    getMCPInfo.mockResolvedValue(info);
    listAccountPATs.mockResolvedValue([]);
    getAccountPAT.mockResolvedValue(pat({ mcp_client: "" }));
    issueAccountPAT.mockResolvedValue({
        token_id: "pat_abc",
        token: TOKEN,
        name: "Claude Code",
        scopes: ["hosts:read"],
        created_at: "2026-12-22T00:00:00Z",
        expires_at: "2027-03-22T00:00:00Z",
    });
});

const page = (ui: React.ReactElement) => render(<MemoryRouter>{ui}</MemoryRouter>);

describe("presetChoices", () => {
    it("leaves out what the role does not include, and blocks a preset that adds nothing", () => {
        const viewer = { ...info, permissions: info.permissions.map((p) => ({ ...p, held: p.slug === "hosts:read" })) };
        const [look, read, run] = presetChoices(viewer);
        expect(look).toMatchObject({ scopes: ["hosts:read"], blocked: undefined });
        expect(read?.blocked).toMatch(/role/);
        expect(run?.blocked).toMatch(/role/);
    });

    it("blocks commands when the server does not offer them", () => {
        const off = { ...info, permissions: info.permissions.map((p) => (p.setting ? { ...p, on: false } : p)) };
        expect(presetChoices(off)[2]?.blocked).toContain("--mcp-allow-exec");
    });
});

describe("clients", () => {
    const code = (id: string, shell: "posix" | "fish" | "powershell") =>
        CLIENTS.find((c) => c.id === id)!
            .steps({ url: "https://x/api/v1/mcp", token: TOKEN, shell, ownCertificate: false })
            .map((s) => ({ file: s.file, code: s.code ?? "" }));

    it("never puts the token into a command, only into a file", () => {
        for (const c of CLIENTS) {
            for (const shell of ["posix", "fish", "powershell"] as const) {
                for (const s of code(c.id, shell)) if (!s.file) expect(s.code).not.toContain(TOKEN);
            }
        }
    });

    it("closes a file with the token to others", () => {
        expect(code("cursor", "posix")[1]?.code).toBe("chmod 600 ~/.cursor/mcp.json");
        expect(code("vscode", "fish")[1]?.code).toBe("chmod 600 ~/.copilot/mcp-config.json");
        expect(JSON.parse(nth(code("vscode", "posix"), 0).code).mcpServers.platypus.headers.Authorization).toBe(
            `Bearer ${TOKEN}`,
        );
    });

    it("never turns off the certificate check", () => {
        const all = CLIENTS.flatMap((c) => code(c.id, "posix")).map((s) => s.code);
        expect([...all, trustCommand("X", "posix")].join("\n")).not.toMatch(/insecure|REJECT_UNAUTHORIZED|skip/i);
    });

    it("warns about addresses that do not work or are not encrypted", () => {
        expect(addressProblem("https://localhost:9443")).toMatch(/only on the computer/);
        expect(addressProblem("http://10.0.0.5")).toMatch(/not encrypted/);
        expect(addressProblem("https://platypus.example.com")).toBeUndefined();
        expect(hostedProblem("https://platypus.example.com:9443", false)).toBeDefined();
        expect(hostedProblem("https://platypus.example.com", true)).toBeDefined();
        expect(hostedProblem("https://platypus.example.com", false)).toBeUndefined();
    });
});

describe("<ConnectAgentPage>", () => {
    it("connects with the default access, and says when the client is there", async () => {
        const user = userEvent.setup();
        page(<ConnectAgentPage />);
        expect(await screen.findByRole("radio", { name: /look at hosts/i })).toBeChecked();
        expect(screen.getByText(/process command lines can hold secrets/i)).toBeInTheDocument();
        expect(screen.getByRole("radio", { name: /claude app/i })).toHaveTextContent(/anthropic keeps the token/i);
        await user.click(screen.getByRole("button", { name: /create the configuration/i }));
        expect(issueAccountPAT).toHaveBeenCalledWith({
            name: "Claude Code",
            scopes: ["hosts:read"],
            ttl_seconds: 90 * 24 * 60 * 60,
            mcp: true,
        });
        expect(await screen.findByText(TOKEN)).toBeInTheDocument();
        expect(screen.getByText(/waiting for the first connection/i)).toBeInTheDocument();
        expect(screen.getByText(/claude mcp add/)).toHaveTextContent("https://platypus.example.com/api/v1/mcp");
        getAccountPAT.mockResolvedValue(pat({ mcp_client: "claude-code/2.1.355" }));
        await waitFor(() => expect(screen.getByText("Connected")).toBeInTheDocument(), { timeout: 5000 });
        const asked = getAccountPAT.mock.calls.length;
        await new Promise((r) => setTimeout(r, 3500));
        expect(getAccountPAT.mock.calls.length).toBe(asked);
        // The secret is on the page and nowhere else.
        expect(JSON.stringify([localStorage, sessionStorage])).not.toContain(TOKEN);
    }, 15_000);

    it("moves between the choices with the arrow keys", async () => {
        const user = userEvent.setup();
        page(<ConnectAgentPage />);
        const group = within(await screen.findByRole("radiogroup", { name: "What it may do" }));
        await user.click(group.getByRole("radio", { name: /look at hosts/i }));
        await user.keyboard("{ArrowDown>}{/ArrowDown}");
        expect(group.getByRole("radio", { name: /^read everything(?! and)/i })).toBeChecked();
    });

    it("chooses single permissions, in the server's words, and says why one is not there", async () => {
        const user = userEvent.setup();
        page(<ConnectAgentPage />);
        await user.click(await screen.findByRole("radio", { name: /choose each permission/i }));
        expect(screen.getByRole("checkbox", { name: /inventory:refresh/ })).toBeDisabled();
        expect(screen.getByText(/off on this server \(--mcp-allow-actions\)/i)).toBeInTheDocument();
        await user.click(screen.getByRole("checkbox", { name: /About files:read/ }));
        await user.click(screen.getByRole("checkbox", { name: /About hosts:read/ }));
        await user.click(screen.getByRole("button", { name: /create the configuration/i }));
        expect(issueAccountPAT.mock.calls[0]?.[0].scopes).toEqual(["files:read"]);
    });

    it("says that MCP is off", async () => {
        getMCPInfo.mockResolvedValue({ ...info, enabled: false });
        page(<ConnectAgentPage />);
        expect(await screen.findByText(/cannot connect to this server/i)).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: /create/i })).not.toBeInTheDocument();
    });
});

describe("<AIAgentsTab>", () => {
    it("lists only the tokens of AI agents, with a link to what each did", async () => {
        listAccountPATs.mockResolvedValue([
            pat({ token_id: "pat_1", name: "laptop", mcp_client: "claude-code/2.1.355" }),
            pat({ token_id: "pat_2", name: "new one", mcp_client: "" }),
            pat({ token_id: "pat_3", name: "ci-runner" }),
        ]);
        page(<AIAgentsTab />);
        expect(await screen.findByText("claude-code 2.1.355")).toBeInTheDocument();
        expect(screen.getByText("Not connected yet")).toBeInTheDocument();
        expect(screen.queryByText("ci-runner")).not.toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Activity of laptop" }).getAttribute("href")).toMatch(
            /activity\/events\?token=pat_1&scope=all$/,
        );
    });

    it("revokes after asking", async () => {
        const user = userEvent.setup();
        listAccountPATs.mockResolvedValue([pat({ mcp_client: "codex/1" })]);
        page(<AIAgentsTab />);
        await user.click(await screen.findByRole("button", { name: "Revoke laptop" }));
        await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Revoke" }));
        expect(revokeAccountPAT).toHaveBeenCalledWith("pat_abc");
    });
});
