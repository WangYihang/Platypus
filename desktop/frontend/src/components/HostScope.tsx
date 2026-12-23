import { useId } from "react";

import Field from "@/components/Field";
import Mono from "@/components/Mono";
import { Input } from "@/components/ui/input";
import type { AlertRuleScope } from "@/lib/api";
import { useHostFilters } from "@/lib/queries/hosts";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";

/** Which hosts an alert rule or an inspection covers, in words. */
export function ScopeText({ tag, not_tag }: AlertRuleScope) {
    const t = useT();
    if (!tag && !not_tag) return t("common:scope.all");
    return (
        <>
            {tag && !not_tag && <Mono>{tag}</Mono>}
            {tag && not_tag && <Trans k="common:scope.tagExcept" values={{ tag, except: not_tag }} parts={{ tag: <Mono /> }} />}
            {!tag && not_tag && <Trans k="common:scope.allExcept" values={{ except: not_tag }} parts={{ tag: <Mono /> }} />}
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
    const t = useT();
    const list = useId();
    const { data } = useHostFilters(projectID);
    return (
        <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("common:scope.only")} hint={t("common:scope.onlyHint")}>
                {/* i18n-ignore: a tag */}
                <Input list={list} className="font-mono" placeholder="env=prod" value={scope.tag ?? ""} onChange={(e) => onChange({ tag: e.target.value })} />
            </Field>
            <Field label={t("common:scope.exceptLabel")} hint={except.hint}>
                <Input list={list} className="font-mono" placeholder={except.example} value={scope.not_tag ?? ""} onChange={(e) => onChange({ not_tag: e.target.value })} />
            </Field>
            <datalist id={list}>{data?.tag.map(({ value }) => <option key={value} value={value} />)}</datalist>
        </div>
    );
}
