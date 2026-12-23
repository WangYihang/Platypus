import { useEffect, useRef, useState } from "react";
import { ImageIcon } from "lucide-react";

import { ReadFile } from "@/platform/App.web";
import { bytesFromWailsRead } from "./remoteFile";

interface Props {
    projectID: string;
    sessionHash: string;
    path: string;
    mime?: string;
}

// Not react-query: this caches object URLs, which have an explicit
// lifetime (createObjectURL / revokeObjectURL) and are shared by
// several mounted tiles at once. Caching the bytes in the query layer
// instead would mint a fresh URL per consumer and leak every one of
// them, so the refcount and the eviction below are doing something the
// query cache does not do. The bytes are read through the same helper
// the other viewers use; only the pooling is local.
//
// Shared in-memory LRU keyed by `(sessionHash, path)`. Without this,
// scrolling a large image-heavy directory back-and-forth re-issues
// ReadFile RPCs each time tiles cycle through the IntersectionObserver
// — that's wasteful (the agent re-streams the same bytes) and
// noticeably stutters on slower connections. We hold up to N
// outstanding object URLs; once the cap is hit we evict the
// least-recently-used and revoke its URL so the browser frees the
// blob.
//
// Eviction is FIFO-with-promotion (Map insertion order + delete +
// re-set on hit) — the same pattern shadcn / TanStack codebases use
// for similar caches. 64 entries is enough for one screenful at the
// current grid density (~12 cols × ~5 rows on a 1440 viewport)
// without bloating renderer memory if the user navigates around a
// lot. Each entry is at most MAX_THUMB_BYTES (2 MiB) so the worst
// case is ~128 MiB of resident blobs — fine for a desktop / browser
// session.

const LRU_LIMIT = 64;

interface CacheEntry {
    url: string;
    refcount: number;
}

const lru = new Map<string, CacheEntry>();

// NUL as the separator: it cannot occur in a session hash or a
// POSIX path, so the two fields cannot be confused for one
// another however they are spelled.
//
// Written as the escape \0 rather than a literal NUL byte. The
// literal made git classify this source file as binary, so
// `git diff` reported "Binary files differ" and every change to
// it was invisible to review, blame and grep.
function cacheKey(sessionHash: string, path: string): string {
    return `${sessionHash}\0${path}`;
}

function acquire(key: string): string | null {
    const entry = lru.get(key);
    if (!entry) return null;
    // Promote to MRU position by reinserting; Map preserves
    // insertion order so the eviction loop below pops from the
    // front (= least recently used).
    lru.delete(key);
    lru.set(key, entry);
    entry.refcount += 1;
    return entry.url;
}

function store(key: string, url: string): void {
    const existing = lru.get(key);
    if (existing) {
        existing.refcount += 1;
        lru.delete(key);
        lru.set(key, existing);
        return;
    }
    lru.set(key, { url, refcount: 1 });
    // Evict anything past the cap whose refcount has dropped to
    // zero. Skip live entries (refcount > 0) — revoking a URL that
    // an <img> still references would replace the thumbnail with a
    // broken-image glyph mid-scroll.
    while (lru.size > LRU_LIMIT) {
        let evictedAny = false;
        for (const [k, v] of lru) {
            if (k === key) continue;
            if (v.refcount > 0) continue;
            URL.revokeObjectURL(v.url);
            lru.delete(k);
            evictedAny = true;
            break;
        }
        if (!evictedAny) break; // every remaining entry is live
    }
}

function release(key: string): void {
    const entry = lru.get(key);
    if (!entry) return;
    entry.refcount = Math.max(0, entry.refcount - 1);
}

// Thumbnail lazy-loads an image preview only after the tile scrolls
// into the viewport. Uses IntersectionObserver so a 500-image
// directory doesn't fan out 500 ReadFile RPCs at mount time. Repeat
// requests for the same `(session, path)` short-circuit through the
// shared LRU above — scrolling back to a tile that was already
// fetched returns instantly.
export default function Thumbnail({ projectID, sessionHash, path, mime }: Props) {
    const ref = useRef<HTMLDivElement | null>(null);
    const [url, setUrl] = useState<string | null>(null);
    const [failed, setFailed] = useState(false);

    useEffect(() => {
        const node = ref.current;
        if (!node) return;
        let cancelled = false;
        const key = cacheKey(sessionHash, path);
        let acquired = false;

        // Cache hit: short-circuit the fetch entirely. Still
        // count an acquisition so the eviction logic in the
        // companion store() call won't pull this URL out from
        // under us.
        const cached = acquire(key);
        if (cached) {
            acquired = true;
            // Synchronising with a refcounted module-level LRU. The effect acquires on mount and
            // releases on unmount; setUrl is how the acquired resource reaches
            // render.
            // oxlint-disable-next-line react/set-state-in-effect
            setUrl(cached);
            return () => {
                if (acquired) release(key);
            };
        }

        const load = () => {
            void (async () => {
                try {
                    const raw = await ReadFile(projectID, sessionHash, path, 0, 0);
                    if (cancelled) return;
                    // The shared decoder throws on an unexpected shape
                    // where this file's own copy returned null, so a
                    // malformed read was a silent blank tile here and a
                    // visible error in every other viewer. The catch
                    // below turns it into the broken-image state.
                    const bytes = bytesFromWailsRead(raw);
                    const blob = new Blob([bytes as BlobPart], { type: mime || "image/*" });
                    const created = URL.createObjectURL(blob);
                    store(key, created);
                    acquired = true;
                    setUrl(created);
                } catch {
                    if (!cancelled) setFailed(true);
                }
            })();
        };

        const obs = new IntersectionObserver(
            (entries) => {
                for (const e of entries) {
                    if (e.isIntersecting) {
                        load();
                        obs.disconnect();
                        break;
                    }
                }
            },
            { rootMargin: "200px" },
        );
        obs.observe(node);

        return () => {
            cancelled = true;
            obs.disconnect();
            if (acquired) release(key);
            // We deliberately do NOT revokeObjectURL here — the
            // URL is owned by the LRU cache, not the component
            // instance. revoke happens on eviction, when no
            // component is using it any more.
        };
    }, [projectID, sessionHash, path, mime]);

    return (
        <div ref={ref} className="flex size-full items-center justify-center">
            {url ? (
                <img
                    src={url}
                    alt=""
                    className="size-full object-cover"
                />
            ) : failed ? (
                <ImageIcon className="size-8 text-muted-foreground" />
            ) : (
                <ImageIcon className="size-8 text-muted-foreground/40" />
            )}
        </div>
    );
}
