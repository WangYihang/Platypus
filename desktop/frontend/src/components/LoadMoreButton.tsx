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
        <div className="flex justify-center p-4">
            <Button variant="outline" size="sm" loading={loading} onClick={onClick} data-testid="load-more">
                {label}
            </Button>
        </div>
    );
}
