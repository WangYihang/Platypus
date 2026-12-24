import { lazyPart } from "@/components/lazyPart";
import { withTexts } from "@/i18n";

// Few people need it, and only once.
export default lazyPart(withTexts(() => import("./RestoreBackup"), "onboarding"));
