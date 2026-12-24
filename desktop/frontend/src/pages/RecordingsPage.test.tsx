import { fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { fetchRecordingCastBlob, getRecordingDownloadURL, listRecordings, type TerminalRecording } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import RecordingsPage from "./RecordingsPage";

const caller = vi.hoisted(() => ({ role: "viewer" }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "p1", name: "P" }) }));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => accessAs(caller.role) }));
vi.mock("@/lib/queries/hosts", () => ({ useHostFilter: () => ({ options: [] }) }));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listRecordings: vi.fn(),
    fetchRecordingCastBlob: vi.fn(),
    getRecordingDownloadURL: vi.fn(),
}));

const rec = { id: "r1", project_id: "p1", host_id: "h1", kind: "terminal", title: "Session", status: "completed", size_bytes: 9, duration_ms: 1000, started_at: "2026-12-01T00:00:00Z" } as TerminalRecording;

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listRecordings).mockResolvedValue({ items: [rec], total: 1, recording_enabled: true, retention_days: 0 });
    vi.mocked(fetchRecordingCastBlob).mockResolvedValue(new Blob(["{}"]));
    vi.mocked(getRecordingDownloadURL).mockResolvedValue(null);
    URL.createObjectURL = () => "blob:x";
    URL.revokeObjectURL = () => undefined;
    HTMLAnchorElement.prototype.click = () => undefined;
});

const show = (role: string) => {
    caller.role = role;
    renderWithQueryClient(<MemoryRouter><RecordingsPage /></MemoryRouter>);
};

it("offers the input only to those who may read it", async () => {
    show("operator");
    fireEvent.click((await screen.findAllByRole("button", { name: "Download" }))[0]!);
    await waitFor(() => expect(fetchRecordingCastBlob).toHaveBeenCalledWith("p1", "r1", false));
    expect(getRecordingDownloadURL).not.toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Download with input" })).toBeNull();
});

it("downloads the complete file with input", async () => {
    show("admin");
    fireEvent.click((await screen.findAllByRole("button", { name: "Download with input" }))[0]!);
    await waitFor(() => expect(fetchRecordingCastBlob).toHaveBeenCalledWith("p1", "r1", true));
    expect(getRecordingDownloadURL).toHaveBeenCalledWith("p1", "r1");
});
