import { describe, expect, it } from "vitest";
import { render, screen, within } from "@testing-library/react";

import { TooltipProvider } from "@/components/ui/tooltip";
import i18n from "../../i18n";
import { ActivityItem } from "../../lib/api";
import ActivityTable from "./ActivityTable";
import { formatClock, totalLabel } from "./format";

// Local wall-clock times, so the expected "10:01–10:05" holds in any TZ.
const first = new Date(2026, 2, 1, 10, 1, 0).toISOString();
const last = new Date(2026, 2, 1, 10, 5, 30).toISOString();

const base: ActivityItem = {
    id: 1,
    at: first,
    project_id: "p1",
    actor_type: "user",
    actor_user: "alice",
    category: "file",
    action: "file.list",
    target_type: "agent",
    target_id: "h1",
    outcome: "success",
};

function renderTable(items: ActivityItem[]) {
    return render(
        <TooltipProvider>
            <ActivityTable
                items={items}
                nextCursor={null}
                loadingMore={false}
                onLoadMore={() => {}}
                onSelect={() => {}}
            />
        </TooltipProvider>,
    );
}

describe("<ActivityTable> coalesced rows", () => {
    it("shows the call count and time range on a coalesced row only", () => {
        renderTable([
            { ...base, id: 1, count: 12, first_at: first, last_at: last },
            { ...base, id: 2, action: "command.exec", count: 1, first_at: first, last_at: first },
            { ...base, id: 3, action: "file.stat" }, // older server: no count fields
        ]);
        const badges = screen.getAllByTestId("activity-coalesced");
        expect(badges).toHaveLength(1);
        expect(badges[0]).toHaveTextContent("×12, 10:01–10:05");
        expect(badges[0].getAttribute("title")).toMatch(/12 identical reads between 10:01 and 10:05/);
        const row = badges[0].closest("tr")!;
        expect(within(row).getByText("file.list")).toBeInTheDocument();
    });

    it("renders the badge in Chinese", async () => {
        await i18n.changeLanguage("zh-CN");
        try {
            renderTable([{ ...base, count: 3, first_at: first, last_at: last }]);
            expect(screen.getByTestId("activity-coalesced")).toHaveTextContent("×3，10:01–10:05");
        } finally {
            await i18n.changeLanguage("en-US");
        }
    });
});

describe("activities format helpers", () => {
    const t = (key: string, opts: Record<string, unknown>) =>
        i18n.t(key, { ns: "activities", ...opts });

    it("formats a clock time as HH:MM local", () => {
        expect(formatClock(new Date(2026, 0, 2, 7, 4).toISOString())).toBe("07:04");
    });

    it("shows a capped total as N+", () => {
        expect(totalLabel(t, [], 10000, true)).toBe(`${(10000).toLocaleString()}+ events`);
        expect(totalLabel(t, [], 42, false)).toBe("42 events");
        expect(totalLabel(t, [base, base], null, false)).toBe("2 loaded");
        expect(totalLabel(t, null, null, false)).toBe("Loading…");
    });
});
