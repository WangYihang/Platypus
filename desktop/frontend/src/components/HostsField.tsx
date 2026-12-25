import { useId, useState } from "react";
import { X } from "lucide-react";
import { RadioGroup } from "radix-ui";
import { useQuery } from "@tanstack/react-query";

import RadioLine from "@/components/RadioLine";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { HOST_TAG_KEY_MAX, HOST_TAG_VALUE_MAX, listHostPage } from "@/lib/api";
import { hostName } from "@/lib/hostName";
import { DECIDED, useHostFilters } from "@/lib/queries/hosts";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

const KEY = /^[A-Za-z0-9_.:/-]+$/;
const keyOf = (tag: string) => tag.split("=", 1)[0]!;
const NAMES = 5;

interface Props {
    projectID: string;
    /** The tags of the hosts that somebody sees; undefined for every host. */
    value: string[] | undefined;
    onChange: (tags: string[] | undefined) => void;
}

// HostsField asks which hosts of a project somebody may access: all, or those
// that have all of some tags. Nothing is chosen while value is empty.
export default function HostsField({ projectID, value, onChange }: Props) {
    const t = useT();
    return (
        <fieldset className="grid gap-2">
            <legend className="mb-2 text-sm font-medium">{t("common:hostLimit.label")}</legend>
            <RadioGroup.Root
                aria-label={t("common:hostLimit.label")}
                value={value ? "chosen" : "all"}
                onValueChange={(v) => onChange(v === "all" ? undefined : [])}
                className="grid gap-2"
            >
                <RadioLine value="all">{t("common:hostLimit.all")}</RadioLine>
                <RadioLine value="chosen">{t("common:hostLimit.chosen")}</RadioLine>
            </RadioGroup.Root>
            {value && <Tags projectID={projectID} tags={value} onChange={onChange} />}
        </fieldset>
    );
}

function Tags({ projectID, tags, onChange }: { projectID: string; tags: string[]; onChange: (tags: string[]) => void }) {
    const t = useT();
    const id = useId();
    const [typed, setTyped] = useState("");
    const { data: known } = useHostFilters(projectID);
    const text = typed.trimStart();
    const bad = text !== "" && !KEY.test(keyOf(text).trimEnd());

    function add() {
        if (!text || bad) return;
        const key = keyOf(text).trimEnd();
        const rest = text.slice(keyOf(text).length + 1);
        // A host has a tag once, so another value takes the place of the first.
        onChange([...tags.filter((tag) => keyOf(tag) !== key), rest ? `${key}=${rest}` : key]);
        setTyped("");
    }

    return (
        <div className="ml-6 grid gap-2 text-sm">
            {tags.length > 0 && (
                <ul className="flex flex-wrap gap-2">
                    {tags.map((tag) => (
                        <li key={tag} className="max-w-full">
                            <Badge className="h-6 max-w-full font-mono font-normal text-text-primary">
                                <span className="truncate">{tag}</span>
                                <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon-xs"
                                    className="-mr-1.5 text-text-secondary"
                                    aria-label={t("common:hostLimit.remove", { tag })}
                                    onClick={() => onChange(tags.filter((other) => other !== tag))}
                                >
                                    <X />
                                </Button>
                            </Badge>
                        </li>
                    ))}
                </ul>
            )}
            <div className="flex gap-2">
                <Input
                    aria-label={t("common:hostLimit.tag")}
                    aria-invalid={bad}
                    aria-describedby={`${id}-hint`}
                    list={`${id}-known`}
                    placeholder={t("common:hostLimit.placeholder")}
                    className="font-mono"
                    maxLength={HOST_TAG_KEY_MAX + 1 + HOST_TAG_VALUE_MAX}
                    value={typed}
                    onChange={(e) => setTyped(e.target.value)}
                    // What was typed counts, also if the next click is on Save.
                    onBlur={add}
                    onKeyDown={(e) => {
                        if (e.key !== "Enter" || e.nativeEvent.isComposing || !text) return;
                        e.preventDefault();
                        add();
                    }}
                />
                <Button type="button" variant="outline" disabled={!text || bad} onClick={add}>
                    {t("common:actions.add")}
                </Button>
            </div>
            <datalist id={`${id}-known`}>
                {known?.tag.map(({ value }) => <option key={value} value={value} />)}
            </datalist>
            <p id={`${id}-hint`} className={bad ? "text-danger" : "text-text-muted"}>
                {bad ? t("common:hostLimit.bad") : tags.length > 0 ? t("common:hostLimit.every") : t("common:hostLimit.required")}
            </p>
            {tags.length > 0 && <Now projectID={projectID} tags={tags} />}
            <p className="text-text-muted">{t("common:hostLimit.wholeProject")}</p>
        </div>
    );
}

// Now is which hosts have the tags. Whoever manages users may not see them.
function Now({ projectID, tags }: { projectID: string; tags: string[] }) {
    const t = useT();
    const query = { tag: tags, status: DECIDED };
    const { data } = useQuery({ queryKey: [...qk.hostPages(projectID, query), "first"], queryFn: () => listHostPage(projectID, query), retry: false });
    const names = data?.items.slice(0, NAMES).map(hostName).join(t("common:listComma")) ?? "";
    const more = data ? data.total - Math.min(NAMES, data.items.length) : 0;
    return (
        <div className="grid gap-1 rounded-md border border-border px-3 py-2">
            {data && (
                <p role="status" className="wrap-anywhere">
                    {data.total === 0
                        ? t("common:hostLimit.none")
                        : more > 0
                          ? t("common:hostLimit.nowMore", { count: data.total, names, more })
                          : t("common:hostLimit.now", { count: data.total, names })}
                </p>
            )}
            <p className="text-text-muted">{t("common:hostLimit.others")}</p>
        </div>
    );
}
