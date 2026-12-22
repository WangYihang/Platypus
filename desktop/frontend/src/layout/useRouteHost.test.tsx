import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

vi.mock("./ProjectShell", () => ({ useShell: () => ({ project: { id: "p1" } }) }));
vi.mock("@/lib/queries/hosts", () => ({
    useHost: (_project: string, id: string) => ({ data: id === "h-123" ? { id, hostname: "web" } : undefined }),
}));

import { useRouteHost } from "./useRouteHost";

function Probe() {
    const { hostID, view, host } = useRouteHost();
    return <p>{[hostID, view, host?.hostname].map((v) => v ?? "-").join(" ")}</p>;
}

describe("useRouteHost", () => {
    it.each([
        ["/projects/demo/hosts/h-123/files", "h-123 files web"],
        ["/projects/demo/hosts/h-456", "h-456 - -"],
        ["/projects/demo/hosts/topology", "- - -"],
        ["/projects/demo/hosts/enrollment/approvals", "- - -"],
        ["/projects/demo/activity", "- - -"],
    ])("reads %s", (path, want) => {
        render(
            <MemoryRouter initialEntries={[path]}>
                <Probe />
            </MemoryRouter>,
        );
        expect(screen.getByText(want)).toBeInTheDocument();
    });
});
