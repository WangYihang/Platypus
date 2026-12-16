import { useTranslation } from "react-i18next";
import { ChevronFirst, ChevronLeft, ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { FINDINGS_PAGE_SIZES, type FindingsPageSize, type FindingsPager } from "./useFindingsPager";

// FindingsPagination is the page bar under the findings table, laid
// out like the file browser's: first / previous / next, "page N" (of
// M when the total is exact), the total (shown as "10000+" past the
// count cap) and the page size.
export default function FindingsPagination({ pager }: { pager: FindingsPager }) {
    const { t } = useTranslation("security");
    if (pager.total === 0 && pager.pageNumber === 1) return null;
    const label =
        pager.pageCount === null
            ? t("pagination.page", { page: pager.pageNumber })
            : t("pagination.pageOfTotal", { page: pager.pageNumber, total: pager.pageCount });
    return (
        <nav
            aria-label={t("pagination.label")}
            data-testid="findings-pagination"
            className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs"
        >
            <div className="flex items-center gap-0.5">
                <PageButton label={t("pagination.first")} disabled={!pager.canPrev} onClick={pager.first}>
                    <ChevronFirst className="size-3.5" />
                </PageButton>
                <PageButton label={t("pagination.prev")} disabled={!pager.canPrev} onClick={pager.prev}>
                    <ChevronLeft className="size-3.5" />
                </PageButton>
                <span className="px-1 tabular-nums" data-testid="findings-page-label">
                    {label}
                </span>
                <PageButton label={t("pagination.next")} disabled={!pager.canNext} onClick={pager.next}>
                    <ChevronRight className="size-3.5" />
                </PageButton>
            </div>
            <span className="tabular-nums text-muted-foreground" data-testid="findings-total">
                {pager.totalCapped
                    ? t("page.totalCountCapped", { count: pager.total })
                    : t("page.totalCount", { count: pager.total })}
            </span>
            <label className="flex items-center gap-1 text-muted-foreground">
                {t("pagination.pageSize")}
                <select
                    data-testid="findings-page-size"
                    className="h-6 rounded border bg-background px-1 text-xs text-foreground"
                    value={pager.pageSize}
                    onChange={(e) => pager.setPageSize(Number(e.target.value) as FindingsPageSize)}
                >
                    {FINDINGS_PAGE_SIZES.map((n) => (
                        <option key={n} value={n}>
                            {n}
                        </option>
                    ))}
                </select>
            </label>
        </nav>
    );
}

function PageButton({
    label,
    disabled,
    onClick,
    children,
}: {
    label: string;
    disabled: boolean;
    onClick: () => void;
    children: React.ReactNode;
}) {
    return (
        <Button
            size="sm"
            variant="ghost"
            className="h-6 w-6 p-0"
            aria-label={label}
            title={label}
            disabled={disabled}
            onClick={onClick}
        >
            {children}
        </Button>
    );
}
