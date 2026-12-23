import { screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import IssueInstallDialog from "./IssueInstallDialog";

const session = vi.hoisted(() => ({ serverURL: "" }));
vi.mock("../../../lib/auth", async (original) => ({
    ...(await original<typeof import("../../../lib/auth")>()),
    getSession: () => session,
}));
vi.mock("../../../lib/api", async (original) => ({
    ...(await original<typeof import("../../../lib/api")>()),
    getServerInfo: () => Promise.reject(new Error("offline")),
}));

it.each([
    ["https://srv.example", "srv.example:443"],
    ["https://srv.example:9443", "srv.example:9443"],
    ["https://[fd00::1]", "[fd00::1]:443"],
])("without the server's own address, %s is offered as %s", async (url, want) => {
    session.serverURL = url;
    renderWithQueryClient(<IssueInstallDialog open onOpenChange={() => {}} onIssued={() => {}} projectID="p1" />);
    await waitFor(() => expect(screen.getByDisplayValue(want)).toBeInTheDocument());
});
