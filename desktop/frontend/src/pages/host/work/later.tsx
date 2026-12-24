import { type ComponentProps, Suspense } from "react";

import { lazyPart } from "@/components/lazyPart";
import { withTexts } from "@/i18n";

// Who works on a host, with its code loaded when it is needed: few hosts have
// somebody, and a question opens without it.

const Section = lazyPart(withTexts(() => import("./HostWork"), "tasks", "work"));
const Line = lazyPart(withTexts(() => import("./OthersAtWork"), "tasks", "work"));

export const HostWork = (props: ComponentProps<typeof Section>) => <Suspense fallback={null}><Section {...props} /></Suspense>;
export const OthersAtWork = (props: ComponentProps<typeof Line>) => <Suspense fallback={null}><Line {...props} /></Suspense>;
