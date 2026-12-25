import { beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

const openTask = vi.hoisted(() => vi.fn());
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => openTask }));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listMatchingHosts: vi.fn(),
    removeSSHKeys: vi.fn(),
    searchProjectSSHKeys: vi.fn(),
}));

import { type BulkTask, type Host, type SSHKeyMatch, type SSHKeySearchPage, listMatchingHosts, removeSSHKeys, searchProjectSSHKeys } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import RemoveKeysDialog from "./RemoveKeysDialog";

const FP = "SHA256:dWKmZXx5DJBFBIxeiK1/BrW2E4wfewN5EqOvoJDb0X0";
const host = (id: string, over: Partial<Host> = {}) =>
    ({ id, agent_id: `a-${id}`, hostname: id, os: "linux", approval_status: "approved", ...over }) as Host;
const place = (host_id: string, user: string) =>
    ({ host_id, hostname: host_id, user, path: `/home/${user}/.ssh/authorized_keys`, line: 1, fingerprint: FP, kind: "authorized", key_type: "ssh-ed25519", comment: "alice@laptop" }) as SSHKeyMatch;
const task = { id: "t1" } as BulkTask;

beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(removeSSHKeys).mockResolvedValue(task);
    vi.mocked(searchProjectSSHKeys).mockImplementation((_, { cursor }) =>
        Promise.resolve({ items: cursor ? [place("db", "bo")] : [place("web", "ada")], next_cursor: cursor ? undefined : "2" } as SSHKeySearchPage),
    );
    vi.mocked(listMatchingHosts).mockResolvedValue([
        host("web"), host("db"), host("new"), host("pc", { os: "windows" }), host("pending", { approval_status: "pending" }), host("none", { agent_id: "" }),
    ]);
});

const render = () => {
    const onClose = vi.fn();
    renderWithQueryClient(
        <MemoryRouter>
            <RemoveKeysDialog projectID="p1" keys={[place("web", "ada")]} onClose={onClose} />
        </MemoryRouter>,
    );
    return onClose;
};

it("goes to every place of the key and looks on the other Linux hosts", async () => {
    const user = userEvent.setup();
    const onClose = render();
    expect(await screen.findByText("Known places (2 hosts, 2 in all)")).toBeInTheDocument();
    const go = screen.getByRole("button", { name: "Remove from 3 hosts" });
    expect(go).toBeDisabled();
    await user.type(screen.getByLabelText(/to confirm/), "3");
    await user.click(go);
    await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
    expect(onClose).toHaveBeenCalled();
    expect(removeSSHKeys).toHaveBeenCalledWith("p1", { agent_ids: ["a-web", "a-db", "a-new"], fingerprints: [FP] });
});

it("leaves the other hosts out when unticked", async () => {
    const user = userEvent.setup();
    render();
    await user.click(await screen.findByRole("checkbox", { name: "Also look on the 1 other Linux host of the project" }));
    await user.type(screen.getByLabelText(/to confirm/), "2");
    await user.click(screen.getByRole("button", { name: "Remove from 2 hosts" }));
    await waitFor(() => expect(removeSSHKeys).toHaveBeenCalledWith("p1", { agent_ids: ["a-web", "a-db"], fingerprints: [FP] }));
});
