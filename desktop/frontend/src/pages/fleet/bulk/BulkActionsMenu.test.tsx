import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";

import type { Host } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() } }));

import BulkActionsMenu from "./BulkActionsMenu";

const hosts = [{ id: "h1", agent_id: "a1", hostname: "alpha", tags: [{ key: "env", value: "prod" }] }] as Host[];

// The bulk menu acts on a tag-filtered list (#502): it is hidden
// without a tag filter or with no matching host.
describe("<BulkActionsMenu>", () => {
    it("is hidden without a tag filter", () => {
        renderWithQueryClient(<BulkActionsMenu projectID="p1" hosts={hosts} tags={[]} />);
        expect(screen.queryByTestId("bulk-actions")).toBeNull();
    });

    it("is hidden when no host matches", () => {
        renderWithQueryClient(<BulkActionsMenu projectID="p1" hosts={[]} tags={["env=prod"]} />);
        expect(screen.queryByTestId("bulk-actions")).toBeNull();
    });

    it("is shown with a tag filter and matching hosts", () => {
        renderWithQueryClient(<BulkActionsMenu projectID="p1" hosts={hosts} tags={["env=prod"]} />);
        expect(screen.getByTestId("bulk-actions").textContent).toContain("Bulk actions (1)");
    });
});
