/**
 * A whole number written in digits, read from a URL or from storage: an id, a page, a month. NaN for anything
 * else, a sign or a decimal point included, so an amount, a decimal string that stays one (#lib/money.js), does
 * not pass for one.
 */
export function wholeNumber(text: string | null | undefined): number {
    // eslint-disable-next-line finchie/no-number-from-string -- digits only, checked just before
    return text != null && /^\d+$/.test(text) ? Number(text) : NaN;
}
