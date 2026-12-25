import { ApiError } from "@/lib/apiError";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("@/lib/api", () => ({
    HOST_NOTE_MAX_BYTES: 16384,
    HOST_TAG_KEY_MAX: 64,
    HOST_TAG_VALUE_MAX: 256,
    getHostAnnotations: vi.fn(),
    setHostNote: vi.fn(),
    setHostTag: vi.fn(),
    deleteHostTag: vi.fn(),
    listProjectMembers: vi.fn(),
    listProjectRoles: () => Promise.resolve([{ slug: "operator", name: "Operator" }, { slug: "viewer", name: "Viewer" }]),
}));
const as = vi.hoisted(() => ({ role: "operator" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});

import {
    HostAnnotations,
    deleteHostTag,
    getHostAnnotations,
    listProjectMembers,
    setHostNote,
    setHostTag,
} from "@/lib/api";
import HostNote from "./HostNote";
import HostTags from "./HostTags";

const mockedGet = vi.mocked(getHostAnnotations);
const mockedNote = vi.mocked(setHostNote);
const mockedTag = vi.mocked(setHostTag);
const mockedDelete = vi.mocked(deleteHostTag);

const annotations = (over: Partial<HostAnnotations> = {}): HostAnnotations => ({
    note: { note: "line one\n<b>line two</b>", updated_by: "alice", updated_at_unix: 1767323106 },
    tags: [{ key: "env", value: "prod" }, { key: "pinned" }],
    can_edit: true,
    ...over,
});

let client: QueryClient;
function renderCard() {
    client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    return render(
        <>
            <HostTags projectID="p1" hostID="h1" />
            <HostNote projectID="p1" hostID="h1" />
        </>,
        { wrapper: Wrapper },
    );
}

beforeEach(() => {
    vi.clearAllMocks();
    as.role = "operator";
});

describe("host note and tags", () => {
    it("renders the note as plain text and the tags as chips", async () => {
        mockedGet.mockResolvedValue(annotations());
        renderCard();
        const note = await screen.findByTestId("host-note-text");
        // Line breaks are kept and markup is shown, not interpreted.
        expect(note.textContent).toBe("line one\n<b>line two</b>");
        expect(note.querySelector("b")).toBeNull();
        expect(note.className).toContain("whitespace-pre-wrap");
        expect(screen.getByText("env=prod")).toBeInTheDocument();
        expect(screen.getByText("pinned")).toBeInTheDocument();
        expect(screen.getByText(/Note by alice/)).toBeInTheDocument();
    });

    it("shows empty states", async () => {
        mockedGet.mockResolvedValue(annotations({ note: { note: "" }, tags: [] }));
        renderCard();
        expect(await screen.findByText("No note yet.")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Add tag" })).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /Add note/ })).toBeInTheDocument();
    });

    it("is read-only without hosts:annotate", async () => {
        mockedGet.mockResolvedValue(annotations({ can_edit: false }));
        renderCard();
        await screen.findByTestId("host-note-text");
        expect(screen.queryByRole("button", { name: /note/i })).toBeNull();
        expect(screen.queryByRole("button", { name: /Remove tag/ })).toBeNull();
        expect(screen.queryByRole("button", { name: "Add tag" })).toBeNull();
    });

    it("adds a tag and refreshes the host list", async () => {
        mockedGet.mockResolvedValue(annotations());
        mockedTag.mockResolvedValue({ key: "role", value: "dc" });
        renderCard();
        await screen.findByTestId("host-note-text");
        const invalidate = vi.spyOn(client, "invalidateQueries");
        fireEvent.click(screen.getByRole("button", { name: "Add tag" }));
        fireEvent.change(await screen.findByLabelText("Tag key"), { target: { value: " role " } });
        fireEvent.change(screen.getByLabelText("Tag value"), { target: { value: "dc" } });
        fireEvent.click(screen.getByRole("button", { name: "Add" }));
        await waitFor(() => expect(mockedTag).toHaveBeenCalledWith("p1", "h1", "role", "dc"));
        await waitFor(() =>
            expect(invalidate).toHaveBeenCalledWith({ queryKey: ["hosts", "p1"] }),
        );
        await waitFor(() => expect(screen.queryByLabelText("Tag key")).toBeNull());
    });

    it("removes a tag", async () => {
        mockedGet.mockResolvedValue(annotations());
        mockedDelete.mockResolvedValue();
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: "Remove tag env=prod" }));
        await waitFor(() => expect(mockedDelete).toHaveBeenCalledWith("p1", "h1", "env"));
    });

    it("edits, saves and cancels the note", async () => {
        mockedGet.mockResolvedValue(annotations());
        mockedNote.mockResolvedValue({ note: "new" });
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: /Edit note/ }));
        const box = screen.getByLabelText("Note", { selector: "textarea" });
        expect(box).toHaveValue("line one\n<b>line two</b>");

        fireEvent.change(box, { target: { value: "draft" } });
        fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
        expect(screen.queryByLabelText("Note", { selector: "textarea" })).toBeNull();
        expect(mockedNote).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole("button", { name: /Edit note/ }));
        fireEvent.change(screen.getByLabelText("Note", { selector: "textarea" }), {
            target: { value: "new" },
        });
        fireEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(mockedNote).toHaveBeenCalledWith("p1", "h1", "new"));
        await waitFor(() =>
            expect(screen.queryByLabelText("Note", { selector: "textarea" })).toBeNull(),
        );
    });

    it("shows the server's error message", async () => {
        mockedGet.mockResolvedValue(annotations());
        mockedTag.mockRejectedValue(
            new ApiError(400, '{"error":"tag key: invalid character \\"!\\""}'),
        );
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: "Add tag" }));
        fireEvent.change(await screen.findByLabelText("Tag key"), { target: { value: "bad!" } });
        fireEvent.click(screen.getByRole("button", { name: "Add" }));
        expect(await screen.findByRole("alert")).toHaveTextContent(
            'Tag key: invalid character "!"',
        );
    });

    it("explains a permission denial", async () => {
        mockedGet.mockResolvedValue(annotations());
        mockedDelete.mockRejectedValue(
            new ApiError(403, '{"error":"forbidden","permission":"hosts:annotate"}'),
        );
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: "Remove tag pinned" }));
        expect(await screen.findByRole("alert")).toHaveTextContent(
            "You need the hosts:annotate permission",
        );
    });
});

describe("a tag that gives access", () => {
    beforeEach(() => {
        as.role = "admin";
        mockedGet.mockResolvedValue(annotations());
        vi.mocked(listProjectMembers).mockResolvedValue([
            { user_id: "u1", username: "li", role: "operator", limited: true, host_tags: ["env=prod"] },
            { user_id: "u2", username: "sun", role: "viewer", limited: true, host_tags: ["env=test"] },
            { user_id: "u3", username: "wang", role: "admin" },
        ]);
        mockedTag.mockResolvedValue({ key: "env", value: "test" });
    });

    it("says who gets and who loses the host before it changes", async () => {
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: "Add tag" }));
        fireEvent.change(await screen.findByLabelText("Tag key"), { target: { value: "env" } });
        fireEvent.change(screen.getByLabelText("Tag value"), { target: { value: "test" } });
        fireEvent.click(screen.getByRole("button", { name: "Add" }));
        expect(await screen.findByText(/^li \(Operator\) no longer sees this host/)).toBeInTheDocument();
        expect(screen.getByText("sun (Viewer) gets access to this host.")).toBeInTheDocument();
        expect(screen.queryByText(/wang/)).toBeNull();
        expect(mockedTag).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole("button", { name: "Change tag" }));
        await waitFor(() => expect(mockedTag).toHaveBeenCalledWith("p1", "h1", "env", "test"));
    });

    it("changes other tags without a question, and none if it cannot tell", async () => {
        renderCard();
        fireEvent.click(await screen.findByRole("button", { name: "Remove tag pinned" }));
        await waitFor(() => expect(mockedDelete).toHaveBeenCalledWith("p1", "h1", "pinned"));
        mockedDelete.mockClear();
        vi.mocked(listProjectMembers).mockRejectedValue(new ApiError(500, '{"error":"no list"}'));
        await waitFor(() => expect(screen.getByRole("button", { name: "Remove tag env=prod" })).toBeEnabled());
        fireEvent.click(screen.getByRole("button", { name: "Remove tag env=prod" }));
        expect(await screen.findByRole("alert")).toBeInTheDocument();
        expect(mockedDelete).not.toHaveBeenCalled();
    });
});
