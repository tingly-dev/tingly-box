import { CheckCircle, NavigateNext } from '@/components/icons';
import { Box, Stack, Typography } from '@mui/material';
import { useState, useMemo } from 'react';
import type { Provider } from '@/types/provider';
import { AuthTypeBadge } from './AuthTypeBadge';
import { ApiStyleBadge } from '@/components/ApiStyleBadge';
import SearchField from '@tingly/ui/components/SearchField';
import { ProviderLabel } from '@/components/ProviderLogo';
import { radius } from '@tingly/ui/theme/radius';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { mobile } from '@tingly/ui/theme/mobile';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';

export interface ProviderSidebarProps {
    groupedProviders: Array<{ authType: string; providers: Provider[] }>;
    currentTab: string | undefined;
    selectedProvider?: string;
    onTabChange: (providerUuid: string) => void;
}

export function ProviderSidebar({
    groupedProviders,
    currentTab,
    selectedProvider,
    onTabChange,
}: ProviderSidebarProps) {
    const [providerSearchTerm, setProviderSearchTerm] = useState('');
    // Phone shell: the whole sheet is this list (step one of the picker).
    const phone = usePhoneShell();

    // Filter providers based on search term
    const filteredGroupedProviders = useMemo(() => {
        if (!providerSearchTerm.trim()) {
            return groupedProviders;
        }

        const searchLower = providerSearchTerm.toLowerCase();
        return groupedProviders
            .map(group => ({
                authType: group.authType,
                providers: group.providers.filter(provider =>
                    provider.name.toLowerCase().includes(searchLower) ||
                    provider.uuid.toLowerCase().includes(searchLower)
                ),
            }))
            .filter(group => group.providers.length > 0);
    }, [groupedProviders, providerSearchTerm]);
    return (
        <Box sx={{
            width: phone ? '100%' : 300,
            borderRight: phone ? 0 : 1,
            borderColor: 'divider',
            display: 'flex',
            flexDirection: 'column',
            bgcolor: 'background.paper',
        }}>
            {/* Header */}
            <Box sx={{ p: 2, borderBottom: 1, borderColor: 'divider' }}>
                <SearchField
                    placeholder="Search credentials..."
                    value={providerSearchTerm}
                    onChange={(e) => setProviderSearchTerm(e.target.value)}
                    sx={{ width: phone ? '100%' : 200 }}
                />
            </Box>
            {/* Vertical Navigation with Auth Type Grouping */}
            <Box
                sx={{
                    flex: 1,
                    overflowY: 'auto',
                    '&::-webkit-scrollbar': {
                        width: 6,
                    },
                    '&::-webkit-scrollbar-thumb': {
                        bgcolor: 'divider',
                        borderRadius: radius.pill,
                    },
                }}
            >
                {filteredGroupedProviders.map((group) => {
                    return (
                        <Box key={`group-${group.authType}`}>
                            {/* Auth Type Header */}
                            <Box
                                sx={{
                                    px: 2,
                                    py: 1,
                                    borderBottom: 1,
                                    borderColor: 'divider',
                                    bgcolor: 'action.hover',
                                    position: 'sticky',
                                    top: 0,
                                    zIndex: 1,
                                }}
                            >
                                <Stack direction="row" spacing={1} sx={{
                                    alignItems: "center"
                                }}>
                                    <AuthTypeBadge authType={group.authType} />
                                    <Typography variant="caption" sx={{ fontWeight: 600, color: 'text.secondary' }}>
                                        ({group.providers.length})
                                    </Typography>
                                </Stack>
                            </Box>
                            {/* Provider Items */}
                            {group.providers.map((provider) => {
                                const isProviderSelected = selectedProvider === provider.uuid;
                                const isSelectedTab = currentTab === provider.uuid;

                                return (
                                    <Box
                                        key={provider.uuid}
                                        onClick={() => onTabChange(provider.uuid)}
                                        role={phone ? 'button' : undefined}
                                        sx={{
                                            px: 2,
                                            py: 1.5,
                                            ...(phone && { minHeight: mobile.rowMin, display: 'flex', alignItems: 'center' }),
                                            cursor: 'pointer',
                                            bgcolor: isSelectedTab ? 'action.selected' : 'transparent',
                                            borderLeft: 3,
                                            borderLeftColor: isSelectedTab ? 'primary.main' : 'transparent',
                                            '&:hover': {
                                                bgcolor: isSelectedTab ? 'action.selected' : 'action.hover',
                                            },
                                            transition: transition('all'),
                                        }}
                                    >
                                        <Stack
                                            direction="row"
                                            spacing={1}
                                            sx={{
                                                alignItems: "center",
                                                width: '100%',
                                                justifyContent: 'space-between'
                                            }}>
                                            <Stack
                                                direction="row"
                                                spacing={1}
                                                sx={{
                                                    alignItems: "center",
                                                    flex: 1,
                                                    minWidth: 0
                                                }}>
                                                <ProviderLabel provider={provider} size={16}>
                                                    <Typography
                                                        variant="body2"
                                                        color={isSelectedTab ? 'primary.main' : 'text.primary'}
                                                        noWrap
                                                        sx={{
                                                            fontWeight: isSelectedTab ? 600 : 400
                                                        }}
                                                    >
                                                        {provider.name}
                                                    </Typography>
                                                </ProviderLabel>
                                                {isProviderSelected && (
                                                    <CheckCircle color="primary" sx={{ fontSize: iconSize.xs, flexShrink: 0 }} />
                                                )}
                                            </Stack>
                                            {provider.api_base_openai && provider.api_base_anthropic ? (
                                                <Stack direction="row" spacing={0.5} sx={{ flexShrink: 0 }}>
                                                    <ApiStyleBadge minimal apiStyle="openai" />
                                                    <ApiStyleBadge minimal apiStyle="anthropic" />
                                                </Stack>
                                            ) : (
                                                provider.api_style && (
                                                    <ApiStyleBadge minimal apiStyle={provider.api_style} sx={{ flexShrink: 0 }} />
                                                )
                                            )}
                                            {phone && <NavigateNext sx={{ color: 'text.secondary', flexShrink: 0 }} />}
                                        </Stack>
                                    </Box>
                                );
                            })}
                        </Box>
                    );
                })}
            </Box>
        </Box>
    );
}
