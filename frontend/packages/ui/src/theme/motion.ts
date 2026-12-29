// Durations and easing for UI transitions, so a hover and a fold do not each
// pick their own number (the app had eight spellings of "about 150ms").
//
//   fast      120ms - hover / focus feedback: opacity, colour, border, background
//   base      180ms - something moving: a chevron turning, a panel sliding, the
//                     rail changing width, a card lifting
//   slow      300ms - a large block opening or a bar filling (Collapse of a
//                     whole config panel, quota bar width)
//   highlight 600ms - a "look here" flash fading out (focus ring on a message)
//
// Infinite loops (spinners, pulses) and one-off WAAPI outlines are not
// transitions and keep their own keyframes; chart libraries keep their intro
// animation. Everything else that is written as `transition:` goes through
// `transition()` below; `scripts/check-style-literals.mjs` enforces it.
export const motion = {
  duration: { fast: 120, base: 180, slow: 300, highlight: 600 },
  easing: { standard: 'cubic-bezier(0.2, 0, 0, 1)' },
} as const;

type Speed = keyof typeof motion.duration;

/** `transition` value for one or more properties, e.g. `transition('transform', 'base')`. */
export const transition = (property: string | string[], speed: Speed = 'fast'): string =>
  (Array.isArray(property) ? property : [property])
    .map((p) => `${p} ${motion.duration[speed]}ms ${motion.easing.standard}`)
    .join(', ');

/** Properties at different speeds in one value: `transitions({ fast: ['color'], base: ['transform'] })`. */
export const transitions = (bySpeed: Partial<Record<Speed, string[]>>): string =>
  (Object.entries(bySpeed) as [Speed, string[]][]).map(([speed, props]) => transition(props, speed)).join(', ');

/** A card that changes colour on hover and lifts: border, background, opacity fast; shadow and lift base. */
export const cardTransition = transitions({
  fast: ['border-color', 'background-color', 'opacity'],
  base: ['box-shadow', 'transform'],
});
