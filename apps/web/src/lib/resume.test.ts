import {
    expect,
    it,
} from "vite-plus/test";
import { absence } from "./resume.js";

const MINUTE = 60_000;

/** An absence of five minutes, and the clock it reads. */
function setup(hidden = false) {
    const clock = { now: 0 };
    return { clock, away: absence(5 * MINUTE, { hidden, now: () => clock.now }) };
}

it("says the app is back once it was out of sight long enough, but lets a glance at another app pass", () => {
    const { clock, away } = setup();
    expect(away.change(true)).toBe(false);
    clock.now += 5 * MINUTE;
    expect(away.change(false)).toBe(true);
    away.change(true);
    clock.now += 4 * MINUTE;
    expect(away.change(false)).toBe(false);
});

it("counts from when the app went out of sight, not from the last time it was told so", () => {
    const { clock, away } = setup();
    away.change(true);
    clock.now += 4 * MINUTE;
    away.change(true);
    clock.now += MINUTE;
    expect(away.change(false)).toBe(true);
});

it("starts over after each return", () => {
    const { clock, away } = setup();
    away.change(true);
    clock.now += 10 * MINUTE;
    away.change(false);
    expect(away.change(false)).toBe(false);
    away.change(true);
    clock.now += MINUTE;
    expect(away.change(false)).toBe(false);
});

it("counts a page opened out of sight as away since it opened", () => {
    const { clock, away } = setup(true);
    clock.now += 5 * MINUTE;
    expect(away.change(false)).toBe(true);
});
