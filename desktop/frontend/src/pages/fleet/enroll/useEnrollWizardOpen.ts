import { useSearchParams } from "react-router-dom";

// Whether the wizard is open, as `?enroll=1` in the address, so that it can be linked.
// setOpen(false, { key: "await", value: "enroll" }) closes it and starts the
// EnrollmentWaitBanner in one history entry.
export function useEnrollWizardOpen(): {
    open: boolean;
    setOpen: (next: boolean, extraParam?: { key: string; value: string }) => void;
} {
    const [params, setParams] = useSearchParams();
    const open = params.get("enroll") === "1";

    function setOpen(
        next: boolean,
        extraParam?: { key: string; value: string },
    ) {
        const out = new URLSearchParams(params);
        if (next) {
            out.set("enroll", "1");
        } else {
            out.delete("enroll");
        }
        if (extraParam) out.set(extraParam.key, extraParam.value);
        setParams(out, { replace: true });
    }

    return { open, setOpen };
}
