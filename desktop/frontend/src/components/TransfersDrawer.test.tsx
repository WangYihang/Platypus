import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

// Stub the transfers store so we can drive the rows + status flowing
// into the button without going through the WS layer. The button
// reads `activeCount` from the provider, which is derived from
// `rows.filter(r => r.status==="running"||"pending")`.
type FakeRow = {
    id: string;
    direction?: "download" | "upload";
    status?: string;
    paths?: string[];
    bytes_transferred?: number;
    wire_bytes?: number;
    total_bytes?: number;
    started_at?: string;
    finished_at?: string;
    error_message?: string;
    project_id?: string;
};

const fakeStore = {
    rows: [] as FakeRow[],
    snapshot: vi.fn(() => fakeStore.rows),
    load: vi.fn(() => Promise.resolve()),
    subscribers: new Set<(rows: unknown) => void>(),
    subscribe(fn: (rows: unknown) => void) {
        fakeStore.subscribers.add(fn);
        fn(fakeStore.rows);
        return () => fakeStore.subscribers.delete(fn);
    },
    dispose: vi.fn(),
};

vi.mock("../lib/transfers", async (orig) => ({
    ...(await orig<typeof import("../lib/transfers")>()),
    createTransfersStore: () => fakeStore,
    cancelTransfer: vi.fn(),
}));

vi.mock("../lib/auth", async (orig) => ({
    ...(await orig<typeof import("../lib/auth")>()),
    getSession: () => ({ sessionToken: "tok", user: { role: "admin" } }),
    onSessionChange: () => () => {},
}));

import {
    TransfersButton,
    TransfersDrawer,
    TransfersDrawerProvider,
} from "./TransfersDrawer";

beforeEach(() => {
    fakeStore.rows = [];
    fakeStore.subscribers.clear();
});

function renderButton() {
    return render(
        <TransfersDrawerProvider>
            <TransfersButton />
        </TransfersDrawerProvider>,
    );
}

function renderWithDrawer() {
    return render(
        <TransfersDrawerProvider>
            <TransfersButton />
            <TransfersDrawer />
        </TransfersDrawerProvider>,
    );
}

describe("<TransfersButton>", () => {
    it("is quiet while nothing runs", async () => {
        fakeStore.rows = [{ id: "ft-1", status: "done", bytes_transferred: 5 }];
        renderButton();
        expect(await screen.findByRole("button", { name: "Transfers" })).toBeInTheDocument();
    });

    it("is not there for who may not read files", () => {
        render(
            <TransfersDrawerProvider allowed={false}>
                <TransfersButton />
            </TransfersDrawerProvider>,
        );
        expect(screen.queryByRole("button")).toBeNull();
    });

    it("counts what runs", async () => {
        fakeStore.rows = [
            { id: "ft-1", status: "running", bytes_transferred: 5 },
            { id: "ft-2", status: "pending", bytes_transferred: 0 },
            { id: "ft-3", status: "failed", bytes_transferred: 0 },
        ];
        renderButton();
        expect(await screen.findByRole("button", { name: /^2 transfers/ })).toBeInTheDocument();
    });
});

// Direction-tone contract: the drawer's leading direction icon must
// be tagged with data-direction-tone="success" for downloads and
// "info" for uploads, so operators can tell the two apart at a
// glance. We pin the data attribute (not inline-style colour) so a
// theme-token or palette tweak doesn't break the test.
describe("<TransfersDrawer> direction tone", () => {
    it("tags downloads with the success tone and uploads with the info tone", async () => {
        fakeStore.rows = [
            {
                id: "ft-dl",
                direction: "download",
                status: "running",
                paths: ["/etc/hosts"],
                bytes_transferred: 0,
                wire_bytes: 0,
                total_bytes: 0,
                started_at: "2025-01-01T00:00:00Z",
                project_id: "p1",
            },
            {
                id: "ft-up",
                direction: "upload",
                status: "running",
                paths: ["/tmp/note.txt"],
                bytes_transferred: 0,
                wire_bytes: 0,
                total_bytes: 0,
                started_at: "2025-01-01T00:00:01Z",
                project_id: "p1",
            },
        ];

        renderWithDrawer();
        await userEvent.click(await screen.findByTestId("transfers-button"));

        await waitFor(() =>
            expect(screen.getAllByTestId("transfers-drawer-row").length).toBe(2),
        );

        const tones = screen
            .getAllByTestId("transfers-direction-icon")
            .map((el) => el.getAttribute("data-direction-tone"));
        expect(tones).toContain("success"); // download
        expect(tones).toContain("info"); // upload
    });
});

describe("<TransfersDrawer> pace", () => {
    afterEach(() => vi.useRealTimers());

    it("shows the current speed and time left, then that it stalled, in the drawer and the total", async () => {
        vi.useFakeTimers({ shouldAdvanceTime: false });
        const MB = 1024 * 1024;
        const show = (mb: number, total = 100) => {
            fakeStore.rows = [
                {
                    id: "ft-1",
                    direction: "download",
                    status: "running",
                    paths: ["/big"],
                    bytes_transferred: mb * MB,
                    wire_bytes: mb * MB,
                    total_bytes: total * MB,
                    started_at: new Date(0).toISOString(),
                },
            ];
            act(() => fakeStore.subscribers.forEach((fn) => fn(fakeStore.rows)));
        };
        renderWithDrawer();
        show(0);
        act(() => screen.getByTestId("transfers-button").click());
        for (let mb = 1; mb <= 30; mb++) {
            show(mb);
            act(() => void vi.advanceTimersByTime(1000));
        }
        const inDrawer = () => within(screen.getByTestId("transfers-drawer-row")).getByTestId("transfer-pace");
        const button = screen.getByTestId("transfers-button");
        expect(inDrawer()).toHaveTextContent("1.0 MB/s · 1m 10s left");
        expect(button).toHaveTextContent("1 transfer1.0 MB/s");
        expect(button).toHaveAccessibleName("1 transfer");
        act(() => void vi.advanceTimersByTime(8000));
        expect(inDrawer()).toHaveTextContent(/^Stalled$/);
        expect(button).toHaveTextContent("Stalled");
    });
});
