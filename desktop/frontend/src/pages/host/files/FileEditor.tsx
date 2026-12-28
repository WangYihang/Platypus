import { useCallback, useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { useQueryClient } from "@tanstack/react-query";
import CodeMirror from "@uiw/react-codemirror";
import { EditorView } from "@codemirror/view";
import { EditorState, Extension } from "@codemirror/state";
import { oneDark } from "@codemirror/theme-one-dark";
import { Save } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { WriteFile } from "@/platform/App.web";
import { useIsPhone } from "@/lib/useMediaQuery";
import { useOnValueChange } from "@/lib/useOnValueChange";
import { remoteFileKey, useRemoteFileText } from "./remoteFile";
import { useLanguageExtension } from "./languageExtension";
import StateView from "@/components/StateView";
import InlineError from "@/components/InlineError";
import { useT } from "@/i18n";
import { pressed, useOffered } from "@/lib/shortcuts";

// SMALL_FILE_LIMIT is the in-memory edit threshold. Below: full load,
// edit, save. Above: caller should route to FileViewerPaged instead.
export const SMALL_FILE_LIMIT = 5 * 1024 * 1024;

interface Props {
    projectID: string;
    sessionHash: string;
    path: string;
    onSaved?: () => void;
    onDirty?: (dirty: boolean) => void;
    /** Where Save goes: the bar above the file. */
    bar: HTMLElement | null;
}

export default function FileEditor({ projectID, sessionHash, path, onSaved, onDirty, bar }: Props) {
    const t = useT();
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState<unknown>(null);

    // The read is a query keyed on the path, so the stale-response
    // problem it used to guard against with a pathRef — open a file,
    // open another before the first lands, watch the first overwrite
    // the editor — cannot arise: a response only ever populates the
    // key it was requested for.
    const file = useRemoteFileText({ projectID, sessionHash, path });
    // A file that was open before has its text at once, which is no change below.
    const [content, setContent] = useState(file.text ?? "");
    /** The text that the host has. */
    const [saved, setSaved] = useState(content);
    const dirty = content !== saved;

    // Seeded, not derived: this is the editor buffer, so once the
    // bytes land the operator owns it. Re-seeding on each arrival is
    // what "reload discards my edits" means, which is the behaviour
    // the old effect had via setContent. Edits stay
    // when a tab with another host was in front, and the file is read again.
    useOnValueChange(file.text, (text) => {
        if (text === null || dirty) return;
        setContent(text);
        setSaved(text);
    });

    const phone = useIsPhone();
    useEffect(() => {
        if (!dirty) return;
        onDirty?.(true);
        return () => onDirty?.(false);
    }, [dirty, onDirty]);

    // Lazy-load the language extension per file type. Keeps the initial
    // editor bundle minimal.
    const langExt = useLanguageExtension(path);

    const queries = useQueryClient();
    const save = useCallback(async () => {
        if (!dirty || saving) return;
        setSaving(true);
        setSaveError(null);
        try {
            // One request: the file is written in place, so that it keeps
            // its owner and mode. If it fails, the text stays here.
            const bytes = new TextEncoder().encode(content);
            await WriteFile(projectID, sessionHash, path, bytes);
            // Or the file would show its old text when it is opened again.
            const key = remoteFileKey({ projectID, sessionHash, path });
            queries.setQueryData(key, bytes);
            void queries.invalidateQueries({ queryKey: [...key, "range"] });
            // Not all that is typed now: more may have come meanwhile.
            setSaved(content);
            toast.success(t("files:editor.saved", { path }));
            onSaved?.();
        } catch (err) {
            setSaveError(err);
        } finally {
            setSaving(false);
        }
    }, [content, dirty, saving, projectID, sessionHash, path, onSaved, queries, t]);

    useOffered("files.save");
    const keymapExt = useMemo<Extension>(
        () =>
            EditorView.domEventHandlers({
                keydown(event) {
                    if (pressed(event, "files.save")) {
                        event.preventDefault();
                        void save();
                        return true;
                    }
                    return false;
                },
            }),
        [save],
    );

    const extensions = useMemo<Extension[]>(() => {
        const exts: Extension[] = [EditorState.allowMultipleSelections.of(true), keymapExt];
        if (langExt) exts.push(langExt);
        // An iPhone zooms in on a field with smaller text.
        if (phone) exts.push(EditorView.lineWrapping, EditorView.theme({ "&": { fontSize: "16px" } }));
        return exts;
    }, [langExt, keymapExt, phone]);

    if (!dirty && (file.isFetching || file.error || file.text === null)) {
        return <StateView state="loading" what={t("files:theFile")} error={file.error} onRetry={file.refetch} />;
    }

    return (
        <div className="flex h-full flex-col">
            {bar &&
                createPortal(
                    <>
                        {dirty && <span className="text-xs text-warning">{t("files:editor.unsaved")}</span>}
                        <Button type="button" size="sm" disabled={!dirty} loading={saving} onClick={save}>
                            <Save className="size-3.5" />
                            {t("common:actions.save")}
                        </Button>
                    </>,
                    bar,
                )}
            <InlineError
                error={saveError}
                what={t("files:editor.failed")}
                onRetry={save}
                className="shrink-0 rounded-none border-x-0 border-t-0 px-3"
            />
            <div className="min-h-0 flex-1 overflow-hidden">
                <CodeMirror
                    value={content}
                    height="100%"
                    className="h-full"
                    theme={oneDark}
                    extensions={extensions}
                    onChange={setContent}
                    basicSetup={{ lineNumbers: true, foldGutter: true, highlightActiveLine: true }}
                />
            </div>
        </div>
    );
}
