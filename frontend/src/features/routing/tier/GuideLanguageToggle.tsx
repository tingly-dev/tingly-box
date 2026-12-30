import { Box, Tooltip } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { SUPPORTED_LANGUAGES, resolveLanguage } from '@/i18n';

/**
 * Compact language switcher for guide dialogs (EntryGuideDialog, TierGuideDialog).
 *
 * These dialogs are modal (fullScreen on mobile) and sit on top of the
 * ActivityBar's language button, so users can get stuck mid-guide with the
 * wrong language and no way to switch without closing the dialog. This gives
 * the guide its own always-visible toggle, reusing the same
 * i18n.changeLanguage + localStorage persistence as ActivityBar.
 */
export const GuideLanguageToggle: React.FC = () => {
    const { t, i18n } = useTranslation();
    const current = resolveLanguage(i18n.language);

    const changeLanguage = (lng: string) => {
        if (i18n.language === lng) return;
        i18n.changeLanguage(lng);
        localStorage.setItem('i18nextLng', lng);
    };

    return (
        <Tooltip title={t('system.language.title')}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
                {SUPPORTED_LANGUAGES.map(({ code, labelKey }) => {
                    const selected = current === code;
                    return (
                        <Tag key={code} label={t(labelKey)} onClick={() => changeLanguage(code)} size="lg" tone={selected ? 'primary' : 'neutral'} look={selected ? 'soft' : 'outline'} />
                    );
                })}
            </Box>
        </Tooltip>
    );
};

export default GuideLanguageToggle;
