import { expect, it } from "vite-plus/test";
import { compact, niceStep } from "./chart";

it("rounds a step up to 1, 2, or 5 times a power of ten, or the next power of ten past 5", () => {
    expect([
        niceStep(40000, 4),
        niceStep(45000, 4),
        niceStep(150000, 3),
        niceStep(9000, 4),
    ]).toEqual([10000, 20000, 50000, 5000]);
    expect(niceStep(240, 4)).toBe(100);
});

it("writes thousands as K, below zero too", () => {
    expect([compact(20000), compact(-1500), compact(500)]).toEqual(["20K", "-1.5K", "500"]);
});
