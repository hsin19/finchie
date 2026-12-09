import {
    describe,
    expect,
    it,
} from "vitest";
import { wholeNumber } from "./numbers.js";

describe("wholeNumber", () => {
    it("reads digits as the number they write", () => {
        expect(wholeNumber("42")).toBe(42);
        expect(wholeNumber("07")).toBe(7);
        expect(wholeNumber("0")).toBe(0);
    });

    it("is NaN for nothing, a sign, a decimal point, or anything but digits", () => {
        for (const text of [null, undefined, "", "-6552.97", "-3", "+3", "2.5", "1e3", " 3", "3 ", "abc"]) {
            expect(wholeNumber(text)).toBeNaN();
        }
    });
});
