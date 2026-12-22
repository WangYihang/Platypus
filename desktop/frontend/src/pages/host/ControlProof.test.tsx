import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const toastMocks = vi.hoisted(() => ({
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
}));
vi.mock("sonner", () => ({
    toast: toastMocks,
}));

vi.mock("../../lib/api", () => ({
    getHostControlProof: vi.fn(),
    rotateHostControlProof: vi.fn(),
}));

import {
    getHostControlProof,
    rotateHostControlProof,
    HostControlProof,
} from "../../lib/api";
import ControlProof from "./ControlProof";

const baseProof: HostControlProof = {
    host_id: "h1",
    project_id: "p1",
    token: "AbCdEf0123456789_-token",
    path: "/home/alice/.platypus/proof.json",
    issued_at: "2026-01-02T03:04:05Z",
    written_at: "2026-01-02T03:05:06Z",
    last_error: "",
    updated_at_unix: 1767323106,
};

function renderCard() {
    const client = new QueryClient({
        defaultOptions: {
            queries: { retry: false, refetchOnMount: false, refetchOnWindowFocus: false },
            mutations: { retry: false },
        },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    return render(<ControlProof projectID="p1" hostID="h1" />, { wrapper: Wrapper });
}

const mockedGet = vi.mocked(getHostControlProof);
const mockedRotate = vi.mocked(rotateHostControlProof);

beforeEach(() => {
    mockedGet.mockReset();
    mockedRotate.mockReset();
    toastMocks.success.mockReset();
    toastMocks.error.mockReset();
});

describe("<ControlProof>", () => {
    it("renders loading state while the proof query is pending", () => {
        mockedGet.mockReturnValue(new Promise(() => {}));
        renderCard();
        expect(screen.getByText("Loading the control proof…")).toBeInTheDocument();
    });

    it("shows the token, path, timestamps and status", async () => {
        mockedGet.mockResolvedValue(baseProof);
        renderCard();
        expect(await screen.findByTestId("control-proof-token")).toHaveTextContent(
            baseProof.token,
        );
        expect(screen.getByTestId("control-proof-path")).toHaveTextContent(baseProof.path);
        expect(document.body.textContent).toContain("written");
        expect(screen.getByTitle("2026-01-02T03:04:05Z")).toBeInTheDocument();
        expect(screen.getByTitle("2026-01-02T03:05:06Z")).toBeInTheDocument();
    });

    it("shows the API error with a retry action", async () => {
        mockedGet.mockRejectedValueOnce(new Error("network down"));
        mockedGet.mockResolvedValueOnce(baseProof);
        renderCard();
        expect(await screen.findByRole("alert")).toHaveTextContent(/network down/i);
        fireEvent.click(screen.getByRole("button", { name: /retry/i }));
        expect(await screen.findByTestId("control-proof-token")).toHaveTextContent(
            baseProof.token,
        );
        expect(mockedGet).toHaveBeenCalledTimes(2);
    });

    it("copies the token to the clipboard", async () => {
        const writeText = vi.fn().mockResolvedValue(undefined);
        Object.assign(navigator, { clipboard: { writeText } });
        mockedGet.mockResolvedValue(baseProof);
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: /copy token/i }));
        await waitFor(() => expect(writeText).toHaveBeenCalledWith(baseProof.token));
        expect(toastMocks.success).toHaveBeenCalledWith("Control proof token copied");
    });

    it("rotates the token and updates the displayed proof", async () => {
        mockedGet.mockResolvedValue(baseProof);
        mockedRotate.mockResolvedValue({
            ...baseProof,
            token: "NewToken_9876543210",
            written_at: "2026-01-03T00:00:00Z",
        });
        renderCard();
        await screen.findByTestId("control-proof-token");
        fireEvent.click(screen.getByRole("button", { name: /(regenerate|issue) token/i }));
        await waitFor(() => expect(mockedRotate).toHaveBeenCalledWith("p1", "h1"));
        expect(await screen.findByTestId("control-proof-token")).toHaveTextContent(
            "NewToken_9876543210",
        );
        expect(toastMocks.success).toHaveBeenCalledWith("Control proof token rotated");
    });

    it("surfaces rotate failure as an error toast and keeps the old token", async () => {
        mockedGet.mockResolvedValue(baseProof);
        mockedRotate.mockRejectedValueOnce(new Error("boom"));
        renderCard();
        await screen.findByTestId("control-proof-token");
        fireEvent.click(screen.getByRole("button", { name: /(regenerate|issue) token/i }));
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalled());
        expect(screen.getByTestId("control-proof-token")).toHaveTextContent(baseProof.token);
    });

    it("shows last_error when the last write failed", async () => {
        mockedGet.mockResolvedValue({
            ...baseProof,
            written_at: "",
            last_error: "plugin_not_installed: com.platypus.sys-home-proof",
        });
        renderCard();
        expect(await screen.findByTestId("control-proof-error")).toHaveTextContent(
            "plugin_not_installed",
        );
        expect(document.body.textContent).toContain("write failed");
    });
});
