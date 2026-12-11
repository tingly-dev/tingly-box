// Strings that scripts put on the page, per language. The page's language is
// its `<html lang>` (src/products.ts, LANGS); the markup itself is written per
// language in each page's index.html.
import { langOf } from '../products';

export type Text = { en: string; zh: string };

let cached: 'en' | 'zh' | undefined;

/** The page's language id. */
export function pageLang(): 'en' | 'zh' {
  cached ??= langOf(document.documentElement.lang).id === 'zh' ? 'zh' : 'en';
  return cached;
}

/** `text` in the page's language. */
export const tr = (text: Text): string => text[pageLang()];
