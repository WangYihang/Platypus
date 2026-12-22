// Picking the files of a self-built plugin (#509) and reading its
// manifest on the server: shared by "Install from files" on one host
// and the bulk install on many (#508).

import { useRef, useState } from "react";

import { useQuery } from "@tanstack/react-query";
import { CheckCircle2, CircleDashed, FileUp } from "lucide-react";

import FileDropZone from "@/components/FileDropZone";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { font, palette, radius, space } from "@/layout/theme";
import { type InstallFromFilesArgs, type PluginBundleInfo, inspectPluginManifest } from "@/lib/api/agents/plugins";

import PublisherBadge, { publisherMeaning } from "./PublisherBadge";
import { explainInstallError } from "./installErrors";
import {
    PLUGIN_FILE_ACCEPT,
    PLUGIN_FILE_SLOTS,
    type PluginFiles,
    addPluginFiles,
    fileBytes,
    missingSlots,
} from "./pluginFiles";
import { Alert } from "@/components/ui/alert";
import DataList from "@/components/DataList";
import Card from "@/components/Card";
import Mono from "@/components/Mono";

export type PluginFilesState = ReturnType<typeof usePluginFiles>;

/**
 * The picked files, the server's reading of their manifest, and
 * whether they are ready to install (all four picked, the public key
 * matching the manifest's key id).
 */
export function usePluginFiles(open: boolean) {
    const [files, setFiles] = useState<PluginFiles>({});
    const [ignored, setIgnored] = useState<string[]>([]);
    const inspect = useBundleInspection(files, open);
    const info = inspect.data;
    const add = (picked: File[]) => {
        const next = addPluginFiles(files, picked);
        setFiles(next.files);
        setIgnored(next.ignored);
    };
    const reset = () => {
        setFiles({});
        setIgnored([]);
    };
    const ready = missingSlots(files).length === 0 && !!info && !info.key_id_error;
    return { files, ignored, add, reset, inspect, info, ready };
}

function fileKey(f: File | undefined): string {
    return f ? `${f.name}:${f.size}:${f.lastModified}` : "";
}

/** The server's reading of the picked manifest, checked against the
 *  picked public key. */
function useBundleInspection(files: PluginFiles, open: boolean) {
    return useQuery({
        queryKey: ["plugin-inspect", fileKey(files.manifest), fileKey(files.pubkey)],
        queryFn: async (): Promise<PluginBundleInfo> => {
            const manifest = await fileBytes(files.manifest!);
            const pub = files.pubkey ? new TextDecoder().decode(await fileBytes(files.pubkey)) : "";
            return inspectPluginManifest(manifest, pub);
        },
        enabled: open && !!files.manifest,
        retry: false,
        refetchOnWindowFocus: false,
    });
}

/** The install request of the picked files, with granted capabilities. */
export async function readPluginBuild(
    files: PluginFiles,
    info: PluginBundleInfo,
    granted: string[],
): Promise<InstallFromFilesArgs> {
    const [manifest, wasm, signature, pub] = await Promise.all(
        [files.manifest, files.wasm, files.signature, files.pubkey].map((f) => fileBytes(f!)),
    );
    return {
        pluginID: info.plugin_id,
        version: info.version,
        publisherPubkey: new TextDecoder().decode(pub),
        manifest: manifest!,
        wasm: wasm!,
        signature: signature!,
        grantedCapabilities: granted,
    };
}

/** The drop zone, the four slots and what the manifest says. */
export function PluginFilesPicker({ state }: { state: PluginFilesState }) {
    const { files, ignored, add, inspect, info } = state;
    return (
        <>
            <FilePicker onAdd={add} />
            <SlotList files={files} />
            {ignored.length > 0 && <p className="text-xs text-text-muted">Not a plugin file, ignored: {ignored.join(", ")}</p>}
            {inspect.isFetching && !info && <p className="text-xs text-text-muted">Reading the manifest…</p>}
            {inspect.error ? <Alert tone="danger">{explainInstallError(inspect.error)}</Alert> : null}
            {info && <ManifestSummary info={info} />}
        </>
    );
}

function FilePicker({ onAdd }: { onAdd: (files: File[]) => void }) {
    const input = useRef<HTMLInputElement>(null);
    return (
        <FileDropZone onDrop={onAdd}>
            <div
                style={{
                    display: "flex",
                    alignItems: "center",
                    gap: space[3],
                    padding: space[4],
                    border: `1px dashed ${palette.border}`,
                    borderRadius: radius.md,
                }}
            >
                <FileUp className="size-5" style={{ color: palette.textMuted }} />
                <span style={{ flex: 1, fontSize: font.size.xs, color: palette.textSecondary }}>
                    Drop plugin.yaml, the .wasm, its .minisig and your .pub here, or
                    choose them (all at once or one by one).
                </span>
                <Button size="sm" variant="outline" onClick={() => input.current?.click()}>
                    Choose files
                </Button>
                <input
                    ref={input}
                    type="file"
                    multiple
                    accept={PLUGIN_FILE_ACCEPT}
                    aria-label="Plugin files"
                    style={{ display: "none" }}
                    onChange={(e) => {
                        onAdd(Array.from(e.target.files ?? []));
                        e.target.value = "";
                    }}
                />
            </div>
        </FileDropZone>
    );
}

function SlotList({ files }: { files: PluginFiles }) {
    return (
        <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 4 }}>
            {PLUGIN_FILE_SLOTS.map(({ slot, label, hint }) => {
                const f = files[slot];
                return (
                    <li key={slot} style={{ display: "flex", alignItems: "center", gap: space[2], fontSize: font.size.xs }}>
                        {f ? (
                            <CheckCircle2 className="size-4" style={{ color: palette.success }} />
                        ) : (
                            <CircleDashed className="size-4" style={{ color: palette.textMuted }} />
                        )}
                        <span style={{ width: 150, color: palette.textSecondary }}>{label}</span>
                        <span style={{ fontFamily: font.mono, color: f ? palette.textPrimary : palette.textMuted }}>
                            {f ? f.name : `missing (${hint})`}
                        </span>
                    </li>
                );
            })}
        </ul>
    );
}

function ManifestSummary({ info }: { info: PluginBundleInfo }) {
    return (
        <Card header="Manifest" data-testid="plugin-manifest">
            <DataList
                items={[
                    { label: "Plugin", value: `${info.name} (${info.plugin_id})` },
                    { label: "Version", value: <Mono>{info.version}</Mono> },
                    { label: "Author", value: info.author || "—" },
                    { label: "Publisher key id", value: <Mono>{info.manifest_key_id}</Mono> },
                    ...(info.publisher_key_id
                        ? [{ label: "Public key", value: <Mono>{info.publisher_key_id}</Mono> }]
                        : []),
                    ...(info.publisher_status
                        ? [
                              {
                                  label: "Publisher",
                                  value: (
                                      <>
                                          <PublisherBadge
                                              status={info.publisher_status}
                                              keyID={info.publisher_key_id}
                                          />
                                          {info.publisher_status === "unknown" && (
                                              <p className="text-xs text-text-muted">{publisherMeaning("unknown")}</p>
                                          )}
                                      </>
                                  ),
                              },
                          ]
                        : []),
                    {
                        label: "Requests",
                        value: (
                            <span className="flex flex-wrap gap-1">
                                {info.capabilities.map((c) => (
                                    <Badge key={c.family} className="font-mono">
                                        {c.family}
                                    </Badge>
                                ))}
                            </span>
                        ),
                    },
                ]}
            />
            {info.key_id_error && (
                <Alert tone="danger">
                    {info.key_id_error}. Pick the .pub that matches the key the plugin was signed with.
                </Alert>
            )}
        </Card>
    );
}
