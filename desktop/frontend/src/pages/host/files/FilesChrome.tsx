import { useCallback, useImperativeHandle, useRef, useState } from "react";
import { useOnValueChange } from "@/lib/useOnValueChange";
import {
    ArrowDown,
    ArrowLeft,
    ArrowRight,
    ArrowUp,
    ArrowUpDown,
    ChevronUp,
    Eye,
    EyeOff,
    LayoutGrid,
    LayoutList,
    Map as MapIcon,
    Pencil,
    Rows2,
    Rows3,
    Search,
    SlidersHorizontal,
    Trash2,
    X,
} from "lucide-react";
import type { SortingState } from "@tanstack/react-table";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
    DropdownMenu,
    DropdownMenuCheckboxItem,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuLabel,
    DropdownMenuSeparator,
    DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
    Popover,
    PopoverContent,
    PopoverTrigger,
} from "@/components/ui/popover";

import Crumb from "./Crumb";
import { normalizePath } from "./paths";
import { quickPathsForHost } from "./quickPaths";
import type { FileSortId } from "./sortEntries";
import { trashRootFor } from "./trash";
import CheckboxLabel from "@/components/CheckboxLabel";
import { type TextKey, useT } from "@/i18n";

interface Props {
    crumbs: Array<{ path: string; label: string }>;
    currentPath: string;
    canGoUp: boolean;
    onGoUp: () => void;
    canBack: boolean;
    canForward: boolean;
    onBack: () => void;
    onForward: () => void;
    onCd: (path: string) => void;
    statusText: string;
    quickPaths: ReturnType<typeof quickPathsForHost>;
    viewMode: "list" | "grid";
    setViewMode: (m: "list" | "grid") => void;
    density: "compact" | "comfortable";
    setDensity: (d: "compact" | "comfortable") => void;
    showHidden: boolean;
    setShowHidden: (next: boolean) => void;
    foldersFirst: boolean;
    setFoldersFirst: (next: boolean) => void;
    useTrash: boolean;
    setUseTrash: (next: boolean) => void;
    sorting: SortingState;
    setSorting: (next: SortingState) => void;
    filter: string;
    setFilter: (s: string) => void;
    // Imperative handle for the two things the parent's keyboard
    // shortcuts need to *do* here — see FilesChromeHandle.
    handleRef?: React.Ref<FilesChromeHandle>;
}

interface SortOption {
    id: FileSortId;
    label: TextKey;
    ascLabel: TextKey;
    descLabel: TextKey;
}

const SORT_OPTIONS: SortOption[] = [
    { id: "name", label: "files:column.name", ascLabel: "files:sort.nameAsc", descLabel: "files:sort.nameDesc" },
    { id: "size", label: "files:column.size", ascLabel: "files:sort.sizeAsc", descLabel: "files:sort.sizeDesc" },
    { id: "modTimeUnix", label: "files:column.modified", ascLabel: "files:sort.timeAsc", descLabel: "files:sort.timeDesc" },
    { id: "type", label: "files:column.type", ascLabel: "files:sort.foldersFirst", descLabel: "files:sort.filesFirst" },
];

/**
 * What the file browser's keyboard shortcuts need the chrome to do.
 *
 * These are actions, not state, and expressing them as actions is the
 * point: they used to be numbers the parent incremented, which the
 * chrome watched with an effect. A counter cannot say "do this now"
 * without also being a value, so the child needed a `=== 0` guard to
 * ignore the first render, and the effect that read the current path
 * had to depend on it — re-firing on navigation.
 */
export interface FilesChromeHandle {
    openPathInput: () => void;
    focusFilter: () => void;
}

export default function FilesChrome({
    crumbs,
    currentPath,
    canGoUp,
    onGoUp,
    canBack,
    canForward,
    onBack,
    onForward,
    onCd,
    statusText,
    quickPaths,
    viewMode,
    setViewMode,
    density,
    setDensity,
    showHidden,
    setShowHidden,
    foldersFirst,
    setFoldersFirst,
    useTrash,
    setUseTrash,
    sorting,
    setSorting,
    filter,
    setFilter,
    handleRef,
}: Props) {
    const t = useT();
    const head = sorting[0];
    const activeSortId = (head?.id as FileSortId | undefined) ?? "name";
    const activeDesc = !!head?.desc;
    const activeOption = SORT_OPTIONS.find((o) => o.id === activeSortId) ?? SORT_OPTIONS[0];

    // Path-input mode: replaces the breadcrumb with an editable input
    // (Cmd+L / click-the-pencil). Submitting cd's; Escape cancels.
    const trash = trashRootFor(currentPath);
    const [pathInputOpen, setPathInputOpen] = useState(false);
    const [pathInputValue, setPathInputValue] = useState(currentPath);
    const pathInputRef = useRef<HTMLInputElement | null>(null);

    // Cmd+L / the pencil button ask for this by calling it. It used to
    // arrive as a counter prop the parent incremented, watched by an
    // effect — which meant the "command" was a value change, and the
    // effect had to list currentPath as a dependency to read it. So
    // navigating while the input was open re-ran the whole thing and
    // overwrote whatever the operator was typing.
    const openPathInput = useCallback(() => {
        setPathInputOpen(true);
        setPathInputValue(currentPath);
        // Defer focus until React commits the input to the DOM.
        queueMicrotask(() => {
            pathInputRef.current?.focus();
            pathInputRef.current?.select();
        });
    }, [currentPath]);

    // Sync the input with the live path when it's not being edited
    // (the user clicks a breadcrumb or hits Back, the input should
    // reflect the new location next time it opens).
    useOnValueChange(currentPath, (next) => {
        if (!pathInputOpen) setPathInputValue(next);
    });

    // Cmd+F.
    const filterRef = useRef<HTMLInputElement | null>(null);
    const focusFilter = useCallback(() => {
        queueMicrotask(() => {
            filterRef.current?.focus();
            filterRef.current?.select();
        });
    }, []);

    useImperativeHandle(handleRef, () => ({ openPathInput, focusFilter }), [
        openPathInput,
        focusFilter,
    ]);

    function chooseSort(id: FileSortId) {
        if (activeSortId === id) {
            setSorting([{ id, desc: !activeDesc }]);
        } else {
            setSorting([{ id, desc: false }]);
        }
    }

    function commitPath() {
        const trimmed = pathInputValue.trim();
        if (!trimmed) {
            setPathInputOpen(false);
            return;
        }
        onCd(normalizePath(trimmed));
        setPathInputOpen(false);
    }

    return (
        <div data-testid="files-chrome" className="flex items-center gap-2">
            <div
                data-testid="files-breadcrumb-row"
                className="flex min-w-0 flex-1 items-center gap-1"
            >
                <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    onClick={onBack}
                    disabled={!canBack}
                    aria-label={t("common:actions.back")}
                    title={t("files:nav.back")}
                    data-testid="files-back"
                >
                    <ArrowLeft className="size-3.5" />
                </Button>
                <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    onClick={onForward}
                    disabled={!canForward}
                    aria-label={t("files:nav.forward")}
                    title={t("files:nav.forwardHint")}
                    data-testid="files-forward"
                >
                    <ArrowRight className="size-3.5" />
                </Button>
                <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    onClick={onGoUp}
                    disabled={!canGoUp}
                    title={t("files:nav.up")}
                >
                    <ChevronUp className="size-3.5" />
                </Button>

                {pathInputOpen ? (
                    <form
                        className="flex min-w-0 flex-1 items-center gap-1"
                        onSubmit={(e) => {
                            e.preventDefault();
                            commitPath();
                        }}
                    >
                        <Input
                            ref={pathInputRef}
                            value={pathInputValue}
                            onChange={(e) => setPathInputValue(e.target.value)}
                            onBlur={() => setPathInputOpen(false)}
                            onKeyDown={(e) => {
                                if (e.key === "Escape") {
                                    e.preventDefault();
                                    setPathInputOpen(false);
                                }
                            }}
                            placeholder="/path/to/dir"
                            aria-label={t("files:nav.goToPath")}
                            className="h-7 min-w-0 flex-1 font-mono text-xs"
                            data-testid="files-path-input"
                        />
                    </form>
                ) : (
                    <div
                        className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto"
                    >
                        {crumbs.map((c, idx) => {
                            const showSep = idx > 1; // the root ends with its own
                            return (
                                <div key={c.path} className="flex items-center gap-1">
                                    {showSep && (
                                        <span className="text-muted-foreground">/</span>
                                    )}
                                    <Crumb
                                        path={c.path}
                                        label={c.label}
                                        onClick={() => onCd(c.path)}
                                        isLast={idx === crumbs.length - 1}
                                    />
                                </div>
                            );
                        })}
                        <Button
                            type="button"
                            variant="ghost"
                            size="icon-sm"
                            aria-label={t("files:nav.editPath")}
                            title={t("files:nav.editPathHint")}
                            onClick={() => {
                                setPathInputValue(currentPath);
                                setPathInputOpen(true);
                                queueMicrotask(() => {
                                    pathInputRef.current?.focus();
                                    pathInputRef.current?.select();
                                });
                            }}
                            data-testid="files-edit-path"
                        >
                            <Pencil className="size-3" />
                        </Button>
                    </div>
                )}
            </div>

            {/* Inline filter — narrows the visible listing by a
                case-insensitive substring of the entry name. Cmd+F
                pops focus into the field via filterFocusSignal. */}
            <div className="relative hidden md:block">
                <Search className="pointer-events-none absolute left-2 top-1/2 size-3 -translate-y-1/2 text-muted-foreground" />
                <Input
                    ref={filterRef}
                    value={filter}
                    onChange={(e) => setFilter(e.target.value)}
                    onKeyDown={(e) => {
                        if (e.key === "Escape") setFilter("");
                    }}
                    placeholder={t("files:filter.placeholder")}
                    aria-label={t("files:filter.label")}
                    className="h-7 w-40 pl-7 pr-6 text-xs"
                    data-testid="files-filter"
                />
                {filter && (
                    <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        onClick={() => setFilter("")}
                        aria-label={t("files:actions.clearFilter")}
                        className="absolute top-1/2 right-0.5 -translate-y-1/2"
                    >
                        <X className="size-3" />
                    </Button>
                )}
            </div>

            <span
                data-testid="files-status"
                className="hidden whitespace-nowrap text-xs text-muted-foreground sm:inline"
            >
                {statusText}
            </span>

            {quickPaths && quickPaths.length > 0 && (
                <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                        <Button
                            type="button"
                            size="icon-sm"
                            variant="ghost"
                            aria-label={t("files:nav.common")}
                            title={t("files:nav.common")}
                            data-testid="files-goto"
                        >
                            <MapIcon className="size-3.5" />
                        </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="min-w-[180px]">
                        <DropdownMenuLabel>{t("files:nav.goTo")}</DropdownMenuLabel>
                        <DropdownMenuSeparator />
                        {quickPaths.map((p) => (
                            <DropdownMenuItem
                                key={p.path}
                                onSelect={() => onCd(p.path)}
                                title={p.title}
                                className="font-mono text-xs"
                            >
                                {p.label}
                                <span className="ml-auto text-xs text-muted-foreground">
                                    {p.path}
                                </span>
                            </DropdownMenuItem>
                        ))}
                    </DropdownMenuContent>
                </DropdownMenu>
            )}

            <DropdownMenu>
                <DropdownMenuTrigger asChild>
                    <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t("files:sort.by", { by: t(activeOption.label) })}
                        title={t("files:sort.hint", {
                            by: t(activeOption.label),
                            order: t(activeDesc ? activeOption.descLabel : activeOption.ascLabel),
                        })}
                        data-testid="files-sort"
                    >
                        {activeDesc ? (
                            <ArrowDown className="size-3.5" />
                        ) : head ? (
                            <ArrowUp className="size-3.5" />
                        ) : (
                            <ArrowUpDown className="size-3.5" />
                        )}
                    </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-[200px]">
                    <DropdownMenuLabel>{t("common:table.sortBy")}</DropdownMenuLabel>
                    <DropdownMenuSeparator />
                    {SORT_OPTIONS.map((opt) => {
                        const active = activeSortId === opt.id;
                        return (
                            <DropdownMenuItem
                                key={opt.id}
                                onSelect={() => chooseSort(opt.id)}
                                className="text-xs"
                            >
                                <span className={active ? "font-medium" : undefined}>
                                    {t(opt.label)}
                                </span>
                                {active && (
                                    <span className="ml-auto inline-flex items-center gap-1 text-xs text-muted-foreground">
                                        {t(activeDesc ? opt.descLabel : opt.ascLabel)}
                                        {activeDesc ? (
                                            <ArrowDown className="size-3" />
                                        ) : (
                                            <ArrowUp className="size-3" />
                                        )}
                                    </span>
                                )}
                            </DropdownMenuItem>
                        );
                    })}
                    <DropdownMenuSeparator />
                    <DropdownMenuCheckboxItem
                        checked={activeDesc}
                        onCheckedChange={(checked) =>
                            setSorting([{ id: activeSortId, desc: !!checked }])
                        }
                        className="text-xs"
                    >
                        {t("files:sort.reverse")}
                    </DropdownMenuCheckboxItem>
                    <DropdownMenuCheckboxItem
                        checked={foldersFirst}
                        onCheckedChange={(checked) => setFoldersFirst(!!checked)}
                        className="text-xs"
                    >
                        {t("files:sort.foldersFirst")}
                    </DropdownMenuCheckboxItem>
                </DropdownMenuContent>
            </DropdownMenu>

            <Button
                type="button"
                size="icon-sm"
                variant={showHidden ? "secondary" : "ghost"}
                aria-label={t(showHidden ? "files:view.hideHidden" : "files:view.showHidden")}
                aria-pressed={showHidden}
                title={t(showHidden ? "files:view.hideHidden" : "files:view.showHidden")}
                onClick={() => setShowHidden(!showHidden)}
                data-testid="files-toggle-hidden"
            >
                {showHidden ? (
                    <Eye className="size-3.5" />
                ) : (
                    <EyeOff className="size-3.5" />
                )}
            </Button>

            <div
                className="flex items-center rounded-md border"
                data-testid="files-view-toggle"
            >
                <Button
                    type="button"
                    size="icon-sm"
                    variant={viewMode === "list" ? "secondary" : "ghost"}
                    aria-label={t("files:view.list")}
                    aria-pressed={viewMode === "list"}
                    title={t("files:view.list")}
                    onClick={() => setViewMode("list")}
                >
                    <LayoutList className="size-3.5" />
                </Button>
                <Button
                    type="button"
                    size="icon-sm"
                    variant={viewMode === "grid" ? "secondary" : "ghost"}
                    aria-label={t("files:view.grid")}
                    aria-pressed={viewMode === "grid"}
                    title={t("files:view.grid")}
                    onClick={() => setViewMode("grid")}
                >
                    <LayoutGrid className="size-3.5" />
                </Button>
            </div>

            <Popover>
                <PopoverTrigger asChild>
                    <Button
                        type="button"
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t("files:view.options")}
                        title={t("files:view.options")}
                        data-testid="files-view"
                    >
                        <SlidersHorizontal className="size-3.5" />
                    </Button>
                </PopoverTrigger>
                <PopoverContent
                    align="end"
                    className="w-auto min-w-[220px] p-3"
                >
                    <div className="flex flex-col gap-3 text-xs">
                        <div className="flex flex-col gap-1.5">
                            <span className="text-xs font-medium uppercase tracking-wider text-muted-foreground">
                                {t("files:view.density")}
                            </span>
                            <div className="flex items-center rounded-md border">
                                <Button
                                    type="button"
                                    size="icon-sm"
                                    variant={density === "compact" ? "secondary" : "ghost"}
                                    aria-label={t("files:view.compact")}
                                    aria-pressed={density === "compact"}
                                    onClick={() => setDensity("compact")}
                                    title={t("files:view.compactRows")}
                                >
                                    <Rows3 className="size-3.5" />
                                </Button>
                                <Button
                                    type="button"
                                    size="icon-sm"
                                    variant={density === "comfortable" ? "secondary" : "ghost"}
                                    aria-label={t("files:view.comfortable")}
                                    aria-pressed={density === "comfortable"}
                                    onClick={() => setDensity("comfortable")}
                                    title={t("files:view.comfortableRows")}
                                >
                                    <Rows2 className="size-3.5" />
                                </Button>
                            </div>
                        </div>

                        <div className="flex flex-col gap-1.5">
                            <span className="text-xs font-medium uppercase tracking-wider text-muted-foreground">
                                {t("files:view.behaviour")}
                            </span>
                            <CheckboxLabel checked={useTrash} onChange={setUseTrash}>
                                <span className="flex-1">
                                    <span className="inline-flex items-center gap-1 font-medium">
                                        <Trash2 className="size-3" />
                                        {t("files:view.trash")}
                                    </span>
                                    <span className="block text-xs text-muted-foreground">
                                        {t(trash.startsWith("/tmp/") ? "files:view.trashHint" : "files:view.trashHintDrive", { trash })}
                                    </span>
                                </span>
                            </CheckboxLabel>
                        </div>
                    </div>
                </PopoverContent>
            </Popover>
        </div>
    );
}
