// @vitest-environment jsdom
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it } from "vitest";

import HostSidebar from "./HostSidebar";

const access = { can: () => true } as unknown as Parameters<typeof HostSidebar>[0]["access"];

it("says that a view lacks its plugin only when that does not come any more", () => {
    const sidebar = (preparing: boolean) => (
        <MemoryRouter>
            <HostSidebar host={{ os: "linux", look_only: false }} access={access} href={(key) => key} installed={new Set()} preparing={preparing} reports={[]} liveSessions={0} pending={false} />
        </MemoryRouter>
    );
    const { rerender } = render(sidebar(true));
    expect(screen.getByTestId("host-view-services")).toHaveTextContent(/Preparing/);
    expect(screen.queryByText("Needs plugin")).toBeNull();
    rerender(sidebar(false));
    expect(screen.getByTestId("host-view-services")).toHaveTextContent(/Needs plugin/);
});

it("has no empty group on a look-only Windows host", () => {
    render(
        <MemoryRouter>
            <HostSidebar host={{ os: "windows", look_only: true }} access={access} href={(key) => key} installed={new Set()} preparing={false} reports={[]} liveSessions={0} pending={false} />
        </MemoryRouter>,
    );
    expect(screen.getAllByRole("list").map((l) => l.children.length)).not.toContain(0);
    expect(screen.queryByTestId("host-view-services")).toBeNull();
    expect(screen.getByTestId("host-view-usage")).toBeInTheDocument();
});
