import { useState } from "react";
import { RadioGroup } from "radix-ui";

import CheckboxLabel from "@/components/CheckboxLabel";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import type { Project } from "@/lib/api";

interface Props {
    projects: readonly Project[];
    /** Undefined until somebody has chosen: nothing is chosen in advance. */
    value: "all" | string[] | undefined;
    onChange: (value: "all" | string[]) => void;
}

// More than this is a list to search in.
const SHORT = 8;

// ProjectsField is where a token works: everywhere, or in chosen projects.
export default function ProjectsField({ projects, value, onChange }: Props) {
    const t = useT();
    const some = Array.isArray(value) ? value : [];
    const mode = value === undefined ? "" : value === "all" ? "all" : "chosen";
    const radio = (id: string, label: string) => (
        <label className="flex min-h-6 cursor-pointer items-center gap-2 text-sm">
            <RadioGroup.Item
                value={id}
                className="size-4 shrink-0 rounded-full border border-border-strong outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 data-[state=checked]:border-text-primary"
            >
                <RadioGroup.Indicator className="flex items-center justify-center after:size-2 after:rounded-full after:bg-text-primary" />
            </RadioGroup.Item>
            {label}
        </label>
    );
    return (
        <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">{t("account:tokens.new.where")}</legend>
            <RadioGroup.Root
                aria-label={t("account:tokens.new.where")}
                value={mode}
                onValueChange={(v) => onChange(v === "all" ? "all" : some)}
                className="grid gap-2"
            >
                {radio("all", t("account:tokens.new.all"))}
                {radio("chosen", t("account:tokens.new.chosen"))}
            </RadioGroup.Root>
            {mode === "chosen" && <ProjectList projects={projects} chosen={some} onChange={onChange} />}
        </fieldset>
    );
}

function ProjectList({ projects, chosen, onChange }: { projects: readonly Project[]; chosen: string[]; onChange: (slugs: string[]) => void }) {
    const t = useT();
    const [search, setSearch] = useState("");
    const words = search.trim().toLowerCase();
    const known = projects.map((p) => ({ slug: p.slug, name: p.name, note: p.slug }));
    // Such as one that the user has left: it can be taken away here.
    const others = chosen
        .filter((slug) => !projects.some((p) => p.slug === slug))
        .map((slug) => ({ slug, name: slug, note: t("account:tokens.new.notIn") }));
    const shown = [...others, ...known].filter((p) => `${p.name} ${p.slug}`.toLowerCase().includes(words));
    return (
        <div className="ml-6 grid gap-2">
            {projects.length > SHORT && (
                <Input
                    type="search"
                    aria-label={t("account:tokens.new.search")}
                    placeholder={t("account:tokens.new.search")}
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                />
            )}
            {projects.length === 0 && <p className="text-sm text-text-secondary">{t("account:tokens.new.noProjects")}</p>}
            <div className="grid max-h-60 overflow-auto">
                {shown.map((p) => (
                    <CheckboxLabel
                        key={p.slug}
                        checked={chosen.includes(p.slug)}
                        onChange={(on) => onChange(on ? [...chosen, p.slug].sort() : chosen.filter((s) => s !== p.slug))}
                    >
                        <span className="py-1">
                            <span className="text-text-primary">{p.name}</span>{" "}
                            <span className="text-xs text-text-muted">{p.note}</span>
                        </span>
                    </CheckboxLabel>
                ))}
            </div>
        </div>
    );
}
