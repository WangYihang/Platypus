import Card from "@/components/Card";
import Mono from "@/components/Mono";
import SettingRow from "@/components/SettingRow";
import { Badge } from "@/components/ui/badge";
import type { MCPInfo } from "@/lib/api";

// ServerAllows shows the server's settings for AI agents. They are options
// the server is started with: nothing here changes them.
export default function ServerAllows({ info }: { info: MCPInfo }) {
    const rows = [
        {
            label: "AI agents can connect",
            on: info.enabled,
            setting: "--mcp-enabled",
            description: "The MCP address of this server.",
        },
        {
            label: "Run commands",
            on: info.settings.exec,
            setting: "--mcp-allow-exec",
            description: "Only for agents you give this access.",
        },
        {
            label: "Collect inventory again",
            on: info.settings.actions,
            setting: "--mcp-allow-actions",
            description: "An agent may have a host collect its data now instead of reading what is stored.",
        },
        {
            label: "Show secret values",
            on: info.settings.secret_values,
            setting: "--mcp-allow-secret-values",
            description: "Values of environment variables. While this is off, every value is masked.",
        },
    ];
    return (
        <Card
            flush
            data-testid="mcp-settings"
            footer="Whoever runs the server sets these when starting it. They cannot be changed here."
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
                        {r.on ? "On" : "Off"}
                    </Badge>
                </SettingRow>
            ))}
            </div>
        </Card>
    );
}
