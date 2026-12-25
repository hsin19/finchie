import { describe, expect, it } from "vite-plus/test";
import {
    addDays,
    formatBytes,
    isMonth,
    monthRange,
    monthsBetween,
    shiftMonth,
    shortDateTime,
    timeOfDay,
    today,
    weekday,
    yearlyDate,
} from "./dates";

describe("months", () => {
    it("validates", () => {
        expect([isMonth("2026-10"), isMonth("2026-13"), isMonth(null)]).toEqual([
            true,
            false,
            false,
        ]);
    });

    it("shifts across years", () => {
        expect([shiftMonth("2026-01", -1), shiftMonth("2026-12", 1)]).toEqual([
            "2025-12",
            "2027-01",
        ]);
    });

    it("knows the last day, leap years included", () => {
        expect(monthRange("2028-02")).toEqual({ from: "2028-02-01", to: "2028-02-29" });
        expect(monthRange("2026-10").to).toBe("2026-10-31");
    });

    it("lists newest first", () => {
        expect(monthsBetween("2026-08", "2026-10")).toEqual(["2026-10", "2026-09", "2026-08"]);
        expect(monthsBetween("2026-11", "2026-10")).toEqual([]);
    });
});

describe("days", () => {
    it("counts days across a month and a year", () => {
        expect([
            addDays("2026-11-13", 50),
            addDays("2026-12-31", 1),
            addDays("2026-03-01", -1),
        ]).toEqual(["2027-01-02", "2027-01-01", "2026-02-28"]);
    });

    it("leaves the year out only within this one", () => {
        expect([
            yearlyDate("2026-12-31", "2026-11-13"),
            yearlyDate("2030-01-02", "2026-11-13"),
        ]).toEqual(["12/31", "2030/01/02"]);
    });

    it("ignores the local time zone for a weekday, and takes today as the calendar day in Taipei, wherever the browser is", () => {
        expect(weekday("2026-10-16")).toBe("五");
        expect(today(new Date("2026-11-09T20:00:00Z"))).toBe("2026-11-10");
    });

    it("refuses a weekday of what is no date", () => {
        expect(() => weekday("")).toThrow("not a date");
    });

    it("tells a time in local time", () => {
        const at = new Date(2026, 10, 5, 7, 8, 3);
        expect([timeOfDay(at), shortDateTime(at.toISOString())]).toEqual([
            "07:08:03",
            "11/05 07:08",
        ]);
    });
});

it("says a size the short way", () => {
    expect([512, 12 * 1024, 1.5 * 1024 * 1024, 32 * 1024 * 1024].map(formatBytes)).toEqual([
        "512 B",
        "12 KB",
        "1.5 MB",
        "32 MB",
    ]);
});
