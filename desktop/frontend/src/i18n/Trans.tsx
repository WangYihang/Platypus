import type { ReactElement } from "react";
import { Trans as I18nTrans } from "react-i18next";

import { type TextKey, useT } from ".";

interface Props {
    k: TextKey;
    values?: Record<string, string | number>;
    /** The elements by their tag in the text: "Run <code>ls</code>". */
    parts: Record<string, ReactElement>;
}

/** A text with elements in it. */
export default function Trans({ k, values, parts }: Props) {
    const t = useT();
    return <I18nTrans t={t as never} i18nKey={k as never} values={values} count={values?.count as number} components={parts} />;
}
