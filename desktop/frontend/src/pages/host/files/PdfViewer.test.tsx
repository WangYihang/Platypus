import { fireEvent, screen, waitFor } from "@testing-library/react";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/platform/App.web", () => ({
    ReadFile: vi.fn(),
}));

vi.mock("@/lib/fs-preview", () => ({
    fsReadPreviewURL: vi.fn(),
}));

// Stub react-pdf so the test never has to touch pdfjs / canvas. The mock
// renders a page-N marker instead of the real glyphs but exposes the
// same `numPages` plumbing PdfViewer relies on. Captures every `file`
// prop value so tests can assert what kind of payload PdfViewer hands
// to the worker (regression for the ArrayBuffer-detached crash).
const fileProps: unknown[] = [];

vi.mock("react-pdf", () => {
    type DocProps = {
        file: unknown;
        onLoadSuccess?: (info: { numPages: number }) => void;
        onLoadError?: (err: unknown) => void;
        children?: React.ReactNode;
    };
    type PageProps = { pageNumber: number };

    const Document = ({ file, onLoadSuccess, onLoadError, children }: DocProps) => {
        fileProps.push(file);
        void Promise.resolve().then(() => {
            try {
                if (file == null) throw new Error("missing file");
                onLoadSuccess?.({ numPages: 3 });
            } catch (err) {
                onLoadError?.(err);
            }
        });
        return <div data-testid="pdf-document">{children}</div>;
    };
    const Page = ({ pageNumber }: PageProps) => (
        <div data-testid={`pdf-page-${pageNumber}`}>page-{pageNumber}</div>
    );
    const pdfjs = { GlobalWorkerOptions: { workerSrc: "" } };
    return { Document, Page, pdfjs };
});

import { ReadFile } from "@/platform/App.web";
import { fsReadPreviewURL } from "@/lib/fs-preview";
import PdfViewer from "./PdfViewer";

beforeEach(() => {
    fileProps.length = 0;
});

afterEach(() => {
    vi.mocked(ReadFile).mockReset();
    vi.mocked(fsReadPreviewURL).mockReset();
    vi.restoreAllMocks();
});

describe("<PdfViewer>", () => {
    it("sets pdfjs.GlobalWorkerOptions.workerSrc at module load", async () => {
        // Regression for the dev-mode "Setting up fake worker failed"
        // crash: importing PdfViewer must populate workerSrc with a
        // non-empty string. Under the vitest alias the value is the
        // stub URL rather than a real asset, but the assignment must
        // still happen — that's the contract the runtime relies on.
        const { pdfjs } = await import("react-pdf");
        await import("./PdfViewer");
        expect(pdfjs.GlobalWorkerOptions.workerSrc).toBeTruthy();
        expect(typeof pdfjs.GlobalWorkerOptions.workerSrc).toBe("string");
    });

    it("renders the first page once load succeeds", async () => {
        vi.mocked(fsReadPreviewURL).mockResolvedValueOnce("https://platypus.example/spec.pdf");

        render(
            <PdfViewer
                projectID="p"
                sessionHash="s"
                path="/tmp/spec.pdf"
            />,
        );

        await waitFor(() => {
            expect(screen.getByTestId("pdf-page-1")).toBeInTheDocument();
        });
    });

    it("paginates with next/prev controls bounded to numPages", async () => {
        vi.mocked(fsReadPreviewURL).mockResolvedValueOnce("https://platypus.example/spec.pdf");

        render(
            <PdfViewer
                projectID="p"
                sessionHash="s"
                path="/tmp/spec.pdf"
            />,
        );

        await waitFor(() => {
            // Wait for "Page 1 of 3" status to be visible.
            expect(screen.getByText(/page 1 of 3/i)).toBeInTheDocument();
        });

        fireEvent.click(screen.getByRole("button", { name: /next/i }));
        expect(screen.getByText(/page 2 of 3/i)).toBeInTheDocument();
        expect(screen.getByTestId("pdf-page-2")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /next/i }));
        expect(screen.getByText(/page 3 of 3/i)).toBeInTheDocument();

        // Clamp at the upper bound.
        fireEvent.click(screen.getByRole("button", { name: /next/i }));
        expect(screen.getByText(/page 3 of 3/i)).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: /prev/i }));
        expect(screen.getByText(/page 2 of 3/i)).toBeInTheDocument();
    });

    it("hands <Document> the preview URL and skips ReadFile", async () => {
        vi.mocked(fsReadPreviewURL).mockResolvedValueOnce(
            "https://platypus.example/api/v1/projects/p/agents/a/fs/read?path=%2Ftmp%2Fspec.pdf&exp=1&preview_token=t",
        );

        render(
            <PdfViewer
                projectID="p"
                sessionHash="a"
                path="/tmp/spec.pdf"
            />,
        );

        await waitFor(() => {
            expect(screen.getByTestId("pdf-page-1")).toBeInTheDocument();
        });

        const seen = fileProps.filter((f) => f != null);
        expect(seen.length).toBeGreaterThan(0);
        for (const f of seen) {
            expect(typeof f).toBe("string");
            expect(f as string).toMatch(/^https:/);
            expect(f as string).toContain("preview_token=");
        }

        expect(ReadFile).not.toHaveBeenCalled();
        expect(fsReadPreviewURL).toHaveBeenCalledWith("p", "a", "/tmp/spec.pdf");
    });

    it("surfaces a mint failure as a load error", async () => {
        vi.mocked(fsReadPreviewURL).mockRejectedValueOnce(new Error("mint failed"));

        render(
            <PdfViewer
                projectID="p"
                sessionHash="a"
                path="/tmp/spec.pdf"
            />,
        );

        await waitFor(() => {
            expect(screen.getByText(/mint failed/i)).toBeInTheDocument();
        });
    });
});
