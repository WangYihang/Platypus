import { ChevronRight, File, Folder } from "lucide-react";
import { useState } from "react";

import { useT } from "@/i18n";
import UsageBar from "@/components/UsageBar";
import { palette } from "@/layout/theme";
import type { DiskSpaceTree } from "@/lib/api";
import { formatBytes, formatCount } from "@/lib/format";

import FileLink from "../plugins/shared/FileLink";

const ROW = "grid min-h-8 grid-cols-[minmax(0,1fr)_auto] items-center gap-3 py-1 pr-3 sm:grid-cols-[minmax(0,1fr)_7rem_5rem]";

/** Entries of a directory, the largest first. A directory opens in place. */
export default function Tree({ dir, path, total, level = 0 }: { dir: DiskSpaceTree; path: string; total: number; level?: number }) {
    const t = useT();
    const indent = { paddingLeft: `${0.75 + Math.min(level, 8) * 1.25}rem` };
    return (
        <ul className="text-sm">
            {dir.entries?.map((e) => (
                <Entry key={e.name} entry={e} path={`${path === "/" ? "" : path}/${e.name}`} total={total} level={level} indent={indent} />
            ))}
            {!!dir.others && (
                <li className={`${ROW} text-text-secondary`} style={indent}>
                    <span className="pl-6">
                        {t("diskSpace:tree.others", { count: dir.others, n: formatCount(dir.others) })}
                    </span>
                    <Size bytes={dir.others_bytes ?? 0} total={total} />
                </li>
            )}
        </ul>
    );
}

function Entry({ entry: e, path, total, level, indent }: { entry: DiskSpaceTree; path: string; total: number; level: number; indent: object }) {
    const t = useT();
    const [open, setOpen] = useState(false);
    const inside = !!e.entries?.length || !!e.others;
    return (
        <li>
            <div className={ROW} style={indent}>
                <span className="flex min-w-0 items-center gap-1.5">
                    {inside ? (
                        <button
                            type="button"
                            aria-expanded={open}
                            aria-label={t("diskSpace:tree.entriesOf", { name: e.name })}
                            onClick={() => setOpen((v) => !v)}
                            className="flex size-6 shrink-0 cursor-pointer items-center justify-center rounded outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
                        >
                            <ChevronRight className={`size-3.5 transition-transform ${open ? "rotate-90" : ""}`} />
                        </button>
                    ) : (
                        <span className="w-6 shrink-0" />
                    )}
                    {e.directory ? <Folder className="size-3.5 shrink-0 text-text-secondary" /> : <File className="size-3.5 shrink-0 text-text-muted" />}
                    <span className="min-w-0 text-xs">
                        <FileLink path={path}>{e.name}</FileLink>
                    </span>
                    {e.cut && <span className="shrink-0 text-xs text-text-muted">{t("diskSpace:tree.cut")}</span>}
                </span>
                <Size bytes={e.bytes} total={total} name={e.name} />
            </div>
            {open && <Tree dir={e} path={path} total={total} level={level + 1} />}
        </li>
    );
}

function Size({ bytes, total, name }: { bytes: number; total: number; name?: string }) {
    const t = useT();
    return (
        <>
            <span className="hidden sm:block">
                <UsageBar value={total ? (100 * bytes) / total : 0} width="100%" style={{ width: "100%" }} color={palette.textSecondary} showText={false} label={t("diskSpace:tree.share", { name: name ?? t("diskSpace:tree.smaller") })} />
            </span>
            <span className="text-right tabular-nums">{formatBytes(bytes)}</span>
        </>
    );
}
