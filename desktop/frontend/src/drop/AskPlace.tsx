import { type FormEvent, useState } from "react";

import Field from "@/components/Field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

import { useCheckedFolder } from "./checkedFolder";
import { type DropPlaces, type Place, whyAsked } from "./place";

interface Props {
    projectId: string;
    places: DropPlaces;
    host: string;
    account?: string;
    count: number;
    /** typed: it is not the folder of one of the people. */
    onChoose: (folder: string, ticket: string, typed: boolean) => void;
    onCancel: () => void;
}

/** The account without the domain or computer that Windows puts before it. */
const plain = (name: string) => name.split("\\").pop()!.toLowerCase();

/** AskPlace asks for the folder, or for the person whose desktop it is. */
export default function AskPlace({ projectId, places, host, account, count, onChoose, onCancel }: Props) {
    const t = useT();
    const people = (places.people ?? []).filter((p) => p.folder);
    const [who, setWho] = useState<Place | "other" | undefined>(
        people.length ? people.find((p) => account && plain(p.user) === plain(account)) : "other",
    );
    const { folder, doubt, checking, type, check } = useCheckedFolder(projectId, places.agent_id, places.folder);
    const typed = who === "other";
    const ready = typed ? folder.trim() !== "" : who !== undefined;

    function submit(e: FormEvent) {
        e.preventDefault();
        if (typed) void check((path) => onChoose(path, places.drop_ticket, true));
        else if (who) onChoose(who.folder, who.drop_ticket, false);
    }
    const choice = (value: string, label: string, path?: string) => (
        <ToggleGroupItem key={value} value={value} className="h-8 w-full justify-start gap-2 px-2 font-normal data-[state=on]:border-info">
            <span className="shrink-0">{label}</span>
            {path && (
                <span className="ml-auto truncate font-mono text-xs text-muted-foreground" title={path}>
                    {path}
                </span>
            )}
        </ToggleGroupItem>
    );
    return (
        <form className="flex flex-col gap-3" onSubmit={submit}>
            <div className="flex flex-col gap-1">
                <p className="font-medium">{people.length ? t("drop:who") : t("drop:title", { count })}</p>
                <p className="text-xs break-words text-muted-foreground">{people.length ? t("drop:whoText") : whyAsked(places, host)}</p>
            </div>
            {people.length > 0 && (
                <ToggleGroup
                    type="single"
                    variant="outline"
                    orientation="vertical"
                    spacing={1}
                    aria-label={t("drop:who")}
                    className="max-h-40 w-full flex-col overflow-y-auto"
                    value={who === "other" ? who : who ? String(people.indexOf(who)) : ""}
                    onValueChange={(value) => value && setWho(people[Number(value)] ?? "other")}
                >
                    {people.map((p, i) => choice(String(i), p.user, p.folder))}
                    {choice("other", t("drop:elsewhere"))}
                </ToggleGroup>
            )}
            {typed && (
                <>
                    <Field label={t("drop:folder", { host })} hint={places.user ? t("drop:owner", { user: places.user }) : undefined}>
                        <Input
                            className="font-mono"
                            spellCheck={false}
                            autoComplete="off"
                            value={folder}
                            readOnly={checking}
                            onChange={(e) => type(e.target.value)}
                        />
                    </Field>
                    {doubt && <Doubt doubt={doubt} folder={folder.trim()} host={host} />}
                </>
            )}
            <div className="flex justify-end gap-2">
                <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
                    {t("common:actions.cancel")}
                </Button>
                <Button type="submit" size="sm" disabled={!ready || checking}>
                    {typed && doubt === "new" ? t("drop:createAndUpload") : t("drop:upload", { count })}
                </Button>
            </div>
        </form>
    );
}

function Doubt({ doubt, folder, host }: { doubt: "new" | "unknown"; folder: string; host: string }) {
    const t = useT();
    return (
        <p role="alert" className="text-xs break-words text-warning">
            {doubt === "new" ? (
                <Trans k="drop:newFolder" values={{ folder, host }} parts={{ path: <span className="font-mono break-all" /> }} />
            ) : (
                t("drop:maybeNewFolder")
            )}
        </p>
    );
}
