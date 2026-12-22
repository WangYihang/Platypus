import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it } from "vitest";

import { askReplace } from "@/lib/uploadQuestions";
import UploadQuestions from "./UploadQuestions";

it("asks one question after another", async () => {
    render(<UploadQuestions />);
    const first = askReplace({ path: "/d/a.bin", target: { size: 2048, modified_at: "2026-12-01T00:00:00Z" }, changed: false });
    const second = askReplace({ path: "/d/b.bin", changed: true });
    expect(await screen.findByRole("alertdialog", { name: "Replace a.bin?" })).toHaveTextContent("2.0 KiB");
    await userEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(await first).toBe(true);

    await screen.findByRole("alertdialog", { name: "b.bin changed during the upload. Replace it?" });
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(await second).toBe(false);
    expect(screen.queryByRole("alertdialog")).toBeNull();
});
