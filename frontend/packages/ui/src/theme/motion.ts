// Durations and easing for UI transitions, so a hover and a fold do not each
// pick their own number (the app had eight spellings of "about 150ms").
//
//   fast 120ms - hover / focus feedback: opacity, colour
//   base 180ms - something moving: a chevron turning, a panel sliding
export const motion = {
  duration: { fast: 120, base: 180 },
  easing: { standard: 'cubic-bezier(0.2, 0, 0, 1)' },
} as const;

/** `transition` value for one or more properties, e.g. `transition('transform', 'base')`. */
export const transition = (property: string | string[], speed: keyof typeof motion.duration = 'fast'): string =>
  (Array.isArray(property) ? property : [property])
    .map((p) => `${p} ${motion.duration[speed]}ms ${motion.easing.standard}`)
    .join(', ');
