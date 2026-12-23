import { afterAll, describe, expect, it } from 'vitest';
import i18n, { i18nReady } from './index';
import en from './locales/en';
import zh from './locales/zh';
import ru from './locales/ru';
import { zh as projectsZh } from '@tingly/projects/locales/zh';
import { ru as projectsRu } from '@tingly/projects/locales/ru';

const probe = 'common.save';
const lookup = (bundle: object): string => probe.split('.').reduce<any>((o, k) => o?.[k], bundle);

describe('lazy locales', () => {
    afterAll(() => i18n.changeLanguage('en'));

    it('starts in English with only the bundled locale loaded', async () => {
        await i18nReady;
        expect(i18n.language).toBe('en');
        expect(i18n.t(probe)).toBe(lookup(en));
        expect(i18n.hasResourceBundle('zh', 'translation')).toBe(false);
        expect(i18n.hasResourceBundle('ru', 'translation')).toBe(false);
    });

    it.each([['zh', zh], ['ru', ru]] as const)('loads %s on changeLanguage and only then flips the language', async (code, bundle) => {
        expect(lookup(bundle)).not.toBe(lookup(en));
        await i18n.changeLanguage(code);
        expect(i18n.language).toBe(code);
        expect(i18n.t(probe)).toBe(lookup(bundle));
    });

    it('keeps a namespace added by hand (not a locale file)', async () => {
        i18n.addResourceBundle('en', 'extra', { hello: 'hi' }, true, true);
        await i18n.changeLanguage('en');
        expect(i18n.t('hello', { ns: 'extra' })).toBe('hi');
    });

    it('loads the Projects namespace on demand, for the languages in use only', async () => {
        await i18n.changeLanguage('zh');
        expect(i18n.hasResourceBundle('zh', 'projects')).toBe(false);
        await i18n.loadNamespaces('projects');
        expect(i18n.t('nav.chats', { ns: 'projects' })).toBe(projectsZh.nav.chats);
        // English is the fallback, so it comes too; Russian does not.
        expect(i18n.hasResourceBundle('en', 'projects')).toBe(true);
        expect(i18n.hasResourceBundle('ru', 'projects')).toBe(false);
        // A switch fetches the new language before it flips.
        await i18n.changeLanguage('ru');
        expect(i18n.t('nav.chats', { ns: 'projects' })).toBe(projectsRu.nav.chats);
    });
});
