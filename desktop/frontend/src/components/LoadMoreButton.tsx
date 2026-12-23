import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

// LoadMoreButton is the footer of a paged list: it fetches (or shows)
// the next page. Render it only while there is one.
export default function LoadMoreButton({
    loading,
    onClick,
    label,
}: {
    loading?: boolean;
    onClick: () => void;
    label?: string;
}) {
    const t = useT();
    return (
        <div className="flex justify-center p-4">
            <Button variant="outline" size="sm" loading={loading} onClick={onClick} data-testid="load-more">
                {label ?? t("common:loadMore")}
            </Button>
        </div>
    );
}
