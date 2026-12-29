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

    // Responsive width: use maxWidth if provided as number, otherwise use 100% with breakpoints
    const widthStyle = maxWidth === 'responsive'
        ? {
            width: '100%',
            maxWidth: { xs: '100%', sm: '100%', md: '100%', lg: '100%', xl: 1200 }
          }
        : { maxWidth };

    // Phone shell: the label, copy and switches share the first line; the
    // value gets the full width below, wrapped instead of cut to "http://l…".
    if (phone) {
        return (
            <Box className="config-row" sx={{display: 'grid', gridTemplateColumns: 'minmax(0, 1fr) auto', alignItems: 'center', columnGap: 1, width: '100%'}}>
                {/* TabButton pads its label 12px; pull it back so the text lines up with the value below. */}
                <Box sx={{minWidth: 0, ml: -1.5}}>{leftContent}</Box>
                {currentTab?.actions ? (
                    <Stack direction="row" spacing={0.5} sx={{justifySelf: 'end', alignItems: 'center'}}>
                        {currentTab.actions}
                    </Stack>
                ) : <span />}
                <Box
                    sx={{
                        gridColumn: '1 / -1',
                        minWidth: 0,
                        '& .MuiTypography-root': {whiteSpace: 'normal', overflowWrap: 'anywhere', overflow: 'visible', textOverflow: 'clip'},
                    }}
                >
                    {currentTab?.content}
                </Box>
            </Box>
        );
    }

    return (
        <Box
            className="config-row"
            sx={{
                display: 'grid',
                alignItems: 'center',
                columnGap: {xs: 1, sm: 3},
                rowGap: {xs: 0.5, sm: 0},
                gridTemplateColumns: {
                    xs: 'minmax(0, 1fr) auto',
                    sm: '168px minmax(0, 1fr) auto',
                },
                ...widthStyle,
            }}
        >
            {/* Left: Tabs (with | separator if multiple) */}
            {/* On the stacked (narrow) layout the label pulls back 12px so its text lines up with the value below. */}
            <Box sx={{gridColumn: {xs: '1 / -1', sm: '1'}, minWidth: 0, ml: {xs: -1.5, sm: 0}}}>
                {leftContent}
            </Box>

            {/* Center: Content */}
            <Box sx={{gridColumn: {xs: '1', sm: '2'}, minWidth: 0, overflow: 'hidden'}}>
                {currentTab?.content}
            </Box>

            {/* Right: Actions */}
            {currentTab?.actions && (
                <Stack
                    direction="row"
                    spacing={0.5}
                    sx={{
                        gridColumn: {xs: '2', sm: '3'},
                        justifySelf: 'end',
                        alignItems: 'center',
                    }}
                >
                    {currentTab.actions}
                </Stack>
            )}
        </Box>
    );
};

export default ConfigRow;
