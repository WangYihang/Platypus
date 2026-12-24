import type * as api from "./schema.gen";

// When something runs by itself: inspections and scripts.

export const WEEKDAYS = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"] as const;

export type Schedule = api.Schedule & Required<Pick<api.Schedule, "every" | "at" | "time_zone">>;

/** What is sent to the server: {} for none. */
export type ScheduleField = Schedule | Record<string, never>;
