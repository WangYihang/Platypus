import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import FileLink from "./FileLink";

let mayRead = true;
vi.mock("../../HostContext", () => ({
    useHostContext: () => ({ host: { look_only: false }, access: { can: (p: string) => p === "files:read" && mayRead } }),
}));

const show = () =>
    render(
        <MemoryRouter>
            <FileLink path="/etc/a b" />
        </MemoryRouter>,
    );

describe("FileLink", () => {
    it("opens the file in Files", () => {
        mayRead = true;
        show();
        expect(screen.getByRole("link", { name: "/etc/a b" }).getAttribute("href")).toContain("files?file=%2Fetc%2Fa%20b");
    });

    it("is the path alone for who may not read files", () => {
        mayRead = false;
        show();
        expect(screen.queryByRole("link")).toBeNull();
        expect(screen.getByText("/etc/a b")).toBeTruthy();
    });
});
