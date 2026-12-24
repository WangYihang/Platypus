import { ApiError } from "@/lib/apiError";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import StateView from "@/components/StateView";

describe("<StateView>", () => {
    it("replaces the spinner with the error and a retry", async () => {
        const onRetry = vi.fn();
        const { rerender } = render(<StateView state="loading" what="hosts" />);
        expect(screen.getByRole("status")).toHaveTextContent("Loading hosts…");
        rerender(<StateView state="loading" what="hosts" error={new ApiError(500, "boom")} onRetry={onRetry} />);
        expect(screen.queryByRole("status")).toBeNull();
        expect(screen.getByRole("alert")).toHaveTextContent("Could not load hosts");
        await userEvent.click(screen.getByRole("button", { name: "Retry" }));
        expect(onRetry).toHaveBeenCalledOnce();
    });

    it("reads a 403 as missing access, without a retry", () => {
        render(
            <StateView
                state="error"
                what="transfers"
                error={new ApiError(403, '{"error":"forbidden","permission":"files:read"}')}
                onRetry={() => {}}
            />,
        );
        expect(screen.getByText("You cannot see transfers")).toBeInTheDocument();
        expect(screen.getByText(/files:read/)).toBeInTheDocument();
        expect(screen.queryByRole("button")).toBeNull();
    });

    it("says what it takes", () => {
        render(<StateView state="denied" what="the settings" need="You need permission to edit settings" />);
        expect(screen.getByText("You need permission to edit settings")).toBeInTheDocument();
    });

    it("offers to clear the filters that hide everything", async () => {
        const onClear = vi.fn();
        render(<StateView state="no-match" what="hosts" onClear={onClear} />);
        await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
        expect(onClear).toHaveBeenCalledOnce();
    });

    it("goes on counting since when a host is offline", () => {
        vi.useFakeTimers();
        try {
            const { container } = render(<StateView state="offline" lastSeen={new Date(Date.now() - 30_000).toISOString()} />);
            expect(container).toHaveTextContent("Offline, last seen 30s ago.");
            act(() => void vi.advanceTimersByTime(60_000));
            expect(container).toHaveTextContent("Offline, last seen 1m 30s ago.");
        } finally {
            vi.useRealTimers();
        }
    });
});
