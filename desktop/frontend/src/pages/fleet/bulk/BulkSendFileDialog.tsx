import { useRef, useState } from "react";
import { FileText } from "lucide-react";

import Field from "@/components/Field";
import FileDropZone from "@/components/FileDropZone";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { type Host, MAX_SENT_FILE, sendFileToHosts } from "@/lib/api";
import { formatBytes } from "@/lib/format";

import BulkStartDialog, { type BulkDialogProps } from "./BulkStartDialog";
import { useT } from "@/i18n";

// BulkSendFileDialog writes one file to the same path on hosts (#651).
export default function BulkSendFileDialog(props: BulkDialogProps) {
    const t = useT();
    const [file, setFile] = useState<File>();
    const [path, setPath] = useState("");
    const [owner, setOwner] = useState("");
    const [mode, setMode] = useState("");
    const tooLarge = !!file && file.size > MAX_SENT_FILE;
    // The full path is to be seen before the file goes there.
    const full = (typed: string, name = file?.name) => (typed.trim().endsWith("/") && name ? typed.trim() + name : typed.trim());
    const pick = (picked?: File) => {
        if (!picked) return;
        setFile(picked);
        setPath(full(path, picked.name));
    };
    const target = full(path);
    return (
        <BulkStartDialog
            {...props}
            title={(count) => t("hosts:bulk.sendFile.title", { count })}
            submit={(count) => t("hosts:bulk.sendFile.submit", { count })}
            description={t("hosts:bulk.sendFile.description")}
            disabled={!file || tooLarge || !target.startsWith("/") || target.endsWith("/")}
            confirm="count"
            unfit={(h: Host) => (h.takes_files ? undefined : t(h.os === "linux" ? "hosts:bulk.sendFile.oldAgent" : "hosts:bulk.sendFile.notLinux"))}
            start={(agentIDs) =>
                sendFileToHosts(props.projectID, file!, {
                    agent_ids: agentIDs,
                    path: target,
                    owner: owner.trim() || undefined,
                    mode: mode.trim() || undefined,
                    selector: props.selector || undefined,
                })
            }
            data-testid="bulk-send-file-dialog"
        >
            <FilePicker file={file} error={tooLarge ? t("hosts:bulk.sendFile.tooLarge") : undefined} onPick={pick} />
            <Field label={t("hosts:bulk.sendFile.path")} hint={t("hosts:bulk.sendFile.pathHint")}>
                <Input
                    className="font-mono"
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="/etc/nginx/nginx.conf"
                    value={path}
                    onChange={(e) => setPath(e.target.value)}
                    onBlur={() => setPath(target)}
                />
            </Field>
            <div className="grid gap-4 sm:grid-cols-2">
                <Field label={t("hosts:bulk.sendFile.owner")} hint={t("hosts:bulk.sendFile.ownerHint")}>
                    <Input className="font-mono" autoComplete="off" spellCheck={false} placeholder="www-data:www-data" value={owner} onChange={(e) => setOwner(e.target.value)} />
                </Field>
                <Field label={t("hosts:bulk.sendFile.mode")} hint={t("hosts:bulk.sendFile.modeHint")}>
                    <Input className="font-mono" autoComplete="off" inputMode="numeric" placeholder="0640" value={mode} onChange={(e) => setMode(e.target.value)} />
                </Field>
            </div>
        </BulkStartDialog>
    );
}

function FilePicker({ file, error, onPick }: { file?: File; error?: string; onPick: (file?: File) => void }) {
    const t = useT();
    const input = useRef<HTMLInputElement>(null);
    return (
        <div className="grid gap-1.5">
            <span className="text-sm font-medium">{t("hosts:bulk.sendFile.file")}</span>
            <FileDropZone onDrop={(files) => onPick(files[0])}>
                <div className="flex items-center gap-3 rounded-md border border-border px-3 py-2 text-sm">
                    <FileText className="size-4 shrink-0 text-text-muted" />
                    {file ? (
                        <span className="min-w-0 flex-1">
                            <span className="font-mono break-all">{file.name}</span>{" "}
                            <span className="ml-1 whitespace-nowrap text-text-secondary">{formatBytes(file.size)}</span>
                        </span>
                    ) : (
                        <span className="flex-1 text-text-muted">{t("hosts:bulk.sendFile.none")}</span>
                    )}
                    <Button type="button" size="sm" variant="outline" onClick={() => input.current?.click()}>
                        {t(file ? "hosts:bulk.sendFile.other" : "hosts:bulk.sendFile.choose")}
                    </Button>
                </div>
            </FileDropZone>
            <Input
                ref={input}
                type="file"
                className="hidden"
                aria-label={t("hosts:bulk.sendFile.file")}
                onChange={(e) => {
                    onPick(e.target.files?.[0]);
                    e.target.value = "";
                }}
            />
            {error && <p role="alert" className="text-xs text-danger">{error}</p>}
            <p className="text-xs text-text-muted">{t("hosts:bulk.sendFile.fileHint")}</p>
        </div>
    );
}
