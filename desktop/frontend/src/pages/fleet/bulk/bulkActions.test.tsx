import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { bulkTagHosts, type Host } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() } }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), bulkTagHosts: vi.fn() }));

const role = vi.hoisted(() => ({ value: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(role.value) };
});
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => vi.fn() }));

import { toast } from "sonner";
import { BulkActionButtons, TagBulkMenu, useBulkActions } from "./bulkActions";

const host = (id: string, tags: Host["tags"]) => ({ id, agent_id: `a-${id}`, hostname: id, tags }) as Host;
const hosts = [host("alpha", [{ key: "env", value: "prod" }]), host("beta", [])];

function Harness({ tags = [], total = 0, loadAll = vi.fn() }: { tags?: string[]; total?: number; loadAll?: () => Promise<Host[]> }) {
    const bulk = useBulkActions("p1");
    return (
        <>
            <BulkActionButtons hosts={hosts} actions={bulk.actions} start={bulk.start} />
            <TagBulkMenu tags={tags} total={total} loadAll={loadAll} actions={bulk.actions} start={bulk.start} />
            {bulk.dialog}
        </>
    );
}

beforeEach(() => {
    vi.clearAllMocks();
    role.value = "admin";
    vi.mocked(bulkTagHosts).mockResolvedValue({ hosts: 2, changed: 2 });
});

describe("who may do what", () => {
    it.each([
        ["admin", ["Run command…", "Check a connection…", "Install updates…", "Add SSH keys…", "Send file…", "Tag…", "Upgrade…", "Install plugin…"]],
        ["operator", ["Run command…", "Check a connection…", "Install updates…", "Add SSH keys…", "Send file…"]],
        ["viewer", []],
    ])("%s", (name, labels) => {
        role.value = name;
        renderWithQueryClient(<Harness tags={["env=prod"]} />);
        expect(screen.queryAllByRole("button").map((b) => b.textContent)).toEqual(labels);
    });
});

describe("the menu for a tag filter", () => {
    it("is hidden without a tag filter, or when no host matches", () => {
        renderWithQueryClient(<Harness total={3} />);
        expect(screen.queryByTestId("bulk-actions")).toBeNull();
        renderWithQueryClient(<Harness tags={["env=prod"]} />);
        expect(screen.queryByTestId("bulk-actions")).toBeNull();
    });

    it("opens an action on every matching host, with the filter as selector", async () => {
        const user = userEvent.setup();
        renderWithQueryClient(<Harness tags={["env=prod"]} total={2} loadAll={() => Promise.resolve(hosts)} />);
        await user.click(screen.getByTestId("bulk-actions"));
        await user.click(screen.getByRole("menuitem", { name: "Run command…" }));
        const dialog = await screen.findByTestId("bulk-exec-dialog");
        expect(dialog).toHaveTextContent("tag:env=prod");
        expect(dialog).toHaveTextContent("2 of 2 hosts selected");
    });

    it("opens nothing when the hosts cannot be loaded", async () => {
        const user = userEvent.setup();
        renderWithQueryClient(<Harness tags={["env=prod"]} total={2} loadAll={() => Promise.reject(new Error("down"))} />);
        await user.click(screen.getByTestId("bulk-actions"));
        await user.click(screen.getByRole("menuitem", { name: "Upgrade…" }));
        await waitFor(() => expect(toast.error).toHaveBeenCalled());
        expect(screen.queryByRole("dialog")).toBeNull();
    });
});

describe("tagging the selected hosts", () => {
    it("adds a tag to all of them", async () => {
        const user = userEvent.setup();
        renderWithQueryClient(<Harness />);
        await user.click(screen.getByRole("button", { name: "Tag…" }));
        expect(await screen.findByRole("button", { name: "Add tag" })).toBeDisabled();
        await user.type(screen.getByLabelText("Tag key"), " env ");
        await user.type(screen.getByLabelText("Tag value"), "dev");
        await user.click(screen.getByRole("button", { name: "Add tag" }));
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
        expect(bulkTagHosts).toHaveBeenCalledWith("p1", { host_ids: ["alpha", "beta"], key: "env", value: "dev" });
    });

    it("removes a key the hosts have", async () => {
        const user = userEvent.setup();
        renderWithQueryClient(<Harness />);
        await user.click(screen.getByRole("button", { name: "Tag…" }));
        await user.click(screen.getByRole("radio", { name: "Remove" }));
        await user.click(screen.getByRole("combobox", { name: "Tag to remove" }));
        await user.click(await screen.findByRole("option", { name: "env (1 host)" }));
        await user.click(screen.getByRole("button", { name: "Remove tag" }));
        await waitFor(() =>
            expect(bulkTagHosts).toHaveBeenCalledWith("p1", { host_ids: ["alpha", "beta"], key: "env", remove: true }),
        );
    });

    it("stays open with the reason when the server refuses", async () => {
        vi.mocked(bulkTagHosts).mockRejectedValue(new Error("nothing changed"));
        const user = userEvent.setup();
        renderWithQueryClient(<Harness />);
        await user.click(screen.getByRole("button", { name: "Tag…" }));
        await user.type(screen.getByLabelText("Tag key"), "env");
        await user.click(screen.getByRole("button", { name: "Add tag" }));
        expect(await screen.findByText(/Nothing changed/)).toBeInTheDocument();
    });
});
