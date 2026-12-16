import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";

import { ListDirPage } from "@wails/go/app/App";
import { useOnValueChange } from "../../../lib/useOnValueChange";
import type { FileEntryDTO } from "@wails/go/app/App";

// useDirectory wraps the file-listing RPC for a session. Remembers
// the last visited path in localStorage so reopening the tab lands
// the user where they were. Now backed by react-query so the
// listing is cached per `(sessionHash, path)` — bouncing between
// directories and back is instant after the first visit, with a
// background refetch behind it.
//
// Large directories come in pages (#409): the first page loads with
// the path, loadMore() appends the next one. `complete` is false while
// the loaded entries may not be the whole directory, either because
// there is a next page (hasMore) or because the agent cannot page and
// may have cut the listing (hasMore false).
//
// Why a custom localStorage key instead of `lib/preferences`? The
// path is per-session-hash; the typed registry's keys are global,
// and adding a Map<sessionHash, path> there would just move the
// complexity. Sticking with the existing key keeps the diff
// surgical.

const LAST_DIR_KEY = (sessionHash: string) => `platypus:lastDir:${sessionHash}`;

function readSavedPath(sessionHash: string, fallback: string): string {
    try {
        const saved = localStorage.getItem(LAST_DIR_KEY(sessionHash));
        if (saved) return saved;
    } catch {
        // localStorage may be unavailable in some embedded WebViews.
    }
    return fallback;
}

function writeSavedPath(sessionHash: string, path: string) {
    try {
        localStorage.setItem(LAST_DIR_KEY(sessionHash), path);
    } catch {
        // ignore
    }
}

export function useDirectory(projectID: string, sessionHash: string, initialPath = "/") {
    const [path, setPath] = useState<string>(() =>
        readSavedPath(sessionHash, initialPath),
    );
    // Per-session navigation history: a back stack of paths the user
    // has visited and a forward stack populated when they go back.
    // Modelled on a browser tab — clicking on a directory truncates
    // the forward stack, the toolbar's < / > buttons pop between
    // them. Reset when the session changes (see effect below) so the
    // history doesn't bleed between hosts.
    const [history, setHistory] = useState<{ back: string[]; forward: string[] }>({
        back: [],
        forward: [],
    });

    const queryKey = ["directory", projectID, sessionHash, path] as const;

    const {
        data,
        isFetching,
        isFetchingNextPage,
        error,
        refetch,
        fetchNextPage,
        hasNextPage,
        isFetchNextPageError,
    } = useInfiniteQuery({
        queryKey,
        queryFn: ({ pageParam }) => ListDirPage(projectID, sessionHash, path, pageParam),
        initialPageParam: "",
        getNextPageParam: (last) => last.nextCursor || undefined,
        // The directory contents are scoped to a live session — once
        // we leave, the cache value goes stale instantly. Keep the
        // entry around briefly so a quick "Up → re-cd same dir"
        // round-trip feels instant.
        staleTime: 5_000,
        // `placeholderData: keepPreviousData` keeps the previous
        // directory's entries rendered while the new path's fetch is
        // in flight. Without this the grid blanks for the duration of
        // every cd round-trip — bad UX, and the original
        // useState-driven implementation (commit 92f9c94) preserved
        // the entries explicitly via `setState({...s, loading:true})`.
        placeholderData: keepPreviousData,
    });
    // Loading a further page is not a reload of the listing: the
    // toolbar spinner and the empty-state check only follow the latter.
    const loading = isFetching && !isFetchingNextPage;

    useEffect(() => {
        if (data) writeSavedPath(sessionHash, path);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [data, sessionHash, path]);

    // Mirror `path` into a ref so back() / forward() can compute
    // `currentPathRef.current` without re-creating the closures on
    // every state change. Without the ref the back stack would
    // capture a stale path snapshot and push the *previous* path
    // onto forward instead of the current one.
    const currentPathRef = useRef(path);
    useEffect(() => {
        currentPathRef.current = path;
    }, [path]);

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
            setPath((prev) => {
                if (prev === target) return prev;
                return target;
            });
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
            setPath((prev) => {
                if (prev === target) return prev;
                return target;
            });
            return {
                back: [...h.back, currentPathRef.current],
                forward: h.forward.slice(0, -1),
            };
        });
    }, []);

    const reload = useCallback(() => {
        // useQuery's refetch fires the queryFn for the current key
        // and updates `data`; that's exactly the "refresh this
        // listing without changing path" semantics callers want.
        void refetch();
    }, [refetch]);

    // Reset the path when the session changes — switching hosts
    // shouldn't carry a stale `/var/log` over from the previous one.
    // Adjusted during render rather than from an effect, so the first
    // paint after the switch already shows the new host's path.
    useOnValueChange(sessionHash, (next) => {
        setPath(readSavedPath(next, initialPath));
        // History is per-session: switching hosts should give the
        // user a fresh navigation slate, not a back stack pointing
        // into a directory tree that doesn't exist on the new host.
        setHistory({ back: [], forward: [] });
    });

    // Provide a typed errorString for backwards-compatible call sites
    // that render `error` as a string.
    // A failed "load more" keeps the loaded entries on screen and is
    // reported as loadMoreError; only a failed (re)load of the listing
    // itself is `error`.
    const errorText =
        error == null
            ? null
            : String(error instanceof Error ? error.message : error);
    const errorString = isFetchNextPageError ? null : errorText;
    const loadMoreError = isFetchNextPageError ? errorText : null;

    const pages = data?.pages;
    const entries = useMemo<FileEntryDTO[]>(
        () => (pages ? pages.flatMap((p) => p.entries) : []),
        [pages],
    );
    const lastPage = pages?.[pages.length - 1];
    const hasMore = !!hasNextPage;
    const complete = lastPage ? lastPage.complete && !hasMore : true;

    const loadMore = useCallback(() => {
        if (!isFetchingNextPage) void fetchNextPage();
    }, [fetchNextPage, isFetchingNextPage]);

    // Memoised as a whole. Every consumer of this hook puts the
    // returned object, or something derived from it, into a dependency
    // array; a fresh literal per render made all of those compare
    // unequal every time, so downstream memos never memoised and
    // effects re-ran on every render. FileBrowser worked around it by
    // listing hand-picked fields (dir.path, dir.canBack, …) under a
    // suppression comment, which then went stale whenever something
    // changed that wasn't on the list.
    //
    // The callbacks above are already stable; `entries` is memoised on
    // the query result; everything else is a primitive.
    return useMemo(
        () => ({
            path,
            entries,
            complete,
            hasMore,
            loadMore,
            loadingMore: isFetchingNextPage,
            loadMoreError,
            loading,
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
            complete,
            hasMore,
            loadMore,
            isFetchingNextPage,
            loadMoreError,
            loading,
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
