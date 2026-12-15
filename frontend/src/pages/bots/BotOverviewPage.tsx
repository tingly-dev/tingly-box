import { useEntityLabels } from '@/components/entity/useEntityLabels';
import { BotCardList, BotConfigDialog, PlatformPicker } from '@/components/bot';
import BotChatSection from '@/components/bot/BotChatSection';
import RemoteChipMenu from '@/components/bot/RemoteChipMenu';
import EmptyState from '@tingly/ui/components/EmptyState';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import { GuideButton, StepGuide, useStepGuide } from '@tingly/ui/components/StepGuide';
import Surface from '@tingly/ui/components/Surface';
import CollapsibleGuide from '@/pages/bots/CollapsibleGuide';
import { BOT_PLATFORM_IDS, PLATFORM_BRAND_ICONS, platformDisplayName, usePlatformGuide } from '@/constants/platformGuides';
import { countBotsByPlatform } from '@/types/bot';
import { useBotList } from '@/pages/bots/useBotList';
import { useBotToggle } from '@/pages/bots/useBotToggle';
import { useNotify } from '@/hooks/useNotify';
import { Add, ArrowBack, HelpOutline, ListAlt } from '@/components/icons';
import { Box, Button, CircularProgress, Dialog, DialogContent, DialogTitle, IconButton } from '@mui/material';
import { Close } from '@/components/icons';
import type { NotifyTarget } from '@/types/bot';
import BotNotifyGroup from '@/components/notify/BotNotifyGroup';
import NotifyGuide from '@/components/notify/NotifyGuide';
import CCProfileDialog from '@/components/bot/CCProfileDialog';
import { useProfileContext } from '@/contexts/ProfileContext';
import { api } from '@/services/api';
import { ccProfileIdFromDefaultAgent, defaultAgentForCCProfile } from '@/types/bot';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { useBotChatsSlot } from '@/pages/bots/botChatsSlot';
import type { BotSettings } from '@/types/bot';
import { useCallback, useEffect, useMemo, useRef, useState, type ComponentType, type ReactNode } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

// BotOverviewPage is the front door for the Bots section: every connected
// bot, across every platform, in one list, each with the chats it carries and
// where each chat is bound (bindings moved here from Workspace › Bind). It's the only place a bot's
// credential (token / OAuth / QR session) gets typed, rotated, or deleted —
// Remote Control and IM Notify only mount purposes onto bots that already
// exist here. "All" is the default view; picking a platform (picker tile,
// ?platform=) both filters the list AND brings back that platform's setup
// guide, since a guide only makes sense once you've committed to one
// platform.
type ChatsLayer = ComponentType<{ children: ReactNode }>;

// While the Workspace is on, each bot card lists its chats and their bindings;
// the layer that brings them (and @tingly/projects) loads only then.
const BotOverviewPage = () => {
    const { enableProjects } = useFeatureFlags();
    const [Layer, setLayer] = useState<ChatsLayer | null>(null);
    useEffect(() => {
        if (!enableProjects) return;
        let alive = true;
        void import('@/pages/bots/BotChatsLayer').then((m) => { if (alive) setLayer(() => m.default); });
        return () => { alive = false; };
    }, [enableProjects]);
    const page = <BotOverview />;
    return Layer && enableProjects ? <Layer>{page}</Layer> : page;
};

const BotOverview = () => {
    const { t } = useTranslation();
    const [searchParams, setSearchParams] = useSearchParams();
    const selectedPlatform = searchParams.get('platform') || 'all';
    const guideConfig = usePlatformGuide(selectedPlatform === 'all' ? '' : selectedPlatform);

    const [dialogOpen, setDialogOpen] = useState(false);
    const [dialogMode, setDialogMode] = useState<'add' | 'edit'>('add');
    const [dialogEditUuid, setDialogEditUuid] = useState<string | null>(null);
    const [dialogPlatformId, setDialogPlatformId] = useState('telegram');
    const [route, setRoute] = useState<{ uuid: string; target: Pick<NotifyTarget, 'kind' | 'id'>; reload: () => void } | null>(null);
    // The API guide replaces the notification dialog's body instead of opening a
    // second layer over it, so only one surface is ever on top.
    const [guideOpen, setGuideOpen] = useState(false);
    const closeNotify = () => { route?.reload(); setRoute(null); setGuideOpen(false); };
    const [capabilityBusy, setCapabilityBusy] = useState(false);
    const [profileOpen, setProfileOpen] = useState(false);
    // The gear's bot-level menu, and which bot the profile picker is for.
    const [remoteMenu, setRemoteMenu] = useState<{ anchor: HTMLElement; uuid: string } | null>(null);
    const [profileBotUuid, setProfileBotUuid] = useState<string | null>(null);
    const { getProfiles } = useProfileContext();
    const profiles = getProfiles('claude_code');

    const notify = useNotify();

    // Notification adapter (message first, severity second) — shared with
    // BotConfigDialog's `notify` prop; rendered globally by NotificationProvider.
    const showNotification = useCallback((message: string, severity: 'success' | 'error' | 'info' | 'warning' = 'success') => {
        notify[severity](message);
    }, [notify]);

    const entities = useEntityLabels();
    const {
        bots,
        setBots,
        loading: botLoading,
        load: loadBotSettings,
        restart: handleBotRestart,
        isRestarting,
        remove: handleDeleteBot,
    } = useBotList({notify: showNotification});

    useEffect(() => {
        loadBotSettings();
    }, [loadBotSettings]);

    // How bots work, in three steps: open for a newcomer (no bot yet), on
    // request for everyone else. Unknown only until the first list arrives.
    const guide = useStepGuide(botLoading && bots.length === 0 ? null : bots.length === 0);

    // Per-platform active/total, plus the 'all' aggregate — drives both the
    // picker tile subtitles and the card header count.
    const platformCounts = useMemo(() => countBotsByPlatform(bots), [bots]);

    const countLabel = (active: number, total: number): string | undefined =>
        total > 0 ? t('bots.activeCount', { defaultValue: 'active {{active}} / {{total}}', active, total }) : undefined;

    const pickerItems = useMemo(() => [
        {
            id: 'all',
            label: t('bots.overview.allPlatforms', { defaultValue: 'All' }),
            icon: <ListAlt sx={{fontSize: 20, color: 'text.disabled'}}/>,
            activeIcon: <ListAlt sx={{fontSize: 20, color: 'primary.main'}}/>,
            subtitle: countLabel(bots.filter(b => b.enabled).length, bots.length),
        },
        ...BOT_PLATFORM_IDS.map((id) => {
            const BrandIcon = PLATFORM_BRAND_ICONS[id];
            const c = platformCounts[id];
            return {
                id,
                label: platformDisplayName(id, t),
                icon: <BrandIcon size={20} grayscale/>,
                activeIcon: <BrandIcon size={20} grayscale={false}/>,
                subtitle: c ? countLabel(c.active, c.total) : undefined,
            };
        }),
    ], [t, bots, platformCounts]);

    const selectPlatform = useCallback((id: string) => {
        const next = new URLSearchParams(searchParams);
        if (id === 'all') next.delete('platform');
        else next.set('platform', id);
        setSearchParams(next);
    }, [searchParams, setSearchParams]);

    const filteredBots = useMemo(
        () => selectedPlatform === 'all' ? bots : bots.filter(b => b.platform === selectedPlatform),
        [bots, selectedPlatform]
    );

    const openAddDialog = useCallback(() => {
        setDialogMode('add');
        setDialogEditUuid(null);
        if (selectedPlatform !== 'all') setDialogPlatformId(selectedPlatform);
        setDialogOpen(true);
    }, [selectedPlatform]);

    const openEditDialog = useCallback((uuid: string, platformId: string) => {
        setDialogMode('edit');
        setDialogEditUuid(uuid);
        setDialogPlatformId(platformId);
        setDialogOpen(true);
    }, []);

    // ?add=1 deep link opens the create dialog, same convention as the
    // per-platform pages this replaces in the nav.
    useEffect(() => {
        if (searchParams.get('add') === '1' && !dialogOpen) {
            openAddDialog();
            const next = new URLSearchParams(searchParams);
            next.delete('add');
            setSearchParams(next, { replace: true });
        }
    }, [searchParams, setSearchParams, dialogOpen, openAddDialog]);

    // Toggle uses the shared useBotToggle hook (same op across all bot pages).
    const {toggle: handleBotToggle, isToggling} = useBotToggle({onDone: loadBotSettings, describe: (uuid) => { const b = bots.find((x) => x.uuid === uuid); return b ? entities.botText(b) : uuid; }});

    const selectedBot = route && bots.find((bot) => bot.uuid === route.uuid);
    const menuBot = bots.find((bot) => bot.uuid === remoteMenu?.uuid) ?? null;
    const profileBot = bots.find((bot) => bot.uuid === profileBotUuid) ?? null;
    const profileNameOf = (bot: BotSettings) => {
        const id = ccProfileIdFromDefaultAgent(bot.default_agent);
        return id ? (profiles.find((p) => p.id === id)?.name ?? id) : t('remoteAgent.ccProfile.default', { defaultValue: 'Default' });
    };
    const openProfile = (uuid: string) => { setProfileBotUuid(uuid); setProfileOpen(true); };

    // Where each chat is bound (Workspace on). A bot added, removed or
    // switched on or off reads the bindings again.
    const chatsSlot = useBotChatsSlot();
    const botsKey = bots.map((b) => `${b.uuid}:${b.enabled}`).join(',');
    // null until the first bot list lands: the chats' own first load covers it.
    const listedKey = useRef<string | null>(null);
    useEffect(() => {
        if (botLoading || botsKey === listedKey.current) return;
        const first = listedKey.current === null;
        listedKey.current = botsKey;
        if (!first) chatsSlot?.reload();
    }, [botLoading, botsKey, chatsSlot]);
    const rename = async (uuid: string, name: string) => {
        const result = await api.updateImBotSetting(uuid, { name });
        if (!result?.success) throw new Error(result?.error || t('remoteControl.notify.saveFailed'));
        setBots(current => current.map(bot => bot.uuid === uuid ? { ...bot, name } : bot));
    };
    const toggleCapability = async (uuid: string, name: 'remote_control' | 'notify', enabled: boolean) => {
        setCapabilityBusy(true);
        const config = bots.find(bot => bot.uuid === uuid)?.capabilities?.find(c => c.capability === name)?.config;
        try { await api.setBotCapability(uuid, name, enabled, config); await loadBotSettings(); }
        catch (error) { showNotification(error instanceof Error ? error.message : 'Failed to update capability', 'error'); }
        finally { setCapabilityBusy(false); }
    };

    const platformName = selectedPlatform === 'all' ? '' : platformDisplayName(selectedPlatform, t);

    return (
        <PageLayout
            loading={false}
            title={t('bots.overview.title', {defaultValue: 'Bots'})}
            subtitle={t('bots.overview.pageSubtitle', {defaultValue: 'Connect and maintain the messaging accounts used by Remote Control and IM Notify.'})}
            rightAction={
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                    {guide.offer && selectedPlatform === 'all' && (
                        <GuideButton open={guide.asked} onToggle={guide.toggle} label={t('bots.overview.guide.howItWorks')} hideLabel={t('bots.overview.guide.hideGuide')} />
                    )}
                    <Button variant="contained" startIcon={<Add/>} onClick={openAddDialog} size="small">
                        {t('bots.overview.connectBot', {defaultValue: 'Connect a bot'})}
                    </Button>
                </Box>
            }
        >
            {/* The platform tabs bring their own setup guide; "All" has the overall one. */}
            {guide.shown && selectedPlatform === 'all' && (
                <StepGuide
                    sx={{ mb: 2 }}
                    steps={[
                        { text: t('bots.overview.guide.step1'), done: bots.length > 0 },
                        t('bots.overview.guide.step2'),
                        t('bots.overview.guide.step3'),
                    ]}
                />
            )}
            <PlatformPicker items={pickerItems} value={selectedPlatform} onChange={selectPlatform} />
            <Box role="region" id="bot-platform-panel" aria-labelledby={`bot-platform-${selectedPlatform}`} sx={{minWidth: 0}}>
                {botLoading ? (
                    <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}>
                        <CircularProgress />
                    </Box>
                ) : filteredBots.length === 0 ? (
                    <Surface sx={{ mb: 2 }}>
                        <EmptyState
                            title={t('bots.overview.emptyTitle', { defaultValue: 'No bots connected yet' })}
                            description={t('bots.overview.emptyDescription', { defaultValue: 'Connect a bot to drive Claude Code from chat (Remote) or deliver notifications (Notify).' })}
                            primaryAction={{
                                label: t('bots.overview.connectBot', { defaultValue: 'Connect a bot' }),
                                onClick: openAddDialog,
                            }}
                        />
                    </Surface>
                ) : (
                    <Box sx={{ mb: 2 }}>
                        <BotCardList
                            bots={filteredBots}
                            onSettings={(uuid, anchor) => setRemoteMenu({uuid, anchor})}
                            onDelete={(uuid) => handleDeleteBot(uuid)}
                            onBotToggle={(uuid, enabled) => handleBotToggle(uuid, enabled)}
                            onRestart={(uuid) => handleBotRestart(uuid)}
                            isToggling={isToggling}
                            isRestarting={isRestarting}
                            onRename={rename}
                            renderChats={(bot) => (
                                <BotChatSection
                                    bot={bot}
                                    onNotify={(target, reload) => setRoute({ uuid: bot.uuid!, target, reload })}
                                    bindings={chatsSlot?.bindingsFor(bot.uuid!)}
                                    profileName={profileNameOf(bot)}
                                    onEnableBot={() => handleBotToggle(bot.uuid!, true)}
                                    onEnableRemote={() => void toggleCapability(bot.uuid!, 'remote_control', true)}
                                    onEdit={() => openEditDialog(bot.uuid!, bot.platform!)}
                                    onProfile={() => openProfile(bot.uuid!)}
                                />
                            )}
                        />
                    </Box>
                )}
                {!botLoading && selectedPlatform !== 'all' && guideConfig?.guide && (
                    <CollapsibleGuide
                        platformName={platformName}
                        platformGuide={guideConfig.guide}
                        defaultExpanded={filteredBots.length === 0}
                    />
                )}
            </Box>
            {/* Shared add/edit dialog for the bot resource. Locked to the
                selected platform when browsing one; unlocked under "All" so
                the user picks a platform in the dialog itself. */}
            <BotConfigDialog
                inlineRename
                open={dialogOpen}
                mode={dialogMode}
                editUuid={dialogEditUuid}
                platformId={dialogPlatformId}
                lockPlatform={selectedPlatform !== 'all'}
                bots={bots}
                onClose={() => setDialogOpen(false)}
                onSaved={loadBotSettings}
                notify={showNotification}
            />
            <Dialog open={!!selectedBot} onClose={closeNotify} fullWidth maxWidth="lg">
                <DialogTitle sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                    {guideOpen ? (
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                            <IconButton edge="start" aria-label={t('notify.guide.back', { defaultValue: 'Back to bot' })} onClick={() => setGuideOpen(false)}><ArrowBack /></IconButton>
                            {t('notify.guide.title', { defaultValue: 'IM Notify API Guide' })}
                        </Box>
                    ) : (
                        t('notify.title', { defaultValue: 'IM Notify' })
                    )}
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0 }}>
                        {!guideOpen && (
                            <Button variant="outlined" size="small" startIcon={<HelpOutline />} onClick={() => setGuideOpen(true)} sx={{ whiteSpace: 'nowrap' }}>
                                {t('notify.guide.action', { defaultValue: 'API guide' })}
                            </Button>
                        )}
                        <IconButton aria-label={t('common.close', { defaultValue: 'Close' })} onClick={closeNotify}><Close /></IconButton>
                    </Box>
                </DialogTitle>
                {/* Reset targets, probe results and guide selection when the bot changes. */}
                <DialogContent key={route && `${route.uuid}:${route.target.kind}:${route.target.id}`}>
                    {selectedBot && guideOpen && <NotifyGuide bots={[selectedBot]} target={route.target} />}
                    {selectedBot && !guideOpen && <BotNotifyGroup bot={selectedBot} target={route.target} onToggle={(uuid, enabled) => void toggleCapability(uuid, 'notify', enabled)} isToggling={capabilityBusy} />}
                </DialogContent>
            </Dialog>
            <RemoteChipMenu
                anchorEl={remoteMenu?.anchor ?? null}
                bot={menuBot}
                onClose={() => setRemoteMenu(null)}
                onToggle={(on) => menuBot && void toggleCapability(menuBot.uuid!, 'remote_control', on)}
                busy={capabilityBusy}
                profileName={menuBot ? profileNameOf(menuBot) : ''}
                onEdit={() => menuBot && openEditDialog(menuBot.uuid!, menuBot.platform!)}
                onProfile={() => menuBot && openProfile(menuBot.uuid!)}
            />
            <CCProfileDialog open={profileOpen} bot={profileBot} profiles={profiles} onClose={() => { setProfileOpen(false); setProfileBotUuid(null); }} onSelect={async (uuid, profileId) => { const result = await api.updateImBotSetting(uuid, { default_agent: defaultAgentForCCProfile(profileId) }); if (!result?.success) throw new Error(result?.error || 'Failed to update profile'); await loadBotSettings(); }} />
        </PageLayout>
    );
};

export default BotOverviewPage;
