import i18n from 'i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import { initReactI18next } from 'react-i18next';
import { en } from './en';
import { ru } from './ru';
import { zh } from './zh';
import { COMPOSER_NS, composerLocales } from '@tingly/composer';
import transcriptEn from '@tingly/transcript/locales/en';
import transcriptRu from '@tingly/transcript/locales/ru';
import transcriptZh from '@tingly/transcript/locales/zh';

export const LANGUAGES = [
    { code: 'en', label: 'English' },
    { code: 'zh', label: '简体中文' },
    { code: 'ru', label: 'Русский' },
] as const;

void i18n
    .use(LanguageDetector)
    .use(initReactI18next)
    .init({
        // The app's own strings live in the `projects` namespace, so a host
        // (Tingly Box) can load them next to its own without key clashes. The
        // shared transcript reads the host's default namespace
        // (projects.transcript.*), so the standalone app puts it there too.
        resources: {
            en: { projects: en, translation: transcriptEn, [COMPOSER_NS]: composerLocales.en },
            zh: { projects: zh, translation: transcriptZh, [COMPOSER_NS]: composerLocales.zh },
            ru: { projects: ru, translation: transcriptRu, [COMPOSER_NS]: composerLocales.ru },
        },
        ns: ['projects', 'translation', COMPOSER_NS],
        defaultNS: 'projects',
        // The transcript reads the default namespace (it names none).
        fallbackNS: 'translation',
        fallbackLng: 'en',
        supportedLngs: ['en', 'zh', 'ru'],
        nonExplicitSupportedLngs: true,
        interpolation: { escapeValue: false },
        detection: { order: ['localStorage', 'navigator'], lookupLocalStorage: 'tingly-project.lang', caches: ['localStorage'] },
    });

export default i18n;
