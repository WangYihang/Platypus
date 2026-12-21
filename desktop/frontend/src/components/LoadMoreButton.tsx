import { Loader2 } from "lucide-react";

import { space } from "@/layout/theme";
import { Button } from "@/components/ui/button";

// LoadMoreButton is the footer of a paged list: it fetches (or shows)
// the next page. Render it only while there is one.
export default function LoadMoreButton({
    loading,
    onClick,
    label = "Load more",
}: {
    loading?: boolean;
    onClick: () => void;
    label?: string;
}) {
    return (
        <div style={{ padding: space[4], display: "flex", justifyContent: "center" }}>
            <Button
                variant="outline"
                size="sm"
                disabled={loading}
                onClick={onClick}
                data-testid="load-more"
            >
                {loading && <Loader2 className="size-3.5 animate-spin" />}
                {label}
            </Button>
        </div>
    );
}
