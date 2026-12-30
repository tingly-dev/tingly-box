import { Box, Tooltip, Typography } from '@mui/material';
import { displayVersion } from '@/utils/version';
import React, { type ReactNode } from 'react';
import { useVersion } from '@/contexts/VersionContext';
import { Check, Refresh, UpgradeOutlined } from '@/components/icons';
import { elevation } from '@tingly/ui/theme/elevation';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';

interface VersionDisplayProps {
    /**
     * Optional click handler for opening update panel
     */
    onClick?: () => void;
    /**
     * Whether to show the update indicator badge
     */
    showIndicator?: boolean;
    /**
     * Additional class name for styling
     */
    className?: string;
    /**
     * Custom content to display instead of version text
     */
    children?: ReactNode;
}

/**
 * VersionDisplay Component
 *
 * Displays the current version with an optional update indicator.
 * Interactive by default - clicking opens the update panel dialog.
 *
 * States:
 * - Update available: Orange badge with upgrade icon
 * - Up to date: Green badge with checkmark (when showIndicator=true)
 * - Checking: Blue spinner with loader icon
 * - Error: Red badge
 */
export const VersionDisplay: React.FC<VersionDisplayProps> = ({
    onClick,
    showIndicator = true,
    className,
    children,
}) => {
    const { currentVersion, latestVersion, checking, hasUpdate } = useVersion();
    const badgeColor = useVersionBadgeColor();

    const shownVersion = displayVersion(currentVersion);
    const isInteractive = Boolean(onClick);

    // Use backend's has_update for accurate version comparison
    const hasVersionUpdate = hasUpdate && latestVersion && currentVersion;

    // Determine badge state and styling
    const getBadgeState = () => {
        if (checking) {
            return {
                show: true,
                color: 'info' as const,
                icon: <Refresh sx={{ fontSize: iconSize.xs, animation: 'spin 1s linear infinite' }} />,
                tooltip: 'Checking for updates...',
            };
        }

        if (hasVersionUpdate) {
            return {
                show: true,
                color: 'warning' as const,
                icon: <UpgradeOutlined sx={{ fontSize: iconSize.xs }} />,
                tooltip: 'New version available - click to update',
            };
        }

        if (showIndicator) {
            return {
                show: true,
                color: 'success' as const,
                icon: <Check sx={{ fontSize: iconSize.xs }} />,
                tooltip: 'Up to date',
            };
        }

        return { show: false, color: 'default' as const, icon: null, tooltip: '' };
    };

    const badgeState = getBadgeState();

    // Default click handler if none provided
    const handleClick = () => {
        if (isInteractive && onClick) {
            onClick();
        }
    };

    const content = children || (
        <Typography
            variant="caption"
            sx={{
                color: 'text.secondary',
                textAlign: 'center',
                display: 'block',
                fontStyle: 'italic',
                maxWidth: '100%',
                minWidth: 0,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
                cursor: isInteractive ? 'pointer' : 'default',
                transition: transition('color'),
                ...(isInteractive && {
                    '&:hover': {
                        color: 'primary.main',
                    },
                }),
            }}
        >
            {shownVersion}
        </Typography>
    );

    // If not showing badge, return content wrapped in Box
    if (!badgeState.show || !badgeState.icon) {
        return (
            <Box
                className={className}
                onClick={handleClick}
                sx={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    gap: 0.5,
                    maxWidth: '100%',
                    cursor: isInteractive ? 'pointer' : 'default',
                    ...(isInteractive && {
                        '&:hover': {
                            opacity: 0.8,
                        },
                    }),
                }}
            >
                {content}
            </Box>
        );
    }

    // With badge indicator - positioned to the right of text
    return (
        <Tooltip title={badgeState.tooltip} placement="top" arrow>
            <Box
                className={className}
                onClick={handleClick}
                sx={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    gap: 0.75,
                    // A long version ellipsizes; the badge after it stays.
                    maxWidth: '100%',
                    cursor: isInteractive ? 'pointer' : 'default',
                    position: 'relative',
                    ...(isInteractive && {
                        '&:hover': {
                            opacity: 0.8,
                            '& .indicator-badge': {
                                transform: 'scale(1.1)',
                            },
                        },
                    }),
                }}
            >
                {content}
                <IndicatorBadge color={badgeColor}>
                    {badgeState.icon}
                </IndicatorBadge>
            </Box>
        </Tooltip>
    );
};

type IndicatorBadgeColor = 'info' | 'warning' | 'success';

/** The version badge's colour: checking, update available, or up to date. */
function useVersionBadgeColor(): IndicatorBadgeColor {
    const { currentVersion, latestVersion, checking, hasUpdate } = useVersion();
    if (checking) return 'info';
    if (hasUpdate && latestVersion && currentVersion) return 'warning';
    return 'success';
}

/** The 14px round badge after the version text. */
const IndicatorBadge: React.FC<{ color: IndicatorBadgeColor; children: ReactNode }> = ({ color, children }) => (
    <Box
        component="span"
        className="indicator-badge"
        sx={{
            height: 14,
            width: 14,
            borderRadius: '50%',
            bgcolor: `${color}.main`,
            color: `${color}.contrastText`,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            boxShadow: elevation.raised,
            flexShrink: 0,
            transition: transition('transform', 'base'),
        }}
    >
        {children}
    </Box>
);

export default VersionDisplay;
