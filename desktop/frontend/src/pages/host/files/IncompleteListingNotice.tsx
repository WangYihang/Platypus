import { AlertTriangle, Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";

interface Props {
    // loaded is how many entries of the directory are in memory.
    loaded: number;
    // hasMore: the agent returned a cursor, so "Load more" can fetch
    // the next page. When false the listing is cut and the agent
    // cannot page (built before #409, or its sys-files-read is too
    // old), so there is nothing to load.
    hasMore: boolean;
    loadingMore: boolean;
    loadMoreError: string | null;
    onLoadMore: () => void;
}

// IncompleteListingNotice is shown above the listing whenever the
// loaded entries may not be the whole directory (#409). Search,
// sorting and selection run on the loaded entries only, so it says so
// rather than letting "No matches" or a sorted view read as the whole
// directory.
export default function IncompleteListingNotice({
    loaded,
    hasMore,
    loadingMore,
    loadMoreError,
    onLoadMore,
}: Props) {
    const count = loaded.toLocaleString("en-US");
    return (
        <div
            role="status"
            data-testid="files-incomplete-notice"
            className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs"
        >
            <AlertTriangle className="size-3.5 shrink-0 text-amber-600" />
            <div className="min-w-0 flex-1">
                <span className="font-medium">
                    {hasMore
                        ? `Showing the first ${count} entries; this directory has more.`
                        : `Showing the first ${count} entries; this directory may have more, but this agent cannot list past them. Upgrade the agent to see the rest.`}
                </span>{" "}
                <span className="text-muted-foreground">
                    Search, sorting and selection cover only the loaded entries.
                </span>
                {loadMoreError && (
                    <div className="mt-0.5 break-all text-red-500">
                        Could not load more: {loadMoreError}
                    </div>
                )}
            </div>
            {hasMore && (
                <Button
                    size="sm"
                    variant="outline"
                    className="h-6 px-2 text-xs"
                    onClick={onLoadMore}
                    disabled={loadingMore}
                    data-testid="files-load-more"
                >
                    {loadingMore && <Loader2 className="size-3 animate-spin" />}
                    {loadingMore ? "Loading…" : loadMoreError ? "Retry" : "Load more"}
                </Button>
            )}
        </div>
    );
}
