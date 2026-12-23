import type { ComponentProps } from "react";

import OptionSelect from "@/components/OptionSelect";
import type { RoleChoice } from "@/lib/api";
import { translated } from "@/i18n";

type Props = Omit<ComponentProps<typeof OptionSelect>, "options"> & {
    roles: readonly RoleChoice[] | undefined;
    // The value is a role someone has: it is fixed if the caller may not
    // give it, as they may not take it away either.
    held?: boolean;
};

// RoleSelect offers the roles the caller may give.
export default function RoleSelect({ roles = [], held, value, disabled, ...props }: Props) {
    const options = roles
        .filter((r) => r.assignable || (held && r.slug === value))
        .map((r) => ({ value: r.slug, label: translated("common:roles", r.slug, r.name) }));
    if (held && !roles.some((r) => r.slug === value)) options.unshift({ value, label: translated("common:roles", value, value) });
    const fixed = held && !roles.some((r) => r.slug === value && r.assignable);
    return <OptionSelect {...props} value={value} options={options} disabled={disabled || fixed} />;
}
