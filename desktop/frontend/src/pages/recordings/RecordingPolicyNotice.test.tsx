import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";

import RecordingPolicyNotice, { emptyRecordingsDescription } from "./RecordingPolicyNotice";

describe("RecordingPolicyNotice", () => {
    it("renders nothing when recording is on and kept forever", () => {
        const { container } = render(
            <RecordingPolicyNotice policy={{ recording_enabled: true, retention_days: 0 }} />,
        );
        expect(container).toBeEmptyDOMElement();
    });

    it("renders nothing before the list has loaded", () => {
        const { container } = render(<RecordingPolicyNotice />);
        expect(container).toBeEmptyDOMElement();
    });

    it("says recording is off", () => {
        render(<RecordingPolicyNotice policy={{ recording_enabled: false, retention_days: 0 }} />);
        expect(screen.getByText("Terminal recording is turned off")).toBeInTheDocument();
        expect(screen.getByText(/New terminal sessions are not recorded/)).toBeInTheDocument();
        expect(screen.queryByText(/deleted automatically/)).not.toBeInTheDocument();
    });

    it("says when old recordings are deleted", () => {
        render(<RecordingPolicyNotice policy={{ recording_enabled: true, retention_days: 90 }} />);
        expect(screen.getByText("Recordings are kept for a limited time")).toBeInTheDocument();
        expect(screen.getByText(/more than 90 days ago are\s+deleted automatically/)).toBeInTheDocument();
    });

    it("does not promise recordings in the empty state while recording is off", () => {
        expect(emptyRecordingsDescription({ recording_enabled: false, retention_days: 90 })).toMatch(/turned off/);
        expect(emptyRecordingsDescription(undefined)).toMatch(/will appear here/);
    });
});
