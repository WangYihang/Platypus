import Card from "@/components/Card";
import Mono from "@/components/Mono";
import SettingRow from "@/components/SettingRow";
import { Badge } from "@/components/ui/badge";
import type { MCPInfo } from "@/lib/api";
import { useT } from "@/i18n";

// ServerAllows shows the server's settings for AI agents. They are options
// the server is started with: nothing here changes them.
export default function ServerAllows({ info }: { info: MCPInfo }) {
    const t = useT();
    const rows = [
        {
            label: t("account:agents.server.connect"),
            on: info.enabled,
            setting: "--mcp-enabled",
            description: t("account:agents.server.connectNote"),
        },
        {
            label: t("account:agents.server.exec"),
            on: info.settings.exec,
            setting: "--mcp-allow-exec",
            description: t("account:agents.server.execNote"),
        },
        {
            label: t("account:agents.server.collect"),
            on: info.settings.actions,
            setting: "--mcp-allow-actions",
            description: t("account:agents.server.collectNote"),
        },
        {
            label: t("account:agents.server.secrets"),
            on: info.settings.secret_values,
            setting: "--mcp-allow-secret-values",
            description: t("account:agents.server.secretsNote"),
        },
    ];
    return (
        <Card
            flush
            data-testid="mcp-settings"
            footer={t("account:agents.server.footer")}
        >
            <div className="px-4">
            {rows.map((r, i) => (
                <SettingRow
                    key={r.setting}
                    label={r.label}
                    borderless={i === rows.length - 1}
                    description={
                        <>
                            {r.description} <Mono>{r.setting}</Mono>
                        </>
                    }
                >
                    <Badge tone={r.on ? "success" : "neutral"} dot>
                        {r.on ? t("account:agents.server.on") : t("account:agents.server.off")}
                    </Badge>
                </SettingRow>
            ))}
            </div>
        </Card>
    );
}
