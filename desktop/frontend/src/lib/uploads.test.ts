// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";

import type { TransferItem, TransferUpload } from "./transfers";
import { asSender } from "./upload-senders";
import { uploadPhase } from "./uploadPhase";
import { canStartAgain } from "./uploads";

const now = new Date("2026-12-22T12:00:00Z");
const row = (over: Partial<TransferItem> = {}, upload: Partial<TransferUpload> = {}) =>
    ({
        id: "t", user_id: "me", direction: "upload", status: "running", total_bytes: 100, paths: ["/d/f"],
        upload: { state: "open", received: 50, last_active_at: "2026-12-22T11:58:00Z", ...upload },
        ...over,
    }) as TransferItem;
const recent = { last_active_at: "2026-12-22T11:59:30Z" };

afterEach(() => sessionStorage.clear());

describe("uploadPhase", () => {
    it.each([
        ["left", row(), "left"],
        ["complete but for the finish", row({}, { received: 100 }), "left-complete"],
        ["another user's", row({ user_id: "you" }), "left-by-other"],
        ["sent by another page", row({}, recent), undefined],
        ["finishing", row({}, { state: "finishing" }), "finishing"],
        ["target changed", row({}, { state: "target_changed" }), "target-changed"],
        ["ended", row({ status: "canceled" }), undefined],
        ["not in parts", row({ upload: undefined }), undefined],
    ])("%s", (_, it_, want) => expect(uploadPhase(it_, "me", now)).toBe(want));

    it("is what this page's sender does, and left at once when that ends", async () => {
        await asSender("t", async (s) => {
            expect(uploadPhase(row(), "me", now)).toBe("sending");
            s.pause();
            expect(uploadPhase(row(), "me", now)).toBe("pausing");
        });
        expect(uploadPhase(row({}, recent), "me", now)).toBe("left");
    });
});

it("canStartAgain takes own uploads by a full path that did not arrive", () => {
    const failed = row({ status: "failed" });
    expect(canStartAgain(failed, "me")).toBe(true);
    expect(canStartAgain({ ...failed, paths: ["C:\\f"] }, "me")).toBe(true);
    expect(canStartAgain({ ...failed, paths: ["f"] }, "me")).toBe(false); // from a terminal
    expect(canStartAgain(failed, "you")).toBe(false);
    expect(canStartAgain({ ...failed, status: "done" }, "me")).toBe(false);
    expect(canStartAgain({ ...failed, direction: "download" }, "me")).toBe(false);
});
