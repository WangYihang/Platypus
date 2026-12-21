import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import HostCard from "./HostCard";
import type { Host } from "../../../lib/api";

// HostCard's three approval modes are the spec's main interest:
// pending shows inline Approve / Reject + a warning pill, approved
// shows the standard card without the action row, rejected adds a
// muted pill but no actions. The 2026-04 IA pulled approvals into
// the card itself so admins don't have to detour through
// /enrollment/approvals for the common single-host case.

function host(extra: Partial<Host> = {}): Host {
    return {
        id: "h1",
        project_id: "p1",
        machine_id: "abcdef0123456789",
        fingerprint: "fp_abcdef0123456789",
        fingerprint_fallback: false,
        hostname: "web-01",
        primary_alias: "",
        os: "linux",
        arch: "amd64",
        first_seen_at: new Date().toISOString(),
        last_seen_at: new Date().toISOString(),
        approval_status: "approved",
        ...extra,
    };
}

describe("<HostCard>", () => {
    it("renders inline Approve + Reject when approval_status is pending", () => {
        render(
            <MemoryRouter>
                <HostCard
                    host={host({ approval_status: "pending" })}
                    approving={false}
                    rejecting={false}
                    onApprove={vi.fn()}
                    onReject={vi.fn()}
                    onOpen={vi.fn()}
                />
            </MemoryRouter>,
        );
        expect(screen.getByTestId("host-card-approve")).toBeInTheDocument();
        expect(screen.getByTestId("host-card-reject")).toBeInTheDocument();
    });

    it("does not render the action row for approved hosts", () => {
        render(
            <MemoryRouter>
                <HostCard
                    host={host({ approval_status: "approved" })}
                    approving={false}
                    rejecting={false}
                    onApprove={vi.fn()}
                    onReject={vi.fn()}
                    onOpen={vi.fn()}
                />
            </MemoryRouter>,
        );
        expect(screen.queryByTestId("host-card-approve")).not.toBeInTheDocument();
        expect(screen.queryByTestId("host-card-reject")).not.toBeInTheDocument();
    });

    // #520: the card used to be a <button> holding the tag chips and
    // Approve / Reject, which are buttons too. Invalid HTML; React
    // warned and assistive tech saw garbage.
    describe("with tags", () => {
        const tagged = (extra: Partial<Host> = {}) =>
            host({ tags: [{ key: "env", value: "prod" }, { key: "web" }], ...extra });

        function renderCard(h: Host) {
            const onOpen = vi.fn();
            const onToggleTag = vi.fn();
            const errors = vi.spyOn(console, "error").mockImplementation(() => {});
            render(
                <MemoryRouter>
                    <HostCard
                        host={h}
                        approving={false}
                        rejecting={false}
                        onApprove={vi.fn()}
                        onReject={vi.fn()}
                        onOpen={onOpen}
                        activeTags={[]}
                        onToggleTag={onToggleTag}
                    />
                </MemoryRouter>,
            );
            return { onOpen, onToggleTag, errors };
        }

        it("nests no interactive element inside another", () => {
            const { errors } = renderCard(tagged({ approval_status: "pending" }));
            const card = screen.getByTestId("fleet-card");
            expect(card.tagName).not.toBe("BUTTON");
            const buttons = card.querySelectorAll("button");
            expect(buttons.length).toBeGreaterThanOrEqual(5); // open + 2 chips + approve + reject
            for (const b of buttons) {
                expect(b.parentElement?.closest("button, a[href]")).toBeNull();
            }
            const nesting = errors.mock.calls.filter((c) => String(c[0]).includes("cannot be a descendant"));
            expect(nesting).toEqual([]);
            errors.mockRestore();
        });

        it("opens the host when the card is clicked", async () => {
            const { onOpen, onToggleTag, errors } = renderCard(tagged());
            await userEvent.click(screen.getByText("OS"));
            expect(onOpen).toHaveBeenCalledTimes(1);
            await userEvent.click(screen.getByRole("button", { name: "web-01" }));
            expect(onOpen).toHaveBeenCalledTimes(2);
            expect(onToggleTag).not.toHaveBeenCalled();
            errors.mockRestore();
        });

        it("toggles the tag filter on a chip click without opening the host", async () => {
            const { onOpen, onToggleTag, errors } = renderCard(tagged());
            await userEvent.click(screen.getByRole("button", { name: "env=prod" }));
            expect(onToggleTag).toHaveBeenCalledWith("env=prod");
            expect(onOpen).not.toHaveBeenCalled();
            errors.mockRestore();
        });

        it("works from the keyboard: Tab to the host, Enter opens; Tab to a chip, Enter filters", async () => {
            const { onOpen, onToggleTag, errors } = renderCard(tagged());
            const user = userEvent.setup();
            await user.tab();
            expect(screen.getByRole("button", { name: "web-01" })).toHaveFocus();
            await user.keyboard("{Enter}");
            expect(onOpen).toHaveBeenCalledTimes(1);
            await user.tab();
            expect(screen.getByRole("button", { name: "env=prod" })).toHaveFocus();
            await user.keyboard("{Enter}");
            expect(onToggleTag).toHaveBeenCalledWith("env=prod");
            await user.keyboard(" ");
            expect(onToggleTag).toHaveBeenCalledTimes(2);
            expect(onOpen).toHaveBeenCalledTimes(1);
            errors.mockRestore();
        });
    });
});
