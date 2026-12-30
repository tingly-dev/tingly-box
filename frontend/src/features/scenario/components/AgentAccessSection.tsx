import { Box, Typography } from '@mui/material';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { fontMono } from '@tingly/ui/theme/fonts';
import ConfigRow from '@tingly/ui/components/ConfigRow';
import { SCENARIO_HEADER_CONTENT_MAX_WIDTH } from './ScenarioCardHeader';
import SectionCard, { useChevronGutter } from '@tingly/ui/components/SectionCard';

const PREF_KEY = (scenario: string) => `agent-access-expanded-${scenario}`;

const readPref = (scenario: string): boolean | null => {
    try {
        const v = localStorage.getItem(PREF_KEY(scenario));
        return v === 'true' ? true : v === 'false' ? false : null;
    } catch {
        return null; // storage unavailable: just follow the default
    }
};

/**
 * Whether the connection section is open. It always sits in the same place on
 * the page; what changes is how much of it shows. `defaultExpanded` (not
 * connected yet, or the client's config is out of date) decides until the user
 * opens or closes it themselves — that choice is remembered on this machine.
 */
export function useAccessExpanded(scenario: string, defaultExpanded: boolean) {
    const [pref, setPref] = useState<boolean | null>(() => readPref(scenario));
    const expanded = pref ?? defaultExpanded;
    const toggle = useCallback(() => {
        const next = !expanded;
        setPref(next);
        try {
            localStorage.setItem(PREF_KEY(scenario), String(next));
        } catch { /* best-effort */ }
    }, [expanded, scenario]);
    return { expanded, toggle };
}

export interface AgentAccessSectionProps {
    expanded: boolean;
    onToggle: () => void;
    /** The full Base URL as the client should use it (Local / Docker applied). */
    url: string;
    /** The open section: Base URL, API Key, model mode... */
    children: React.ReactNode;
    /**
     * Replaces the folded URL row's content — for pages whose folded line is
     * not the Base URL (a profile page folds to its launch command).
     */
    foldedContent?: React.ReactNode;
    /**
     * The plugins row: shown folded and open alike — under the folded URL row,
     * and as the last row of the open card — so what the plugins do is never
     * hidden behind the fold.
     */
    plugins?: React.ReactNode;
}

/**
 * The Agent page's connection card, fixed between the status row and the
 * rules. Open: the original card (Base URL, API Key, ...). Folded: a single
 * line with the Base URL; the whole line opens it. The fold chevron sits at
 * the card's right edge, as on the rule cards.
 */
export const AgentAccessSection: React.FC<AgentAccessSectionProps> = ({ expanded, onToggle, url, children, foldedContent, plugins }) => {
    const { t } = useTranslation();
    const gutter = useChevronGutter();
    const label = t(expanded ? 'agentAccess.collapse' : 'agentAccess.expand');
    return (
        <SectionCard
            sx={{ '& .config-row': { px: 2, py: 0.5, minHeight: 44, boxSizing: 'border-box' } }}
            collapsible={{
                expanded,
                onToggle,
                label,
                foldedContent: (
                    <Box sx={{ pt: 1, pb: plugins ? 0 : 1, pr: gutter }}>
                        <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                            {foldedContent ?? (
                                <ConfigRow
                                    label="Base URL"
                                    content={(
                                        <Typography
                                            variant="subtitle2"
                                            sx={{ fontFamily: fontMono, color: 'primary.main', boxSizing: 'border-box', display: 'block', maxWidth: '100%', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', py: 1 }}
                                        >
                                            {url}
                                        </Typography>
                                    )}
                                />
                            )}
                        </Box>
                    </Box>
                ),
                // Same row wrappers as the folded URL row above — just without its
                // button, so the plugins' own controls stay clickable.
                foldedFooter: plugins && (
                    <Box sx={{ pb: 1, pr: gutter }}>
                        <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                            {plugins}
                        </Box>
                    </Box>
                ),
            }}
        >
            <Box sx={{ pt: 1, pb: 1, pr: gutter }}>
                {children}
                {plugins && (
                    <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                        {plugins}
                    </Box>
                )}
            </Box>
        </SectionCard>
    );
};

export default AgentAccessSection;
