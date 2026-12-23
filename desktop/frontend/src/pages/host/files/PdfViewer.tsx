import { useState } from "react";
import { Document, Page, pdfjs } from "react-pdf";
import { ChevronLeft, ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useRemotePreviewURL } from "./remoteFile";
// Absolute import (rather than "./pdfWorkerSrc") so vitest's alias
// table can swap in a stub — vitest aliases only match against the
// import specifier as written, before relative-path resolution.
import workerSrc from "@/pages/host/files/pdfWorkerSrc";
import StateView from "@/components/StateView";
import { useT } from "@/i18n";

// react-pdf needs an explicit worker URL. The URL comes from a
// dedicated module so Vite can rewrite the `?url` import to the
// emitted asset path; doing it inline here would confuse vitest's
// import-analysis. Without a real URL pdfjs falls back to the
// in-thread "fake worker" path and fetches a 404, which is what
// produced "Setting up fake worker failed" in dev.
pdfjs.GlobalWorkerOptions.workerSrc = workerSrc;

interface Props {
    projectID: string;
    sessionHash: string;
    path: string;
}

export default function PdfViewer({ projectID, sessionHash, path }: Props) {
    const t = useT();
    const { url, error: loadError } = useRemotePreviewURL({
        projectID,
        sessionHash,
        path,
    });

    if (!url) return <StateView state="loading" what={t("files:theFile")} error={loadError} />;

    // Keyed on the url so page position and page count are discarded
    // when the document changes. They belong to one document, so the
    // component that owns them is identified by that document —
    // rather than an effect that reaches in and resets them whenever
    // the path prop moves.
    return <PdfDocument key={url} url={url} path={path} />;
}

function PdfDocument({ url, path }: { url: string; path: string }) {
    const t = useT();
    const [numPages, setNumPages] = useState(0);
    const [pageNumber, setPageNumber] = useState(1);
    const [renderError, setRenderError] = useState<string | null>(null);

    if (renderError) {
        return (
            <StateView state="error" what={t("files:pdf.document")} error={renderError} />
        );
    }

    return (
        <div className="flex h-full flex-col">
            <div className="flex items-center justify-between border-b px-3 py-2 text-sm">
                <div className="truncate font-mono">{path}</div>
                <div className="flex items-center gap-2">
                    {numPages > 0 && (
                        <>
                            <Button
                                type="button"
                                size="sm"
                                variant="ghost"
                                aria-label={t("files:pagination.prev")}
                                disabled={pageNumber <= 1}
                                onClick={() => setPageNumber((p) => Math.max(1, p - 1))}
                            >
                                <ChevronLeft className="size-3.5" />
                                {t("files:paged.prev")}
                            </Button>
                            <span className="text-xs textate-muted-foreground">
                                {t("files:pagination.pageOf", { page: pageNumber, pages: numPages })}
                            </span>
                            <Button
                                type="button"
                                size="sm"
                                variant="ghost"
                                aria-label={t("files:pagination.next")}
                                disabled={pageNumber >= numPages}
                                onClick={() =>
                                    setPageNumber((p) => Math.min(numPages, p + 1))
                                }
                            >
                                {t("files:paged.next")}
                                <ChevronRight className="size-3.5" />
                            </Button>
                        </>
                    )}
                </div>
            </div>
            <div className="flex flex-1 items-center justify-center overflow-auto bg-muted p-4">
                <Document
                    file={url}
                    onLoadSuccess={(info) => setNumPages(info.numPages)}
                    onLoadError={(err) =>
                        setRenderError(err instanceof Error ? err.message : String(err))
                    }
                    loading={
                        <StateView state="loading" what={t("files:pdf.page")} />
                    }
                >
                    <Page pageNumber={pageNumber} />
                </Document>
            </div>
        </div>
    );
}
