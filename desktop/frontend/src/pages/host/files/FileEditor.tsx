import { useCallback, useEffect, useMemo, useState } from "react";
import CodeMirror from "@uiw/react-codemirror";
import { EditorView } from "@codemirror/view";
import { EditorState, Extension } from "@codemirror/state";
import { oneDark } from "@codemirror/theme-one-dark";
import { Save } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { WriteFile } from "@/platform/App.web";
import { useKeepWorking } from "@/hosttabs/useKeepWorking";
import { useOnValueChange } from "@/lib/useOnValueChange";
import { useRemoteFileText } from "./remoteFile";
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
}

export default function FileEditor({ projectID, sessionHash, path, onSaved }: Props) {
    const t = useT();
    const [dirty, setDirty] = useState(false);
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

    // Seeded, not derived: this is the editor buffer, so once the
    // bytes land the operator owns it. Re-seeding on each arrival is
    // what "reload discards my edits" means, which is the behaviour
    // the old effect had via setContent + setDirty(false). Edits stay
    // when a tab with another host was in front, and the file is read again.
    useOnValueChange(file.text, (text) => {
        if (text === null || dirty) return;
        setContent(text);
        setDirty(false);
    });

    useKeepWorking(dirty);

    // Lazy-load the language extension per file type. Keeps the initial
    // editor bundle minimal.
    const langExt = useLanguageExtension(path);

    // Browser-native guard — warns if the tab/window is closed with
    // unsaved edits. Does not fire for intra-app router navigation; the
    // parent can layer its own guard on top if needed.
    useEffect(() => {
        if (!dirty) return;
        const handler = (ev: BeforeUnloadEvent) => {
            ev.preventDefault();
            ev.returnValue = "";
        };
        window.addEventListener("beforeunload", handler);
        return () => window.removeEventListener("beforeunload", handler);
    }, [dirty]);

    const handleChange = useCallback((next: string) => {
        setContent(next);
        setDirty(true);
    }, []);

    const save = useCallback(async () => {
        if (!dirty || saving) return;
        setSaving(true);
        setSaveError(null);
        try {
            // One request: the file is written in place, so that it keeps
            // its owner and mode. If it fails, the text stays here.
            await WriteFile(projectID, sessionHash, path, new TextEncoder().encode(content));
            setDirty(false);
            toast.success(t("files:editor.saved", { path }));
            onSaved?.();
        } catch (err) {
            setSaveError(err);
        } finally {
            setSaving(false);
        }
    }, [content, dirty, saving, projectID, sessionHash, path, onSaved, t]);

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
        return exts;
    }, [langExt, keymapExt]);

    if (!dirty && (file.isFetching || file.error || file.text === null)) {
        return <StateView state="loading" what={t("files:theFile")} error={file.error} onRetry={file.refetch} />;
    }

    return (
        <div className="flex h-full flex-col">
            <div className="flex items-center justify-between border-b px-3 py-2 text-sm">
                <div className="truncate font-mono">{path}</div>
                <div className="flex items-center gap-2">
                    {dirty && <span className="text-xs text-warning">{t("files:editor.unsaved")}</span>}
                    <Button type="button" size="sm" disabled={!dirty} loading={saving} onClick={save}>
                        <Save className="size-3.5" />
                        {t("common:actions.save")}
                    </Button>
                </div>
            </div>
            <InlineError
                error={saveError}
                what={t("files:editor.failed")}
                className="m-3"
            />
            <div className="flex-1 overflow-hidden">
                <CodeMirror
                    value={content}
                    height="100%"
                    theme={oneDark}
                    extensions={extensions}
                    onChange={handleChange}
                    basicSetup={{ lineNumbers: true, foldGutter: true, highlightActiveLine: true }}
                />
            </div>
        </div>
    );
}
