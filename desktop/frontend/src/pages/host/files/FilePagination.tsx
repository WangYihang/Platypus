import { useState } from "react";
import { useT } from "@/i18n";
import dayjs from "dayjs";
import {
    AlertTriangle,
    ChevronFirst,
    ChevronLast,
    ChevronLeft,
    ChevronRight,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { useOnValueChange } from "../../../lib/useOnValueChange";
import { FILE_PAGE_SIZES, type DirectoryPaging, type FilePageSize } from "./useDirectory";

interface Props {
    paging: DirectoryPaging;
}

// FilePagination is the page bar under the file listing (#414).
//
// With a browse snapshot it offers first / previous / next / last, a
// page number to jump to, the page size, "page X of Y (N items)" and
// "as of hh:mm:ss", since the listing is a point-in-time
// view of the directory. A directory too large to snapshot, and an
// agent without snapshots, page forward and back only; the first says
// so here, the second through IncompleteListingNotice.
export default function FilePagination({ paging }: Props) {
    const t = useT();
    const snapshot = paging.mode === "snapshot";
    const page = paging.pageIndex + 1;
    return (
        <nav
            aria-label={t("files:pagination.label")}
            data-testid="files-pagination"
            className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs"
        >
            {paging.mode === "fsorder" && (
                <span
                    role="status"
                    data-testid="files-too-large"
                    className="flex items-center gap-1.5 text-warning"
                >
                    <AlertTriangle className="size-3.5 shrink-0" />
                    {t("files:pagination.tooLarge")}
                </span>
            )}
            <div className="flex items-center gap-0.5">
                <PageButton label={t("files:pagination.first")} disabled={!paging.canPrev} onClick={paging.first} testId="files-page-first">
                    <ChevronFirst className="size-3.5" />
                </PageButton>
                <PageButton label={t("files:pagination.prev")} disabled={!paging.canPrev} onClick={paging.prev} testId="files-page-prev">
                    <ChevronLeft className="size-3.5" />
                </PageButton>
                {snapshot && paging.pageCount !== null ? (
                    <PageJump page={page} pageCount={paging.pageCount} onJump={paging.goTo} />
                ) : (
                    <span className="px-1 tabular-nums" data-testid="files-page-label">
                        {t("files:pagination.page", { page })}
                    </span>
                )}
                <PageButton label={t("files:pagination.next")} disabled={!paging.canNext} onClick={paging.next} testId="files-page-next">
                    <ChevronRight className="size-3.5" />
                </PageButton>
                {snapshot && (
                    <PageButton
                        label={t("files:pagination.last")}
                        disabled={!paging.canNext}
                        onClick={paging.last}
                        testId="files-page-last"
                    >
                        <ChevronLast className="size-3.5" />
                    </PageButton>
                )}
            </div>
            {snapshot && paging.total !== null && (
                <span className="tabular-nums text-muted-foreground" data-testid="files-page-summary">
                    {t("files:pagination.pageOf", { page: fmt(page), pages: fmt(paging.pageCount ?? 1) })} (
                    {t("files:pagination.items", { count: paging.total, formatted: fmt(paging.total) })})
                </span>
            )}
            <label className="flex items-center gap-1 text-muted-foreground">
                {t("files:pagination.pageSize")}
                <select
                    data-testid="files-page-size"
                    className="h-6 rounded border bg-background px-1 text-xs text-foreground"
                    value={paging.pageSize}
                    onChange={(e) => paging.setPageSize(Number(e.target.value) as FilePageSize)}
                >
                    {FILE_PAGE_SIZES.map((n) => (
                        <option key={n} value={n}>
                            {n}
                        </option>
                    ))}
                </select>
            </label>
            {snapshot && paging.takenAt !== null && (
                <span className="ml-auto flex items-center gap-1 text-muted-foreground">
                    <span data-testid="files-taken-at" title={t("files:pagination.asOfHint")}>
                        {t("files:pagination.asOf", { time: dayjs(paging.takenAt).format("HH:mm:ss") })}
                    </span>
                </span>
            )}
        </nav>
    );
}

// fmt groups digits the way the rest of the file browser does.
function fmt(n: number): string {
    return n.toLocaleString("en-US");
}

function PageButton({
    label,
    disabled,
    onClick,
    testId,
    children,
}: {
    label: string;
    disabled: boolean;
    onClick: () => void;
    testId: string;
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
            data-testid={testId}
        >
            {children}
        </Button>
    );
}

// PageJump is the editable page number: type a page and press Enter
// (or leave the field) to go there.
function PageJump({
    page,
    pageCount,
    onJump,
}: {
    page: number;
    pageCount: number;
    onJump: (pageIndex: number) => void;
}) {
    const t = useT();
    const [draft, setDraft] = useState(String(page));
    useOnValueChange(page, (next) => setDraft(String(next)));
    const commit = () => {
        const n = Number.parseInt(draft, 10);
        if (Number.isNaN(n)) {
            setDraft(String(page));
            return;
        }
        const target = Math.min(Math.max(n, 1), pageCount);
        setDraft(String(target));
        if (target !== page) onJump(target - 1);
    };
    return (
        <input
            aria-label={t("files:pagination.jump")}
            data-testid="files-page-input"
            inputMode="numeric"
            className="h-6 w-12 rounded border bg-background px-1 text-center text-xs tabular-nums"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => {
                if (e.key === "Enter") commit();
            }}
        />
    );
}
