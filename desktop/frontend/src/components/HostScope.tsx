import { useId } from "react";

import Field from "@/components/Field";
import Mono from "@/components/Mono";
import { Input } from "@/components/ui/input";
import type { AlertRuleScope } from "@/lib/api";
import { useHostFilters } from "@/lib/queries/hosts";

/** Which hosts an alert rule or an inspection covers, in words. */
export function ScopeText({ tag, not_tag }: AlertRuleScope) {
    if (!tag && !not_tag) return "All hosts";
    return (
        <>
            {tag ? <Mono>{tag}</Mono> : "All"}
            {not_tag && (
                <>
                    {" "}
                    except <Mono>{not_tag}</Mono>
                </>
            )}
        </>
    );
}

/** ScopeFields choose them. A tag need not exist yet. */
export function ScopeFields({
    projectID,
    scope,
    except,
    onChange,
}: {
    projectID: string;
    scope: AlertRuleScope;
    /** What to leave hosts out for. */
    except: { example: string; hint: string };
    onChange: (change: AlertRuleScope) => void;
}) {
    const list = useId();
    const { data } = useHostFilters(projectID);
    return (
        <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Only hosts with the tag" hint="A key, or key=value. Empty: all hosts.">
                <Input list={list} className="font-mono" placeholder="env=prod" value={scope.tag ?? ""} onChange={(e) => onChange({ tag: e.target.value })} />
            </Field>
            <Field label="Except hosts with the tag" hint={except.hint}>
                <Input list={list} className="font-mono" placeholder={except.example} value={scope.not_tag ?? ""} onChange={(e) => onChange({ not_tag: e.target.value })} />
            </Field>
            <datalist id={list}>{data?.tag.map((t) => <option key={t.value} value={t.value} />)}</datalist>
        </div>
    );
}
