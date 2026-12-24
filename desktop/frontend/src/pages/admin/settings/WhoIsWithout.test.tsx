import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ getSecondFactor: vi.fn(), secondFactorCoverage: vi.fn() }));
vi.mock("@/lib/api", () => api);

import WhoIsWithout from "./WhoIsWithout";

const show = (chosen: string) =>
    renderWithQueryClient(
        <MemoryRouter>
            <WhoIsWithout chosen={chosen} />
        </MemoryRouter>,
    );

describe("before requiring a second factor", () => {
    beforeEach(() => {
        vi.clearAllMocks();
        api.getSecondFactor.mockResolvedValue({ enabled: true, recovery_codes_left: 10, required: false });
        api.secondFactorCoverage.mockResolvedValue({
            administrators: { users: 1, without: 0 },
            everybody: { users: 5, without: 3 },
        });
    });

    it("says how many people it sends to the setup", async () => {
        show("everybody");
        expect(await screen.findByText(/^3 of 5 users have none/)).toBeInTheDocument();
    });

    it("says that all have one", async () => {
        show("administrators");
        expect(await screen.findByText("Everybody this asks has one already.")).toBeInTheDocument();
    });

    it("leads to one's own first", async () => {
        api.getSecondFactor.mockResolvedValue({ enabled: false, recovery_codes_left: 0, required: false });
        show("everybody");
        expect(await screen.findByRole("link", { name: "your own second factor" })).toHaveAttribute("href", "/account/sign-in");
    });

    it("asks nothing where nobody needs one", () => {
        show("nobody");
        expect(api.secondFactorCoverage).not.toHaveBeenCalled();
    });
});
