import { useState } from "react";
import { Link } from "react-router-dom";

import Card from "@/components/Card";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import { listWords } from "@/lib/listWords";
import type { AccessData } from "@/pages/access/useAccessData";

import { type Template, TEMPLATES, wanted } from "./templates";

interface Props {
    data: AccessData;
    permissions: readonly string[];
    onChange: (permissions: string[]) => void;
}

// TemplateCard starts a token from a template. It gives only what the user
// holds, and says what is left out.
export default function TemplateCard({ data, permissions, onChange }: Props) {
    const t = useT();
    const [picked, setPicked] = useState<Template>("empty");
    const given = (template: Template) => wanted(template, data.levels).filter((p) => data.held.has(p));
    const fits = (template: Template) => given(template).join() === permissions.join();
    // Two may give the same to somebody who holds little: the one picked counts.
    const now = [picked, ...TEMPLATES].find(fits);
    const missing = now ? wanted(now, data.levels).filter((p) => !data.held.has(p)) : [];
    return (
        <Card
            header={t("account:tokens.template.title")}
            actions={<span className="text-xs text-text-secondary">{t("account:tokens.template.note")}</span>}
        >
            <div className="grid gap-2">
                <ToggleGroup
                    type="single"
                    variant="outline"
                    size="sm"
                    aria-label={t("account:tokens.template.title")}
                    value={now ?? ""}
                    onValueChange={(v) => {
                        if (!v) return;
                        setPicked(v as Template);
                        onChange(given(v as Template));
                    }}
                >
                    {TEMPLATES.map((id) => (
                        <ToggleGroupItem key={id} value={id} disabled={id !== "empty" && given(id).length === 0}>
                            {t(`account:tokens.template.${id}`)}
                        </ToggleGroupItem>
                    ))}
                </ToggleGroup>
                {missing.length > 0 && (
                    <p className="text-xs text-text-secondary">
                        {t("account:tokens.template.missing", { missing: listWords(missing) })}
                    </p>
                )}
                <p className="text-xs text-text-secondary">
                    <Trans
                        k="account:tokens.template.agents"
                        parts={{ agents: <Link to="/account/ai-agents/connect" className="underline" /> }}
                    />
                </p>
            </div>
        </Card>
    );
}
