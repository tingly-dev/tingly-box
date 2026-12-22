/**
 * The `t` a plain helper takes: a key alone, or a key with options. i18next's
 * `TFunction` is assignable to it, and so is a test's stand-in. Spelled as
 * overloads because, since i18next 27, `TFunction` no longer fits a
 * signature whose options may be `undefined`.
 */
export interface Translate {
    (key: string): string;
    (key: string, options: Record<string, unknown>): string;
}
