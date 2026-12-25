import { useMemo, useState } from "react";

import Mono from "../../../../components/Mono";
import { font, palette } from "../../../../layout/theme";
import { IssueInstallResponse } from "../../../../lib/api";
import StateSign from "@/components/StateSign";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import DownloaderPicker, { defaultDownloader } from "../DownloaderPicker";
import CopyBlock from "@/components/CopyBlock";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";
import ThroughHosts from "@/pages/enrollment/install/ThroughHosts";

interface Props {
    result: IssueInstallResponse;
    initialSkipTLS?: boolean;
}

// The install command, as a script and as a bundle. Both use the same token, so only one of
// them is to be run. The tool can be changed without a new token, for a host where one does
// not work, such as macOS's curl with the server's certificate. Once the
// host is online its progress comes in the place of this; "Done" before that starts the
// EnrollmentWaitBanner.
export default function RunStep({ result, initialSkipTLS = true }: Props) {
    const t = useT();
    const [tab, setTab] = useState<"script" | "bundle">("script");
    const [downloader, setDownloader] = useState<string>(
        defaultDownloader(result.target_os),
    );
    // Default ON: most Platypus deployments first-boot with a
    // self-signed cert, so the rendered command needs to skip
    // verification to actually run. Operators with a real cert turn
    // it off to copy a stricter, MITM-resistant one-liner.
    const [skipTLS, setSkipTLS] = useState<boolean>(initialSkipTLS);
    const isWindows = (result.target_os ?? "").toLowerCase() === "windows";
    // i18n-ignore: shell commands
    const scriptTabLabel = isWindows ? "iwr | iex" : "curl | sh";

    // Pick the per-flavour map for both the script and bundle tabs.
    // Both are server-rendered so the FE just selects by downloader
    // key. If the server is on an older build that hasn't shipped
    // these maps yet, fall back to the legacy single-string fields
    // (script) and degrade the bundle one-liner to "unsupported on
    // this server" — strictly cosmetic since the backend would also
    // be missing the wizard for them.
    const scriptCommands = useMemo<Record<string, string>>(() => {
        const fromServer = skipTLS
            ? result.install_commands
            : result.install_commands_strict;
        if (fromServer && Object.keys(fromServer).length > 0) {
            return fromServer;
        }
        return { [defaultDownloader(result.target_os)]: result.install_command };
    }, [
        skipTLS,
        result.install_commands,
        result.install_commands_strict,
        result.install_command,
        result.target_os,
    ]);

    const bundleCommands = useMemo<Record<string, string>>(() => {
        const fromServer = skipTLS
            ? result.bundle_commands
            : result.bundle_commands_strict;
        return fromServer ?? {};
    }, [skipTLS, result.bundle_commands, result.bundle_commands_strict]);

    const scriptOneLiner = scriptCommands[downloader] ?? result.install_command;
    const bundleOneLiner = bundleCommands[downloader] ?? "";

    const bundleHint = (
        <Trans
            k={isWindows ? "enrollment:run.bundleHintWindows" : "enrollment:run.bundleHint"}
            parts={{ code: <Mono /> }}
        />
    );

    return (
        <div className="space-y-3" data-testid="enroll-wizard-run">
            <div style={{ fontSize: font.size.sm, color: palette.textSecondary }}>
                {t("enrollment:run.hint")}
                {isWindows && t("common:space") + t("enrollment:run.windows")}
                {(result.max_uses ?? 1) > 1 &&
                    t("common:space") + t("enrollment:issued.times", { count: result.max_uses ?? 1 })}
            </div>
            <Tabs value={tab} onValueChange={(v) => setTab(v as "script" | "bundle")}>
                <TabsList>
                    <TabsTrigger value="script">{scriptTabLabel}</TabsTrigger>
                    <TabsTrigger value="bundle">{t("enrollment:issued.bundle")}</TabsTrigger>
                </TabsList>
                <TabsContent value="script" className="mt-3 space-y-2">
                    <OptionsRow
                        downloader={downloader}
                        onDownloaderChange={setDownloader}
                        available={Object.keys(scriptCommands)}
                        targetOS={result.target_os}
                        skipTLS={skipTLS}
                        onSkipTLSChange={setSkipTLS}
                    />
                    <CopyBlock text={scriptOneLiner} />
                </TabsContent>
                <TabsContent value="bundle" className="mt-3 space-y-2">
                    <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                        {bundleHint}
                    </div>
                    <OptionsRow
                        downloader={downloader}
                        onDownloaderChange={setDownloader}
                        available={Object.keys(scriptCommands)}
                        targetOS={result.target_os}
                        skipTLS={skipTLS}
                        onSkipTLSChange={setSkipTLS}
                    />
                    <CopyBlock text={bundleOneLiner} />
                </TabsContent>
            </Tabs>
            <ThroughHosts result={result} />
            <p role="status" className="flex items-center gap-2 text-sm text-text-secondary">
                <StateSign state="running" />
                {t("prepare:arrived.waiting")}
            </p>
        </div>
    );
}

function OptionsRow({
    downloader,
    onDownloaderChange,
    available,
    targetOS,
    skipTLS,
    onSkipTLSChange,
}: {
    downloader: string;
    onDownloaderChange: (next: string) => void;
    available: string[];
    targetOS?: string;
    skipTLS: boolean;
    onSkipTLSChange: (next: boolean) => void;
}) {
    const t = useT();
    return (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <div className="flex items-center gap-2">
                <span style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                    {t("enrollment:issued.downloader")}
                </span>
                <DownloaderPicker
                    value={downloader}
                    onChange={onDownloaderChange}
                    available={available}
                    targetOS={targetOS}
                />
            </div>
            <label
                className="flex items-center gap-2"
                style={{ fontSize: font.size.xs, color: palette.textMuted, cursor: "pointer" }}
                title={t("enrollment:issued.skipTlsWhy")}
            >
                <Switch
                    checked={skipTLS}
                    onCheckedChange={onSkipTLSChange}
                    data-testid="skip-tls-toggle"
                />
                {t("enrollment:issued.skipTls")}
            </label>
        </div>
    );
}
