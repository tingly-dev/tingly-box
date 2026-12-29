import {Box, Stack, Typography} from '@mui/material';
import React, {type ReactNode} from 'react';
import { fontSizes } from '../../theme/fonts';
import { radius } from '../../theme/radius';
import { usePhoneShell } from '../../hooks/usePhoneShell';
import { transition } from '../../theme/motion';

// ============================================================================
// Types
// ============================================================================

export type TabKey = string;

export interface ConfigTab {
    key: TabKey;
    label: string;
    content: ReactNode;
    actions?: ReactNode;
}

interface TabbedRowProps {
    /** Tabs configuration (single tab = single row, multiple tabs = | separated) */
    tabs: ConfigTab[];
    /** Currently active tab key */
    activeTab: TabKey;
    /** Callback when tab changes */
    onTabChange: (tabKey: TabKey) => void;
}

export type ConfigRowProps = (Omit<ConfigTab, 'key'> | TabbedRowProps) & {
    /** Maximum width of the row (default: responsive - no fixed limit) */
    maxWidth?: number | 'responsive';
}

// ============================================================================
// Tab Button Component
// ============================================================================

const TabButton: React.FC<{
    label: string;
    isActive: boolean;
    onClick?: () => void;
}> = ({label, isActive, onClick}) => {
    const phone = usePhoneShell();
    return (
        <Box
            onClick={onClick}
            sx={{
                px: 1.5,
                py: 0.5,
                fontSize: fontSizes.md,
                lineHeight: 1.5,
                fontWeight: 600,
                ...(phone && {whiteSpace: 'nowrap'}),
                color: isActive ? 'text.primary' : 'text.secondary',
                ...(onClick && {
                    cursor: 'pointer',
                    userSelect: 'none',
                    borderRadius: radius.chip,
                    transition: transition('background-color'),
                    '&:hover': {backgroundColor: 'action.hover'},
                }),
            }}
        >
            {label}
        </Box>
    );
};

// ============================================================================
// Main Component
// ============================================================================

/**
 * Unified configuration row component.
 * Pass label, content and optional actions directly for a static row.
 * Only rows with switchable views need tabs and a selection handler.
 */
export const ConfigRow: React.FC<ConfigRowProps> = (props) => {
    const { maxWidth = 'responsive' } = props;
    const tabs = 'tabs' in props ? props.tabs : [{ key: 'single', ...props }];
    const currentTab = 'tabs' in props ? tabs.find(t => t.key === props.activeTab) ?? tabs[0] : tabs[0];
    const phone = usePhoneShell();

    // Build left side: tabs with | separator
    const leftContent = (
        <Box sx={{display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0}}>
            {tabs.map((tab, index) => (
                <React.Fragment key={tab.key}>
                    <TabButton
                        label={tab.label}
                        isActive={currentTab === tab}
                        onClick={'tabs' in props && tabs.length > 1 ? () => props.onTabChange(tab.key) : undefined}
                    />
                    {index < tabs.length - 1 && (
                        <Typography sx={{fontSize: fontSizes.md}}>|</Typography>
                    )}
                </React.Fragment>
            ))}
        </Box>
    );

    // Narrow (below `sm`, and always in the phone shell): the label and its
    // actions share the first line; the value gets the full width below, wrapped
    // instead of cut to "http://l…". From `sm` up: label | value | actions.
    return (
        <Box
            className="config-row"
            sx={(theme) => ({
                display: 'grid',
                alignItems: 'center',
                columnGap: 1,
                rowGap: 0.5,
                gridTemplateColumns: 'auto minmax(0, 1fr)',
                width: '100%',
                // TabButton pads its label 12px; pull it back so the text lines up with the value below.
                '& > .config-row-label': { gridColumn: 1, gridRow: 1, minWidth: 0, ml: -1.5, whiteSpace: 'nowrap' },
                '& > .config-row-actions': { gridColumn: 2, gridRow: 1, justifySelf: 'end' },
                '& > .config-row-content': { gridColumn: '1 / -1', gridRow: 2, minWidth: 0 },
                [phone ? '&' : theme.breakpoints.down('sm')]: {
                    '& > .config-row-content .MuiTypography-root': { whiteSpace: 'normal', overflowWrap: 'anywhere', overflow: 'visible', textOverflow: 'clip' },
                },
                ...(!phone && {
                    [theme.breakpoints.up('sm')]: {
                        columnGap: 3,
                        rowGap: 0,
                        gridTemplateColumns: '168px minmax(0, 1fr) auto',
                        '& > .config-row-label': { gridColumn: 1, gridRow: 1, ml: 0, whiteSpace: 'normal' },
                        '& > .config-row-content': {
                            gridColumn: 2,
                            gridRow: 1,
                            overflow: 'hidden',
                        },
                        '& > .config-row-actions': { gridColumn: 3 },
                    },
                    ...(maxWidth === 'responsive' ? { [theme.breakpoints.up('xl')]: { maxWidth: 1200 } } : { maxWidth }),
                }),
            })}
        >
            <Box className="config-row-label">{leftContent}</Box>
            {currentTab?.actions && (
                <Stack direction="row" spacing={0.5} className="config-row-actions" sx={{ alignItems: 'center' }}>
                    {currentTab.actions}
                </Stack>
            )}
            <Box className="config-row-content">{currentTab?.content}</Box>
        </Box>
    );
};

export default ConfigRow;
