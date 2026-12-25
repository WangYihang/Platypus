import { type ReactNode, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { Upload } from "lucide-react";

import FileDropZone from "@/components/FileDropZone";
import { lazyPart } from "@/components/lazyPart";
import { Input } from "@/components/ui/input";
import { useT, withTexts } from "@/i18n";
import Trans from "@/i18n/Trans";
import { humanizeError } from "@/lib/humanizeError";

import type { Drop } from "./DropPanel";
import { chosenFiles, droppedFiles } from "./files";
import { offerPicker } from "./pickers";
import type { DropPlaces } from "./place";

const DropPanel = lazyPart(withTexts(() => import("./DropPanel"), "drop", "transfers"));

interface Props {
    projectId: string;
    /** The name of the host. */
    host: string;
    find: () => Promise<DropPlaces>;
    /** Whose downloads folder it is, not the folder of a shell. */
    desktop?: boolean;
    /** The account that was typed to sign in at the desktop. */
    account?: string;
    /** Gives the files to a command that waits for them. */
    give?: (files: File[]) => void;
    /** For pickFor of ./pickers. */
    id: string;
    onUploaded?: () => void;
    /** Takes the keyboard back. */
    onLeave?: () => void;
    children: ReactNode;
}

const nothing = () => {};

/** DropZone uploads what is dropped on its children to the folder that find gives, and asks
 *  for one where that is not sure (docs/design/drop-files.md). */
export default function DropZone({ projectId, host, find, desktop = false, account, give, id, onUploaded, onLeave = nothing, children }: Props) {
    const t = useT();
    const [drop, setDrop] = useState<(Drop & { n: number }) | null>(null);
    const [over, setOver] = useState<{ places?: DropPlaces; error?: string }>({});
    const looked = useRef<Promise<DropPlaces> | null>(null);
    const picker = useRef<HTMLInputElement>(null);
    const last = useRef("");

    const look = useCallback(() => {
        const asked = find();
        looked.current = asked;
        setOver({});
        const show = (next: typeof over) => looked.current === asked && setOver(next);
        asked.then((places) => show({ places }), (e: unknown) => show({ error: humanizeError(e) }));
        return asked;
    }, [find]);
    // Another drop does not stop the one before: that is in the transfers.
    const take = (files: Drop["files"], places: Drop["places"]) => {
        files.catch(nothing); // the panel says it
        setDrop((before) => ({ files, places, n: (before?.n ?? 0) + 1 }));
    };

    useEffect(() => offerPicker(id, () => picker.current?.click()), [id]);

    return (
        <FileDropZone
            onEnter={give ? undefined : look}
            message={give ? t("drop:over.rz") : <Over {...over} desktop={desktop} />}
            onDrop={(files, data) => {
                if (give) give(files);
                else take(droppedFiles(data), looked.current ?? look());
                looked.current = null;
            }}
        >
            {children}
            <Input
                ref={picker}
                type="file"
                multiple
                className="hidden"
                aria-label={t("drop:button")}
                onChange={(e) => {
                    const files = Array.from(e.target.files ?? []);
                    e.target.value = ""; // the same file can be chosen again
                    if (give) give(files);
                    else if (files.length) take(Promise.resolve().then(() => chosenFiles(files)), look());
                }}
            />
            {drop && (
                <Suspense fallback={null}>
                    <DropPanel
                        key={drop.n}
                        drop={drop}
                        projectId={projectId}
                        host={host}
                        account={account}
                        lastRef={last}
                        onUploaded={onUploaded}
                        onClose={() => setDrop(null)}
                        onLeave={onLeave}
                    />
                </Suspense>
            )}
        </FileDropZone>
    );
}

function Over({ places, error, desktop }: { places?: DropPlaces; error?: string; desktop: boolean }) {
    const t = useT();
    return (
        <div className="flex flex-col items-center gap-1 py-1 text-center">
            <Upload className="size-4 text-info" aria-hidden />
            {error ??
                (!places ? (
                    t("drop:over.looking")
                ) : !places.sure ? (
                    t("drop:over.ask")
                ) : (
                    <>
                        <span>
                            {desktop ? (
                                t("drop:over.downloads", { user: places.user })
                            ) : (
                                <Trans k="drop:over.to" values={{ folder: places.folder }} parts={{ path: <span className="font-mono break-all" /> }} />
                            )}
                        </span>
                        {places.user && !desktop && <span className="font-normal text-text-secondary">{t("drop:over.owner", { user: places.user })}</span>}
                    </>
                ))}
        </div>
    );
}
