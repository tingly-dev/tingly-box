import { Box, type BoxProps } from '@mui/material';
import React, { type ReactNode } from 'react';
import { CompactConfigCard } from './CompactConfigCard';
import PluginFeatures from '@/features/routing/PluginFeatures';
import type { EnvironmentMode } from './EnvironmentModeSwitcher';

export interface ProviderConfigCardProps {
    /** Card title */
    title: string;
    /** Base URL path (e.g., "/tingly/anthropic") */
    baseUrlPath: string;
    /** Full base URL from getBaseUrl() */
    baseUrl: string;
    /** Copy handler */
    onCopy: (text: string, label: string) => Promise<void>;
    /** Optional: scenario for experimental features */
    scenario?: string;
    /** Optional: mode selection component */
    modeSelection?: ReactNode;
    /** Optional: additional content before experimental features */
    extraContent?: ReactNode;
    /** Optional: show API key row */
    showApiKeyRow?: boolean;
    showBaseUrlRow?: boolean;
    /** Optional: info tooltip for base URL in title */
    titleInfoTooltip?: string;
    /** Optional: custom label for base URL row */
    baseUrlLabel?: string;
    /** Optional: use the short URL copy label */
    compact?: boolean;
    /** Container props */
    containerProps?: BoxProps;
    /** Controlled Local / Docker mode (the page also shows the URL elsewhere); omit to keep it local. */
    envMode?: EnvironmentMode;
    onEnvModeChange?: (mode: EnvironmentMode) => void;
    /** Show the scenario's plugin row (default); a page that places it itself passes false. */
    showPlugins?: boolean;
}

export const ProviderConfigCard: React.FC<ProviderConfigCardProps> = ({
    title,
    baseUrlPath,
    baseUrl,
    onCopy,
    scenario,
    modeSelection,
    extraContent,
    showApiKeyRow = true,
    showBaseUrlRow = true,
    baseUrlLabel = 'Base URL',
    compact = false,
    containerProps,
    envMode,
    onEnvModeChange,
    showPlugins = true,
}) => (
    <Box {...containerProps}>
        <CompactConfigCard
            baseUrlPath={baseUrlPath}
            baseUrl={baseUrl}
            onCopy={onCopy}
            baseUrlLabel={baseUrlLabel}
            title={compact ? title : `${title} ${baseUrlLabel}`}
            envMode={envMode}
            onEnvModeChange={onEnvModeChange}
            showBaseUrlRow={showBaseUrlRow}
            showApiKeyRow={showApiKeyRow}
        />
        {modeSelection && <Box sx={{ px: 2, py: 0.5 }}>{modeSelection}</Box>}
        {extraContent && <Box sx={{ px: 2, py: 0.5 }}>{extraContent}</Box>}
        {showPlugins && scenario && <PluginFeatures scenario={scenario} />}
    </Box>
);

export default ProviderConfigCard;
