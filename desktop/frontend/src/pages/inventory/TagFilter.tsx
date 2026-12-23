import OptionSelect from "@/components/OptionSelect";
import { useT } from "@/i18n";
import { useHostFilters } from "@/lib/queries/hosts";

/** Limits a list over all hosts to those with a tag. */
export default function TagFilter({ projectID, value, onChange }: { projectID: string; value: string; onChange: (tag: string) => void }) {
    const t = useT();
    const { data } = useHostFilters(projectID);
    const tags = data?.tag.map((t) => t.value) ?? [];
    if (tags.length === 0 && !value) return null;
    if (value && !tags.includes(value)) tags.push(value);
    return (
        <OptionSelect
            size="sm"
            aria-label={t("problems:tagLabel")}
            value={value}
            onChange={onChange}
            options={[{ value: "", label: t("problems:allTags") }, ...tags]}
        />
    );
}
