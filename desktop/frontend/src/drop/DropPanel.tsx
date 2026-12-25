import { type RefObject, useEffect, useRef, useState } from "react";

import CornerPanel from "@/components/CornerPanel";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { humanizeError } from "@/lib/humanizeError";

import AskPlace from "./AskPlace";
import type { Dropped } from "./files";
import type { DropPlaces } from "./place";
import RunPanel from "./RunPanel";
import { DropRun } from "./run";

/** What was dropped, and where it belongs. */
export interface Drop {
    files: Promise<Dropped>;
    places: Promise<DropPlaces>;
}

export interface DropPanelProps {
    drop: Drop;
    projectId: string;
    host: string;
    account?: string;
    /** The folder that was chosen last, where the host cannot tell. */
    lastRef: RefObject<string>;
    onUploaded?: () => void;
    onClose: () => void;
    onLeave: () => void;
}

type Step =
    | { at: "finding" }
    | { at: "asking"; places: DropPlaces; files: Dropped }
    | { at: "failed"; message: string }
    | { at: "running"; run: DropRun };

/** DropPanel takes one drop from the question for a folder, if there is one, to its end. */
export default function DropPanel({ drop, projectId, host, account, lastRef, onUploaded, onClose, onLeave }: DropPanelProps) {
    const t = useT();
    const [step, setStep] = useState<Step>({ at: "finding" });

    function upload(places: DropPlaces, { files, empty }: Dropped, folder: string, ticket: string) {
        const run = new DropRun({ projectId, agentId: places.agent_id, windows: places.os === "windows", folder, ticket }, files, empty);
        setStep({ at: "running", run });
        void run.start().then((n) => n > 0 && onUploaded?.());
    }
    const start = useRef(upload);
    useEffect(() => {
        start.current = upload;
    });

    useEffect(() => {
        // Closed while the host looks: nothing has begun, so nothing does.
        let closed = false;
        Promise.all([drop.files, drop.places]).then(
            ([files, places]) => {
                if (closed) return;
                if (places.sure) start.current(places, files, places.folder, places.drop_ticket);
                else setStep({ at: "asking", files, places: { ...places, folder: places.folder || lastRef.current } });
            },
            (e: unknown) => !closed && setStep({ at: "failed", message: humanizeError(e) }),
        );
        return () => {
            closed = true;
        };
    }, [drop, lastRef]);

    if (step.at === "running") return <RunPanel run={step.run} onClose={onClose} onLeave={onLeave} />;
    return (
        <CornerPanel label={t("drop:button")} step={step.at} asks={step.at !== "finding"} onCancel={onClose} onLeave={onLeave}>
            {step.at === "finding" && <p>{t("drop:over.looking")}</p>}
            {step.at === "failed" && (
                <>
                    <p role="alert" className="break-words">
                        {step.message}
                    </p>
                    <div className="flex justify-end">
                        <Button size="sm" variant="outline" onClick={onClose}>
                            {t("drop:close")}
                        </Button>
                    </div>
                </>
            )}
            {step.at === "asking" && (
                <AskPlace
                    projectId={projectId}
                    places={step.places}
                    host={host}
                    account={account}
                    count={step.files.files.length}
                    onCancel={onClose}
                    onChoose={(folder, ticket, typed) => {
                        if (typed) lastRef.current = folder;
                        upload(step.places, step.files, folder, ticket);
                    }}
                />
            )}
        </CornerPanel>
    );
}
