import { Box, Button, Skeleton, Typography } from '@mui/material';
import { EmptyState, GuideButton, PageContainer, PageHeader, StepGuide, Surface, useDocumentTitle, useStepGuide } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { Link as RouterLink } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { BotChats, BotChatsProvider, Dot, useBotChats } from '../components/im/BotChats';
import { PlatformMark, usePlatformLabel } from '../components/im/PlatformMark';
import { chatKey } from '../components/im/useImBindings';
import { ChatBubble } from '../components/icons';
import { useProjectsHost } from '../host/ProjectsHost';
import { space } from '@tingly/ui/theme/space';
import { fontWeights } from '@tingly/ui/theme/text';

/**
 * IM settings (the sidebar's "IM" entry in standalone Projects): each bot with
 * the chats it has seen, where each one is bound, and binding or moving a chat
 * to a project. Bot connection and access control stay the host's. Tingly Box
 * shows the same chats on its bot page instead (BotChats).
 */
export default function ImSettingsPage({ setupPath }: { setupPath?: string } = {}) {
    return <BotChatsProvider><ImSettings setupPath={setupPath} /></BotChatsProvider>;
}

function ImSettings({ setupPath }: { setupPath?: string }) {
    const { t } = useTranslation('projects');
    useDocumentTitle([t('workspace.title')]);
    const { embedded } = useProjectsHost();
    const platformLabel = usePlatformLabel();
    const { bots, chats, bindings, chatsByBot, byChat, access } = useBotChats();

    const loading = bots === null || chats === null || bindings === null;
    // A newcomer (no chat bound yet) gets the guide open, each step ticked
    // off as it is done; anyone else can unfold it.
    const guide = useStepGuide(loading ? null : bindings.length === 0);

    return (
        <Box sx={{ flex: 1, overflowY: 'auto' }}>
            <PageContainer width="default" inset={embedded ? 'embedded' : 'standalone'}>
                <PageHeader
                    title={t('im.settings.title')}
                    subtitle={t('im.settings.intro')}
                    icon={<ChatBubble />}
                    actions={guide.offer && <GuideButton open={guide.asked} onToggle={guide.toggle} label={t('workspace.howItWorks')} hideLabel={t('workspace.hideGuide')} />}
                    sx={{ mb: space.header }}
                />

                {guide.shown && (
                    <StepGuide
                        sx={{ mb: 2 }}
                        steps={[
                            {
                                text: t('workspace.imStep1'),
                                done: !!bots?.length,
                                action: setupPath && (
                                    <Button component={RouterLink} to={setupPath} variant="outlined" size="small">
                                        {t('im.settings.manageBots', { defaultValue: 'Connect or manage bots' })}
                                    </Button>
                                ),
                            },
                            { text: t('workspace.imStep2'), done: !!chats?.some((c) => c.state === 'ok') },
                            { text: t('workspace.imStep3'), done: !!bindings?.length },
                        ]}
                    />
                )}

                {loading ? (
                    <Skeleton variant="rounded" height={180} />
                ) : bots.length === 0 ? (
                    <EmptyState icon={<ChatBubble />} title={t('im.settings.emptyTitle')} description={t('im.settings.emptyBody')} />
                ) : (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                        {bots.map((bot) => {
                            const rows = chatsByBot.get(bot.uuid) ?? [];
                            return (
                                <Surface key={bot.uuid} padding={0} sx={{ overflow: 'hidden' }}>
                                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.25, px: 2, py: 1.5, borderBottom: rows.length > 0 ? 1 : 0, borderColor: 'divider' }}>
                                        <PlatformMark platform={bot.platform} size={24} colored={rows.some((chat) => !!byChat.get(chatKey(chat.platform, chat.chatId)))} />
                                        <Box sx={{ minWidth: 0, flex: 1, display: 'flex', alignItems: 'baseline', columnGap: 1.5, rowGap: 0.25, flexWrap: 'wrap' }}>
                                            <Typography noWrap sx={{ fontWeight: fontWeights.semibold }}>{bot.name}</Typography>
                                            <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>
                                                <Dot color={bot.online ? 'text.secondary' : 'text.disabled'} />
                                                {platformLabel(bot.platform)} · {bot.online ? t('im.settings.online') : t('im.settings.offline')}
                                            </Typography>
                                        </Box>
                                        {access && (
                                            <Button size="small" variant="outlined" color="inherit" onClick={() => access(bot)}>{t('im.settings.access')}</Button>
                                        )}
                                    </Box>
                                    <BotChats botUuid={bot.uuid} />
                                </Surface>
                            );
                        })}
                    </Box>
                )}
            </PageContainer>

        </Box>
    );
}
