// Format large numbers compactly (999, 50K, 1.5M, 20.4B, 1.1T).
//
// Backed by Intl's compact notation instead of a hand-rolled unit ladder: a
// manual "divide, then toFixed" approach rounds within the chosen unit and
// can strand a value just below a boundary — e.g. 999999 divided by 1e3 and
// rounded to 0 decimals gives "1000K" instead of carrying into "1M". Intl
// rounds to the target significant digits first and picks the unit that
// carry produces, so boundary values always land in the right unit.
const compactNumberFormatter = new Intl.NumberFormat('en-US', {
    notation: 'compact',
    compactDisplay: 'short',
    maximumSignificantDigits: 3,
});

export const formatNumber = (n: number): string => compactNumberFormatter.format(n);

const exactNumberFormatter = new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 });

// Compact value with the exact one beside it, for chart tooltips where the
// precise count matters: "1.23M (1,234,567)". Below 1,000 compact notation
// adds nothing (and would round 12.34 to 12.3), so the exact value is shown alone.
export const formatNumberWithExact = (n: number): string =>
    Math.abs(n) < 1000 ? exactNumberFormatter.format(n) : `${formatNumber(n)} (${exactNumberFormatter.format(n)})`;
