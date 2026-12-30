import { useMemo, useState } from "react";

import Mono from "../../../../components/Mono";
import { font, palette } from "../../../../layout/theme";
import { IssueInstallResponse } from "../../../../lib/api";
import StateSign from "@/components/StateSign";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import DownloaderPicker, { defaultDownloader } from "../DownloaderPicker";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";
import InstallCommand from "@/pages/enrollment/install/InstallCommand";
import LookOnlySwitch from "@/pages/enrollment/install/LookOnlySwitch";
import SkipTLSSwitch from "@/pages/enrollment/install/SkipTLSSwitch";
import ThroughHosts from "@/pages/enrollment/install/ThroughHosts";

interface Props {
    result: IssueInstallResponse;
}

// The install command, as a script and as a bundle. Both use the same token, so only one of
// them is to be run. The tool can be changed without a new token, for a host where one does
// not work, such as macOS's curl with the server's certificate. Once the
// host is online its progress comes in the place of this; "Done" before that starts the
// EnrollmentWaitBanner.
export default function RunStep({ result }: Props) {
    const t = useT();
    const [tab, setTab] = useState<"script" | "bundle">("script");
    const [downloader, setDownloader] = useState<string>(
        defaultDownloader(result.target_os),
    );
    const [skipTLS, setSkipTLS] = useState(result.skip_tls_verify);
    const [lookOnly, setLookOnly] = useState(false);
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
            <LookOnlySwitch os={result.target_os} checked={lookOnly} onChange={setLookOnly} />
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
                        result={result}
                        skipTLS={skipTLS}
                        onSkipTLSChange={setSkipTLS}
                    />
                    <InstallCommand text={scriptOneLiner} lookOnly={lookOnly} />
                </TabsContent>
                <TabsContent value="bundle" className="mt-3 space-y-2">
                    <div style={{ fontSize: font.size.xs, color: palette.textMuted }}>
                        {bundleHint}
                    </div>
                    <OptionsRow
                        downloader={downloader}
                        onDownloaderChange={setDownloader}
                        available={Object.keys(scriptCommands)}
                        result={result}
                        skipTLS={skipTLS}
                        onSkipTLSChange={setSkipTLS}
                    />
                    <InstallCommand text={bundleOneLiner} lookOnly={lookOnly} />
                </TabsContent>
            </Tabs>
            <ThroughHosts result={result} lookOnly={lookOnly} />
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
    result,
    skipTLS,
    onSkipTLSChange,
}: {
    downloader: string;
    onDownloaderChange: (next: string) => void;
    available: string[];
    result: IssueInstallResponse;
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
                    targetOS={result.target_os}
                />
            </div>
            <SkipTLSSwitch result={result} checked={skipTLS} onChange={onSkipTLSChange} />
        </div>
    );
}
