import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";

import RecordingPolicyNotice, { emptyRecordingsDescription } from "./RecordingPolicyNotice";

describe("RecordingPolicyNotice", () => {
    it("says that they are kept forever and can have passwords in them", () => {
        render(<RecordingPolicyNotice policy={{ recording_enabled: true, retention_days: 0 }} />);
        expect(screen.getByText("Recordings are kept forever and can contain typed passwords")).toBeInTheDocument();
    });

    it("renders nothing before the list has loaded", () => {
        const { container } = render(<RecordingPolicyNotice />);
        expect(container).toBeEmptyDOMElement();
    });

    it("says recording is off", () => {
        render(<RecordingPolicyNotice policy={{ recording_enabled: false, retention_days: 0 }} />);
        expect(screen.getByText("Recording is turned off")).toBeInTheDocument();
        expect(screen.getByText(/New terminal sessions are not recorded/)).toBeInTheDocument();
        expect(screen.queryByText(/deleted automatically/)).not.toBeInTheDocument();
    });

    it("says when old recordings are deleted", () => {
        render(<RecordingPolicyNotice policy={{ recording_enabled: true, retention_days: 90 }} />);
        expect(screen.getByText("Recordings are kept for 90 days and can contain typed passwords")).toBeInTheDocument();
    });

    it("does not promise recordings in the empty state while recording is off", () => {
        expect(emptyRecordingsDescription({ recording_enabled: false, retention_days: 90 })).toMatch(/turned off/);
        expect(emptyRecordingsDescription(undefined)).toMatch(/will appear here/);
    });
});
