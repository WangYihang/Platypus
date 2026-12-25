import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

const issueCLICode = vi.fn();
const listMyPermissions = vi.fn();
vi.mock("@/lib/api", () => ({
    getAccess: () =>
        Promise.resolve({
            permissions: ["hosts:read", "hosts:exec", "files:read", "admin:users"].map((slug) => ({ slug, description: `About ${slug}`, held: false })),
        }),
    getMCPInfo: () => Promise.resolve({ url: "https://platypus.example.com/", permissions: [], presets: [] }),
    listMyPermissions: () => listMyPermissions(),
    issueCLICode: (req: unknown) => issueCLICode(req),
}));

import CommandLineTab from "./CommandLineTab";

const open = async (address = "/account/cli") => {
    render(
        <MemoryRouter initialEntries={[address]}>
            <CommandLineTab />
        </MemoryRouter>,
    );
    await screen.findByText(`platypus-cli login ${window.location.origin}`);
};
const getCode = () => fireEvent.click(screen.getByRole("button", { name: /Get a (new )?code/ }));

beforeEach(() => {
    vi.clearAllMocks();
    listMyPermissions.mockResolvedValue(["hosts:read", "hosts:exec", "admin:users"]);
    issueCLICode.mockResolvedValue({ code: "CODE1", expires_at: "2026-12-24T00:01:00Z" });
});
afterEach(() => vi.useRealTimers());

it("offers what the commands need and the user has, and nothing else", async () => {
    await open("/account/cli?name=platypus-cli+on+laptop&scopes=admin:users");
    expect(screen.getAllByRole("checkbox")).toHaveLength(2);
    expect(screen.queryByText("admin:users")).not.toBeInTheDocument();
    expect(screen.getByText(/Paste this code only into a terminal/)).toBeInTheDocument();
    getCode();
    expect(await screen.findByText(`${window.location.host}/CODE1`)).toBeInTheDocument();
    expect(issueCLICode).toHaveBeenCalledWith({
        name: "platypus-cli on laptop",
        scopes: ["hosts:read", "hosts:exec"],
        ttl_seconds: 90 * 24 * 60 * 60,
    });
});

it("drops the code when the choice changes", async () => {
    await open();
    getCode();
    await screen.findByText(`${window.location.host}/CODE1`);
    fireEvent.click(screen.getByRole("checkbox", { name: /hosts:exec/ }));
    expect(screen.queryByText(`${window.location.host}/CODE1`)).not.toBeInTheDocument();
    getCode();
    await waitFor(() => expect(issueCLICode).toHaveBeenLastCalledWith(expect.objectContaining({ scopes: ["hosts:read"] })));
});

it("hides the code after a minute", async () => {
    await open();
    vi.useFakeTimers();
    getCode();
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(screen.getByText(`${window.location.host}/CODE1`)).toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(61_000));
    expect(screen.queryByText(`${window.location.host}/CODE1`)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Get a new code" })).toBeInTheDocument();
});

it("says so when the role allows nothing, and shows a refusal", async () => {
    issueCLICode.mockRejectedValue(new Error("not now"));
    await open();
    getCode();
    expect(await screen.findByText(/not now/i)).toBeInTheDocument();
    listMyPermissions.mockResolvedValue([]);
    await open();
    expect(await screen.findByText(/Your role allows nothing/)).toBeInTheDocument();
});
