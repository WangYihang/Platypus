import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { type ServerInfo, getServerInfo } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

const access = vi.hoisted(() => ({ manages: true }));
vi.mock("@/lib/api", () => ({ getServerInfo: vi.fn() }));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can: () => access.manages }) }));

import CannotSaveNotice from "./CannotSaveNotice";

const answers = (cannot_save?: ServerInfo["cannot_save"]) => vi.mocked(getServerInfo).mockResolvedValue({ cannot_save } as ServerInfo);
const since = "2026-01-01T00:00:00Z";

describe("CannotSaveNotice", () => {
    beforeEach(() => {
        access.manages = true;
    });

    it("tells who manages the server how much is free and what to do", async () => {
        answers({ problem: "disk_full", since, free_bytes: 0, total_bytes: 1 << 30 });
        render(<CannotSaveNotice />);
        const notice = await screen.findByRole("alert");
        expect(notice).toHaveTextContent("The server's disk is full");
        expect(notice).toHaveTextContent("0 B of 1.0 GiB are free");
        expect(notice).toHaveTextContent("Do not delete platypus.db");
    });

    it("tells others only what it means for them", async () => {
        access.manages = false;
        answers({ problem: "disk_full", since });
        render(<CannotSaveNotice />);
        const notice = await screen.findByRole("alert");
        expect(notice).toHaveTextContent("Tell an administrator");
        expect(notice).not.toHaveTextContent("platypus.db");
    });

    it("does not blame the disk for a database that is read-only", async () => {
        answers({ problem: "read_only", since });
        render(<CannotSaveNotice />);
        expect(await screen.findByRole("alert")).not.toHaveTextContent("disk is full");
    });

    it("is not there while the server can save", async () => {
        answers();
        render(<CannotSaveNotice />);
        await vi.waitFor(() => expect(getServerInfo).toHaveBeenCalled());
        expect(screen.queryByRole("alert")).toBeNull();
    });
});
