import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";
import type { Protections } from "@/lib/api";

const api = vi.hoisted(() => ({ getProtections: vi.fn(), secondFactorCoverage: vi.fn() }));
vi.mock("@/lib/api", () => api);

import AdminProtections from "./AdminProtections";

const ON: Protections = {
    second_factor: "everybody", min_password_length: 12, unknown_publishers: false, account_messages: true, key_with_data: false, host_approval: true,
};

function open(protections: Protections) {
    api.getProtections.mockResolvedValue(protections);
    renderWithQueryClient(<MemoryRouter><AdminProtections /></MemoryRouter>);
}

describe("<AdminProtections>", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        api.secondFactorCoverage.mockResolvedValue({ administrators: { users: 1, without: 0 }, everybody: { users: 4, without: 3 } });
    });

    it("says that all are on, with nothing about recordings", async () => {
        open(ON);
        expect(await screen.findByText("All protections are on")).toBeInTheDocument();
        expect(screen.getAllByRole("listitem")).toHaveLength(6);
        expect(screen.queryByRole("link")).toBeNull();
        expect(screen.queryByText(/recording/i)).toBeNull();
        expect(api.secondFactorCoverage).not.toHaveBeenCalled();
    });

    it("puts those that are off first, and leads to each", async () => {
        open({ second_factor: "nobody", min_password_length: 8, unknown_publishers: true, account_messages: false, key_with_data: true, host_approval: false });
        expect(await screen.findByText("6 protections are off")).toBeInTheDocument();
        expect(await screen.findByText("Not required. 3 of 4 users sign in with a password alone.")).toBeInTheDocument();
        const to = Object.fromEntries(screen.getAllByRole("link").map((a) => [a.getAttribute("aria-label"), a.getAttribute("href")]));
        expect(to).toEqual({
            "Change: Second factor": "/admin/settings#auth.require_second_factor",
            "Change: New passwords": "/admin/settings#auth.min_password_length",
            "Change: Plugin publishers": "/admin/settings#plugins.allow_unknown_publishers",
            "Change: Messages about accounts": "/admin/channels",
            "Change: Encryption key": "/help/hardening#do-these-first",
            "Change: Approval of new hosts": "/admin/settings#enrollment.require_approval",
        });
    });

    it("counts a second factor for administrators only as off", async () => {
        open({ ...ON, second_factor: "administrators", min_password_length: 20 });
        expect(await screen.findByText("1 protection is off")).toBeInTheDocument();
        expect(screen.getAllByRole("listitem")[0]).toHaveTextContent("Required of administrators only.");
    });
});
