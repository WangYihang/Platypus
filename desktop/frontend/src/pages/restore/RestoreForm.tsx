import { type SyntheticEvent, useRef, useState } from "react";

import Field from "@/components/Field";
import FileDropZone from "@/components/FileDropZone";
import InlineError from "@/components/InlineError";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { formatBytes } from "@/lib/format";

interface Props {
    secret: string;
    wrongSecret?: boolean;
    error?: unknown;
    onBack: () => void;
    onSubmit: (secret: string, file: File, password: string) => Promise<void>;
}

// RestoreForm asks for the backup, its password and the secret of the new
// server. What was typed stays when the server refuses it.
export default function RestoreForm({ secret: initial, wrongSecret, error, onBack, onSubmit }: Props) {
    const t = useT();
    const picker = useRef<HTMLInputElement>(null);
    const [secret, setSecret] = useState(initial);
    const [file, setFile] = useState<File>();
    const [password, setPassword] = useState("");
    const [busy, setBusy] = useState(false);

    async function submit(e: SyntheticEvent) {
        e.preventDefault();
        if (!file) return;
        setBusy(true);
        await onSubmit(secret.trim(), file, password);
        setBusy(false);
    }

    return (
        <FileDropZone onDrop={([dropped]) => setFile(dropped)}>
            <form className="flex flex-col gap-4" onSubmit={submit}>
                <InlineError error={wrongSecret ? undefined : error} what={t("onboarding:restore.failedTitle")} />
                <Field label={t("onboarding:bootstrap.secretLabel")} error={wrongSecret && t("common:errors.wrongBootstrapSecret")}>
                    <Input type="password" autoComplete="off" value={secret} onChange={(e) => setSecret(e.target.value)} aria-invalid={wrongSecret} />
                </Field>
                <div className="grid gap-1.5">
                    <span className="text-sm font-medium">{t("onboarding:restore.file")}</span>
                    <div className="flex flex-wrap items-center gap-3 text-sm">
                        <Button type="button" variant="outline" size="sm" onClick={() => picker.current?.click()}>
                            {t(file ? "onboarding:restore.other" : "onboarding:restore.choose")}
                        </Button>
                        {file && <span className="min-w-0 break-all">{file.name} ({formatBytes(file.size)})</span>}
                    </div>
                    <Input
                        ref={picker}
                        type="file"
                        className="hidden"
                        aria-label={t("onboarding:restore.file")}
                        onChange={(e) => setFile(e.target.files?.[0] ?? file)}
                    />
                    <div className="text-xs text-text-muted"><Trans k="onboarding:restore.fileHint" parts={{ code: <code /> }} /></div>
                </div>
                <Field label={t("onboarding:restore.password")} hint={t("onboarding:restore.passwordHint")}>
                    <Input type="password" autoComplete="off" value={password} onChange={(e) => setPassword(e.target.value)} />
                </Field>
                <div className="flex flex-wrap justify-between gap-2">
                    <Button type="button" variant="outline" onClick={onBack}>{t("onboarding:restore.toAdmin")}</Button>
                    <Button type="submit" disabled={!secret.trim() || !file} loading={busy}>{t("onboarding:restore.submit")}</Button>
                </div>
            </form>
        </FileDropZone>
    );
}
