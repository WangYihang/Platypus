import type { ReactElement } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render as renderPlain, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

const WriteFile = vi.fn();
vi.mock("@/platform/App.web", () => ({ WriteFile: (...args: unknown[]) => WriteFile(...args) }));

const file = vi.hoisted(() => ({ text: "old" as string | null, isFetching: false, error: null as Error | null }));
vi.mock("./remoteFile", async (original) => ({
    ...(await original<object>()),
    useRemoteFileText: () => ({ ...file, refetch: vi.fn() }),
}));
vi.mock("./languageExtension", () => ({ useLanguageExtension: () => null }));
vi.mock("@uiw/react-codemirror", () => ({
    default: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
        <textarea aria-label="text" value={value} onChange={(e) => onChange(e.target.value)} />
    ),
}));

import FileEditor from "./FileEditor";
import { remoteFileKey } from "./remoteFile";
import { nth } from "@/lib/list";

const queries = new QueryClient();
const render = (ui: ReactElement) =>
    renderPlain(ui, { wrapper: ({ children }) => <QueryClientProvider client={queries}>{children}</QueryClientProvider> });

beforeEach(() => {
    WriteFile.mockReset();
    Object.assign(file, { text: "old", isFetching: false, error: null });
});

async function save(content: string) {
    render(<FileEditor projectID="p" sessionHash="a" path="/tmp/f" bar={document.body} />);
    fireEvent.change(screen.getByLabelText("text"), { target: { value: content } });
    await act(async () => fireEvent.click(screen.getByRole("button", { name: /save/i })));
}

it("saves a large text in one write", async () => {
    WriteFile.mockResolvedValue(undefined);
    await save("x".repeat(300 * 1024));
    await waitFor(() => expect(screen.queryByText("unsaved")).toBeNull());
    expect(WriteFile).toHaveBeenCalledTimes(1);
    expect((nth(WriteFile.mock.calls, 0)[3] as Uint8Array).length).toBe(300 * 1024);
});

it("says that the host's file may be cut when a save fails, and keeps the text", async () => {
    WriteFile.mockRejectedValue(new Error("boom"));
    await save("new text");
    expect(await screen.findByText(/may be incomplete until you save again/)).toBeTruthy();
    expect((screen.getByLabelText("text") as HTMLTextAreaElement).value).toBe("new text");
    expect(screen.getByText("unsaved")).toBeTruthy();
});

it("keeps what was edited when the file is read again (#681)", async () => {
    const { rerender } = render(<FileEditor projectID="p" sessionHash="a" path="/tmp/f" bar={document.body} />);
    fireEvent.change(screen.getByLabelText("text"), { target: { value: "new text" } });
    for (const now of [{ isFetching: true }, { text: null }, { text: "changed on the host" }]) {
        Object.assign(file, now);
        rerender(<FileEditor projectID="p" sessionHash="a" path="/tmp/f" bar={document.body} />);
        expect(screen.getByLabelText("text")).toHaveValue("new text");
    }
});

it("shows a file that was read before, and what the host has now", () => {
    const { rerender } = render(<FileEditor projectID="p" sessionHash="a" path="/tmp/f" bar={document.body} />);
    expect(screen.getByLabelText("text")).toHaveValue("old");
    Object.assign(file, { text: "changed on the host" });
    rerender(<FileEditor projectID="p" sessionHash="a" path="/tmp/f" bar={document.body} />);
    expect(screen.getByLabelText("text")).toHaveValue("changed on the host");
});

it("does not offer an old text for editing when the file cannot be read again", () => {
    Object.assign(file, { error: new Error("boom") });
    render(<FileEditor projectID="p" sessionHash="a" path="/tmp/f" bar={document.body} />);
    expect(screen.queryByLabelText("text")).toBeNull();
});

it("opens a saved file again with its new text", async () => {
    WriteFile.mockResolvedValue(undefined);
    await save("new text");
    expect(queries.getQueryData(remoteFileKey({ projectID: "p", sessionHash: "a", path: "/tmp/f" }))).toEqual(new TextEncoder().encode("new text"));
});

it("does not call saved what is typed while it saves", async () => {
    let done = () => {};
    WriteFile.mockReturnValue(new Promise<void>((resolve) => (done = resolve)));
    await save("one");
    fireEvent.change(screen.getByLabelText("text"), { target: { value: "one two" } });
    await act(async () => done());
    expect(screen.getByLabelText("text")).toHaveValue("one two");
    expect(screen.getByText("unsaved")).toBeInTheDocument();
});
