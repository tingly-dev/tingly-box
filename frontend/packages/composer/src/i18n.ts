import { en } from './locales/en';
import { ru } from './locales/ru';
import { zh } from './locales/zh';

/** The i18next namespace the composer reads its strings from. */
export const COMPOSER_NS = 'composer';

/**
 * The composer's strings by language. A host adds them under COMPOSER_NS,
 * e.g. `i18n.addResourceBundle(lang, COMPOSER_NS, composerLocales[lang])`, or
 * loads `@tingly/composer/locales/<lang>` lazily.
 */
export const composerLocales = { en, zh, ru } as const;
