import { waitFor } from "@testing-library/react";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";
import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("@/platform/App.web", () => ({
    ReadFile: vi.fn(),
}));

vi.mock("@/lib/fs-preview", () => ({
    fsReadPreviewURL: vi.fn(),
}));

import { ReadFile } from "@/platform/App.web";
import { fsReadPreviewURL } from "@/lib/fs-preview";
import MediaViewer from "./MediaViewer";

afterEach(() => {
    vi.mocked(ReadFile).mockReset();
    vi.mocked(fsReadPreviewURL).mockReset();
    vi.restoreAllMocks();
});

// The native <video>/<audio> loads the file from a signed URL, in the
// parts it needs. ReadFile, which would load all of it, is not used.
describe("<MediaViewer>", () => {
    it("renders <video src=...> with the preview URL and skips ReadFile", async () => {
        vi.mocked(fsReadPreviewURL).mockResolvedValueOnce(
            "https://platypus.example/api/v1/projects/p/agents/a/fs/read?path=%2Fx%2Fclip.mp4&exp=1&preview_token=t",
        );

        const { container } = render(
            <MediaViewer
                projectID="p"
                sessionHash="a"
                path="/x/clip.mp4"
                size={4}
                kind="video"
                mime="video/mp4"
            />,
        );

        await waitFor(() => {
            const v = container.querySelector("video");
            expect(v).not.toBeNull();
            expect(v?.getAttribute("src")).toBe(
                "https://platypus.example/api/v1/projects/p/agents/a/fs/read?path=%2Fx%2Fclip.mp4&exp=1&preview_token=t",
            );
            // Native preload="metadata" pulls just the file header so
            // duration / dimensions render without downloading the
            // whole payload — the Range pipeline does the rest as the
            // user seeks.
            expect(v?.getAttribute("preload")).toBe("metadata");
        });

        expect(ReadFile).not.toHaveBeenCalled();
        expect(fsReadPreviewURL).toHaveBeenCalledWith("p", "a", "/x/clip.mp4");
    });

    it("renders <audio src=...> with the preview URL", async () => {
        vi.mocked(fsReadPreviewURL).mockResolvedValueOnce(
            "https://platypus.example/api/v1/projects/p/agents/a/fs/read?path=%2Fsong.mp3&exp=1&preview_token=t",
        );

        const { container } = render(
            <MediaViewer
                projectID="p"
                sessionHash="a"
                path="/song.mp3"
                size={4}
                kind="audio"
                mime="audio/mpeg"
            />,
        );

        await waitFor(() => {
            const a = container.querySelector("audio");
            expect(a?.getAttribute("src")).toContain("preview_token=");
        });
        expect(ReadFile).not.toHaveBeenCalled();
    });

    it("surfaces a mint failure as a load error", async () => {
        vi.mocked(fsReadPreviewURL).mockRejectedValueOnce(new Error("mint failed"));

        const { findByText } = render(
            <MediaViewer
                projectID="p"
                sessionHash="a"
                path="/x.mp4"
                size={1}
                kind="video"
            />,
        );

        await findByText(/mint failed/i);
    });
});
