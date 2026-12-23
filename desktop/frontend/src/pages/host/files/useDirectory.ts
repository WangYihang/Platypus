import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";

import { ListDirBrowse, ListDirPage } from "@/platform/App.web";
import type { BrowsePage, BrowseSort, FileEntryDTO } from "@/platform/App.web";
import { useOnValueChange } from "../../../lib/useOnValueChange";
import { useBeforeRefresh } from "@/lib/refreshPage";
import { usePreference } from "../../../lib/preferences";
import { DRIVES } from "./paths";

// useDirectory wraps the file-listing RPC for a session. Remembers
// the last visited path in localStorage so reopening the tab lands
// the user where they were. Backed by react-query, so each page is
// cached per (session, path, view, position) — bouncing between
// directories and back is instant after the first visit, with a
// background refetch behind it.
//
// Directories come a page at a time (#414). How depends on the agent:
//
//   - "snapshot": the agent keeps a browse snapshot of the directory.
//     Pages are offsets into it, so there is a total, page jumps, and
//     sort / search (`view`) cover the whole directory on the agent.
//     The snapshot id is carried between requests; Refresh drops it so
//     the agent reads the directory again. `takenAt` says when.
//   - "fsorder": the directory is over the agent's snapshot caps. Pages
//     come in filesystem order by offset: previous / next only, no
//     total, no sort or search.
//   - "cursor": the agent (or its sys-files-read) has no snapshots
//     (#409 paging). Name-order cursors give previous / next only, no
//     total; sort and search are applied by the caller to the page.
//
// Why a custom localStorage key instead of `lib/preferences`? The
// path is per-session-hash; the typed registry's keys are global,
// and adding a Map<sessionHash, path> there would just move the
// complexity. Sticking with the existing key keeps the diff
// surgical.

const LAST_DIR_KEY = (sessionHash: string) => `platypus:lastDir:${sessionHash}`;

export const FILE_PAGE_SIZES = [100, 200, 500] as const;
export type FilePageSize = (typeof FILE_PAGE_SIZES)[number];

export type PagingMode = "snapshot" | "fsorder" | "cursor";

// DirectoryView is what the agent sorts and filters by in snapshot
// mode.
export interface DirectoryView {
    sort: BrowseSort;
    desc: boolean;
    dirsFirst: boolean;
    hideHidden: boolean;
    q: string;
}

// Position is where in the listing the current page is: an offset
// (snapshot / fsorder) or a cursor plus the cursors of the pages
// before it (cursor mode, for Previous).
interface Position {
    offset: number;
    cursor: string;
    back: string[];
}

const START: Position = { offset: 0, cursor: "", back: [] };

export interface DirectoryPaging {
    mode: PagingMode;
    // pageIndex is 0-based.
    pageIndex: number;
    // pageCount and total are null when the mode has no total.
    pageCount: number | null;
    total: number | null;
    dirTotal: number | null;
    pageSize: FilePageSize;
    setPageSize: (n: FilePageSize) => void;
    canPrev: boolean;
    canNext: boolean;
    first: () => void;
    prev: () => void;
    next: () => void;
    last: () => void;
    // goTo jumps to a 0-based page (snapshot mode only).
    goTo: (pageIndex: number) => void;
    takenAt: number | null;
    // complete: provably the last page (cursor mode: false also when an
    // agent that cannot page may have cut the listing).
    complete: boolean;
    hasMore: boolean;
}

function readSavedPath(sessionHash: string, root: string): string {
    // A host with drives always starts at their list.
    if (root === DRIVES) return root;
    try {
        const saved = localStorage.getItem(LAST_DIR_KEY(sessionHash));
        if (saved) return saved;
    } catch {
        // localStorage may be unavailable in some embedded WebViews.
    }
    return root;
}

function writeSavedPath(sessionHash: string, path: string) {
    try {
        localStorage.setItem(LAST_DIR_KEY(sessionHash), path);
    } catch {
        // ignore
    }
}

// modeOf classifies a reply.
function modeOf(page: BrowsePage): PagingMode {
    if (!page.browse) return "cursor";
    return page.tooLarge ? "fsorder" : "snapshot";
}

// cursorPage adapts a #409 cursor page to the BrowsePage shape.
async function cursorPage(
    projectID: string,
    sessionHash: string,
    path: string,
    cursor: string,
    limit: number,
): Promise<BrowsePage> {
    const p = await ListDirPage(projectID, sessionHash, path, cursor, limit);
    return {
        ...p,
        browse: false,
        snapshot: "",
        total: null,
        dirTotal: null,
        offset: 0,
        hasMore: p.nextCursor !== "",
        takenAt: null,
        tooLarge: false,
    };
}

function pageCountOf(total: number | null, pageSize: number): number | null {
    if (total === null) return null;
    return Math.max(1, Math.ceil(total / pageSize));
}

// pageIndexOf is the 0-based index of the page at pos.
function pageIndexOf(mode: PagingMode, pos: Position, pageSize: number): number {
    if (mode === "cursor") return pos.back.length;
    return Math.floor(pos.offset / pageSize);
}

// The query key's position-and-view part. In cursor mode the agent
// ignores the view, so it is left out: changing sort or search there
// must not refetch (or reset) the page.
function pagePart(mode: PagingMode, view: DirectoryView, pos: Position, pageSize: number) {
    if (mode === "cursor") return ["cursor", pageSize, pos.cursor] as const;
    if (mode === "fsorder") return ["fsorder", pageSize, pos.offset] as const;
    return ["snapshot", pageSize, pos.offset, view.sort, view.desc, view.dirsFirst, view.hideHidden, view.q] as const;
}

export function useDirectory(
    projectID: string,
    sessionHash: string,
    view: DirectoryView,
    // Where to start instead of the directory last open.
    startAt?: string,
    enabled = true,
    root = "/",
) {
    const queryClient = useQueryClient();
    const [path, setPath] = useState<string>(() => startAt ?? readSavedPath(sessionHash, root));
    // Per-session navigation history: a back stack of paths the user
    // has visited and a forward stack populated when they go back.
    // Modelled on a browser tab — clicking on a directory truncates
    // the forward stack, the toolbar's < / > buttons pop between
    // them. Reset when the session changes (see below) so the history
    // doesn't bleed between hosts.
    const [history, setHistory] = useState<{ back: string[]; forward: string[] }>({
        back: [],
        forward: [],
    });
    const [pageSize, setPageSizePref] = usePreference("ui.files.pageSize");
    const [pos, setPos] = useState<Position>(START);
    // The mode the agent answered with for this path; a new path
    // starts by asking for a snapshot.
    const [mode, setMode] = useState<PagingMode>("snapshot");
    // The snapshot id of the current path, carried between pages and
    // dropped by reload() so the agent rebuilds it.
    const snapshotRef = useRef<{ path: string; id: string }>({ path: "", id: "" });

    // Mirror `path` into a ref so back() / forward() and fetchPage can read
    // `currentPathRef.current` without re-creating the closures on
    // every state change.
    const currentPathRef = useRef(path);
    useEffect(() => {
        currentPathRef.current = path;
    }, [path]);

    const dirKey = useMemo(
        () => ["directory", projectID, sessionHash, path] as const,
        [projectID, sessionHash, path],
    );
    const queryKey = [...dirKey, ...pagePart(mode, view, pos, pageSize)];

    // fetchPage loads the current page. It also carries the snapshot id
    // forward, and follows the agent into the mode it answered with:
    // the reply that reveals a new mode is already that mode's first
    // page, so it seeds that cache entry rather than being fetched
    // again. Done here, after the request, rather than in an effect
    // that would watch `data` and set state from it.
    const fetchPage = useCallback(async (): Promise<BrowsePage> => {
        if (mode === "cursor" && pos.cursor) {
            return cursorPage(projectID, sessionHash, path, pos.cursor, pageSize);
        }
        const snap = snapshotRef.current;
        const page = await ListDirBrowse(projectID, sessionHash, path, {
            snapshot: mode === "snapshot" && snap.path === path ? snap.id : "",
            offset: pos.offset,
            limit: pageSize,
            fsOrder: mode === "fsorder",
            ...(mode === "snapshot" ? view : {}),
        });
        if (page.browse && page.snapshot) snapshotRef.current = { path, id: page.snapshot };
        const answered = modeOf(page);
        // Only while the user is still on this directory: a new one
        // starts from snapshot mode on its own.
        if (answered !== mode && currentPathRef.current === path) {
            if (pos.offset === 0) {
                queryClient.setQueryData([...dirKey, ...pagePart(answered, view, START, pageSize)], page);
            }
            setMode(answered);
            setPos(START);
        }
        return page;
    }, [mode, pos, projectID, sessionHash, path, pageSize, view, queryClient, dirKey]);

    const { data: page, isFetching, error } = useQuery({
        queryKey,
        queryFn: fetchPage,
        // The drives come with the host's facts, see DriveList.
        enabled: enabled && path !== DRIVES,
        // The directory contents are scoped to a live session — once
        // we leave, the cache value goes stale instantly. Keep the
        // entry around briefly so a quick "Up → re-cd same dir"
        // round-trip feels instant.
        staleTime: 5_000,
        // Keep the previous page (or directory) rendered while the next
        // one loads, instead of blanking the listing on every request.
        placeholderData: keepPreviousData,
    });

    // The page before stays there until the next one comes.
    const data = path === DRIVES ? undefined : page;

    useEffect(() => {
        if (data) writeSavedPath(sessionHash, path);
    }, [data, sessionHash, path]);

    // A new directory, view or page size starts at the first page; a
    // new directory also asks for a snapshot again.
    useOnValueChange(path, () => {
        setPos(START);
        setMode("snapshot");
    });
    const viewKey = `${view.sort}|${view.desc}|${view.dirsFirst}|${view.hideHidden}|${view.q}|${pageSize}`;
    useOnValueChange(viewKey, () => {
        if (mode !== "cursor") setPos(START);
    });

    const cd = useCallback((targetPath: string) => {
        setPath((prev) => {
            if (prev === targetPath) return prev;
            // Forward-truncate: a fresh `cd` always starts a new
            // branch in the history tree, just like a browser
            // navigation invalidates the forward stack.
            setHistory((h) => ({ back: [...h.back, prev], forward: [] }));
            return targetPath;
        });
    }, []);

    const back = useCallback(() => {
        setHistory((h) => {
            if (h.back.length === 0) return h;
            const target = h.back[h.back.length - 1];
            setPath(target);
            // Push the *current* path onto the forward stack so the
            // forward arrow returns the user to where they were.
            return {
                back: h.back.slice(0, -1),
                forward: [...h.forward, currentPathRef.current],
            };
        });
    }, []);

    const forward = useCallback(() => {
        setHistory((h) => {
            if (h.forward.length === 0) return h;
            const target = h.forward[h.forward.length - 1];
            setPath(target);
            return {
                back: [...h.back, currentPathRef.current],
                forward: h.forward.slice(0, -1),
            };
        });
    }, []);

    // reload re-reads the directory: the snapshot is dropped so the
    // agent builds a fresh one (a directory that was too large is
    // tried again), and every cached page of the path is refetched.
    const dropSnapshot = useCallback(() => {
        snapshotRef.current = { path: "", id: "" };
        if (mode === "fsorder") {
            setMode("snapshot");
            setPos(START);
        }
    }, [mode]);
    useBeforeRefresh(dropSnapshot);
    const reload = useCallback(() => {
        if (path === DRIVES) return;
        dropSnapshot();
        void queryClient.invalidateQueries({ queryKey: dirKey });
    }, [path, dropSnapshot, queryClient, dirKey]);

    // Reset the path when the session changes — switching hosts
    // shouldn't carry a stale `/var/log` over from the previous one.
    // Adjusted during render rather than from an effect, so the first
    // paint after the switch already shows the new host's path.
    useOnValueChange(sessionHash, (next) => {
        setPath(readSavedPath(next, root));
        setHistory({ back: [], forward: [] });
    });

    const paging = usePaging(mode, pos, setPos, data, pageSize, setPageSizePref);

    const errorString =
        error == null ? null : String(error instanceof Error ? error.message : error);
    const entries = data?.entries ?? EMPTY;

    // Memoised as a whole: every consumer puts the returned object, or
    // something derived from it, into a dependency array.
    return useMemo(
        () => ({
            path,
            entries,
            paging,
            loading: isFetching,
            error: errorString,
            cd,
            back,
            forward,
            canBack: history.back.length > 0,
            canForward: history.forward.length > 0,
            reload,
        }),
        [
            path,
            entries,
            paging,
            isFetching,
            errorString,
            cd,
            back,
            forward,
            history.back.length,
            history.forward.length,
            reload,
        ],
    );
}

const EMPTY: FileEntryDTO[] = [];

// usePaging derives the pagination state and moves of the current
// page.
function usePaging(
    mode: PagingMode,
    pos: Position,
    setPos: (p: Position | ((p: Position) => Position)) => void,
    data: BrowsePage | undefined,
    pageSize: FilePageSize,
    setPageSize: (n: FilePageSize) => void,
): DirectoryPaging {
    const total = mode === "snapshot" ? (data?.total ?? null) : null;
    const pageCount = pageCountOf(total, pageSize);
    const pageIndex = pageIndexOf(mode, pos, pageSize);
    const nextCursor = data?.nextCursor ?? "";
    const hasMore = data?.hasMore ?? false;
    const canNext = mode === "cursor" ? nextCursor !== "" : hasMore;

    const goTo = useCallback(
        (index: number) => {
            const lastIndex = pageCount === null ? index : pageCount - 1;
            setPos({ ...START, offset: Math.max(0, Math.min(index, lastIndex)) * pageSize });
        },
        [pageCount, pageSize, setPos],
    );
    const next = useCallback(() => {
        if (mode === "cursor") {
            setPos((p) => ({ offset: 0, cursor: nextCursor, back: [...p.back, p.cursor] }));
        } else {
            setPos((p) => ({ ...START, offset: p.offset + pageSize }));
        }
    }, [mode, nextCursor, pageSize, setPos]);
    const prev = useCallback(() => {
        setPos((p) => {
            if (mode !== "cursor") return { ...START, offset: Math.max(0, p.offset - pageSize) };
            if (p.back.length === 0) return p;
            return { offset: 0, cursor: p.back[p.back.length - 1], back: p.back.slice(0, -1) };
        });
    }, [mode, pageSize, setPos]);
    const first = useCallback(() => setPos(START), [setPos]);
    const last = useCallback(() => {
        if (pageCount !== null) goTo(pageCount - 1);
    }, [goTo, pageCount]);

    return useMemo(
        () => ({
            mode,
            pageIndex,
            pageCount,
            total,
            dirTotal: mode === "snapshot" ? (data?.dirTotal ?? null) : null,
            pageSize,
            setPageSize,
            canPrev: pageIndex > 0,
            canNext,
            first,
            prev,
            next,
            last,
            goTo,
            takenAt: mode === "snapshot" ? (data?.takenAt ?? null) : null,
            complete: data ? data.complete && !canNext : true,
            hasMore: canNext,
        }),
        [mode, pageIndex, pageCount, total, data, pageSize, setPageSize, canNext, first, prev, next, last, goTo],
    );
}
