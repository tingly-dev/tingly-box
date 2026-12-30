import { Box, CircularProgress, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import CreateSharingKeyButton from './CreateSharingKeyButton';
import SharingKeysTable, { type SharingKey } from '@/features/team/SharingKeysTable';
import type { SharingKeyTableActions } from '../hooks/useSharingKeyActions';
import type { Team } from '@/types/team';
import { content } from '@tingly/ui/theme/content';
import { tableLastRowSx } from '@tingly/ui/theme/table';
import { useNarrow } from '@tingly/ui/hooks/useNarrow';
import SectionCard from '@tingly/ui/components/SectionCard';
import SharingKeysList from '@/features/team/SharingKeysList';

const PREF_KEY = 'team-keys-overview-expanded';

/**
 * Whether the Team page's key card is open. Folded by default; once the
 * user opens or closes it, that choice is remembered on this machine for
 * every Team (it is a way of using the Team page, not a per-Team setting).
 */
export function useTeamKeysOverviewExpanded() {
    const [expanded, setExpanded] = useState<boolean>(() => {
        try {
            return localStorage.getItem(PREF_KEY) === 'true';
        } catch {
            return false; // storage unavailable: just follow the default
        }
    });
    const toggle = useCallback(() => {
        setExpanded((prev) => {
            const next = !prev;
            try {
                localStorage.setItem(PREF_KEY, String(next));
            } catch { /* best-effort */ }
            return next;
        });
    }, []);
    return { expanded, toggle };
}

export interface TeamKeysOverviewProps {
    team: Team;
    keys: SharingKey[];
    loading: boolean;
    expanded: boolean;
    onToggle: () => void;
    /** From `useSharingKeyActions` — reveal / copy / enable / limits / move / delete. */
    actions: SharingKeyTableActions;
    onCreate: () => void;
}

/**
 * The Team's keys, under the page header — where they are handed out and managed. The same
 * key table as the all-keys page (`SharingKeysTable`: Name, User, Token, Permission, Created,
 * Last used, Actions; `SharingKeysList` on phones), in a section card whose header bar holds
 * the title, the count and Create. The card folds (folded by default, the choice is remembered):
 * folded it is its header bar alone, the whole bar the button.
 */
export const TeamKeysOverview: React.FC<TeamKeysOverviewProps> = ({
    team, keys, loading, expanded, onToggle, actions, onCreate,
}) => {
    const { t } = useTranslation();
    // Phone shell: the keys are a grouped list (SharingKeysList), not a table.
    const narrow = useNarrow();
    const label = t(expanded ? 'sharingKeys.overview.collapse' : 'sharingKeys.overview.expand');

    return (
        <SectionCard
            title={t('sharingKeys.title')}
            count={loading ? (
                <CircularProgress size={16} />
            ) : (
                <Box data-testid="team-keys-count" component="span" sx={{ display: 'inline-flex' }}>
                    <Tag label={keys.length} tone="primary" look="outline" sx={{ minWidth: content.chipHeight.md }} />
                </Box>
            )}
            actions={expanded ? <CreateSharingKeyButton team={team} variant="outlined" size="small" onClick={onCreate} /> : undefined}
            // Folded, the bar's own text is its name; the hover title says what pressing it does.
            collapsible={{ expanded, onToggle, label, foldedNameAs: 'title' }}
            // Capped so a Team with many keys scrolls inside the card instead of pushing the rules below off the page.
            bodySx={{ maxHeight: 440, overflowY: 'auto' }}
            sx={tableLastRowSx}
        >
            {!loading && keys.length === 0 ? (
                <Typography variant="body2" sx={{ color: 'text.secondary', px: 2.5, py: 1.5 }}>
                    {t('sharingKeys.overview.empty')}
                </Typography>
            ) : narrow ? (
                <SharingKeysList tokens={keys} {...actions} plain />
            ) : (
                <SharingKeysTable tokens={keys} {...actions} />
            )}
        </SectionCard>
    );
};

export default TeamKeysOverview;
