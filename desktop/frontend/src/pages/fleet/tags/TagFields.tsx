import { Input } from "@/components/ui/input";
import { HOST_TAG_KEY_MAX, HOST_TAG_VALUE_MAX } from "@/lib/api";

export interface TagInput {
    key: string;
    value: string;
}

// TagFields are the two boxes of a new tag: key = value.
export default function TagFields({ tag, onChange }: { tag: TagInput; onChange: (tag: TagInput) => void }) {
    return (
        <div className="flex items-center gap-2">
            <Input
                autoFocus
                aria-label="Tag key"
                placeholder="key"
                title="Letters, digits and - _ . : /"
                maxLength={HOST_TAG_KEY_MAX}
                value={tag.key}
                onChange={(e) => onChange({ ...tag, key: e.target.value })}
                className="h-8 font-mono"
            />
            <span className="text-text-muted">=</span>
            <Input
                aria-label="Tag value"
                placeholder="value, if any"
                maxLength={HOST_TAG_VALUE_MAX}
                value={tag.value}
                onChange={(e) => onChange({ ...tag, value: e.target.value })}
                className="h-8 font-mono"
            />
        </div>
    );
}
