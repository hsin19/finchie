import { expect, it } from "vite-plus/test";
import { wholeNumber } from "./numbers.js";

it("reads digits as the number they write", () => {
    expect(["42", "07", "0"].map(wholeNumber)).toEqual([42, 7, 0]);
});

it("is NaN for nothing, a sign, a decimal point, or anything but digits", () => {
    for (const text of [
        null,
        undefined,
        "",
        "-6552.97",
        "-3",
        "+3",
        "2.5",
        "1e3",
        " 3",
        "3 ",
        "abc",
    ])
        expect(wholeNumber(text)).toBeNaN();
});
