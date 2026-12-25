import type { Plugin } from "vite";

const AWAIT = "await _checkWebCodecsH264DecodeSupport()";

/** noVNC waits at its top level for whether the browser reads H.264, which the
 *  server never lets a desktop send. A module that waits makes the bundler put
 *  shared code into the first load. */
export function novncWithoutH264(): Plugin {
    return {
        name: "novnc-without-h264",
        transform: {
            filter: { id: /@novnc\/novnc\/core\/util\/browser\.js$/ },
            handler(code) {
                if (!code.includes(AWAIT)) this.error(`noVNC has changed: "${AWAIT}" is gone`);
                return { code: code.replace(AWAIT, "false"), map: null };
            },
        },
    };
}
