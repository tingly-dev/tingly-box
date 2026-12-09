import { lazy, Suspense, useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { Box, Button, Skeleton, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { CoachMark, GuideButton, PageHeader, StepGuide, useDocumentTitle, useStepGuide } from '@tingly/ui';
import { IM_SIDEBAR_ANCHOR_ID } from '../components/ProjectsSidebar';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { ProjectSummary } from '../client';
import type { ChannelBinding } from '../client/channelBindings';
import { Add, ArrowForward, ChatBubble, FolderOpen, Stack } from '../components/icons';
import { useChannelBindings, useProjectDirectory } from '../components/im/useImBindings';
import { ProjectCard } from '../components/project/ProjectCard';
import { WorkdirCard } from '../components/workdir/WorkdirCard';
import { useProjectList } from '../hooks/useProjectList';
import { useProjectsHost } from '../host/ProjectsHost';
import { NotificationControl } from '../notifications/NotificationControl';
import { NeedsYou } from '../components/workspace/NeedsYou';
import { readSession, writeSession } from '../utils/storage';
import { HomeProtoSwitch, readHomeProto } from '../prototypes/homeProtoSwitch';
import { disarmWorkspaceImHint, dismissWorkspaceImHint, imHintArmed, imHintDismissed } from '../utils/imHint';

/** How many recent items each section shows before "View all". */
export const RECENT = 3;

// While the first-visit hint at the IM section is up but not dismissed, the
// rest of this visit (the tab) stays quiet — a refresh included.
const IM_HINT_THIS_VISIT = 'workspace.imHint.seen';

const recent = (list: ProjectSummary[]) => [...list].sort((a, b) => b.updated_at.localeCompare(a.updated_at)).slice(0, RECENT);

function Section({ icon, title, body, action, onAction, viewAll, onViewAll, headerRef, steps, empty, children }: {
    icon: ReactNode;
    title: string;
    body: string;
    action: string;
    onAction: () => void;
    /** The full name of "All" for assistive tech (the section around it says it to the eye). */
    viewAll?: string;
    onViewAll?: () => void;
    /** Where a pointing hint can anchor (the IM section's enablement hint). */
    headerRef?: RefObject<HTMLDivElement | null>;
    /** The section's guide: open instead of cards while it is empty, on request after that. */
    steps: string[];
    /** Nothing in the section yet; null while loading. */
    empty: boolean | null;
    children?: ReactNode;
}) {
    const { t } = useTranslation('projects');
    const guide = useStepGuide(empty);
    const loading = empty === null;
    return (
        <Box component="section" aria-label={title} sx={{ mb: 5 }}>
            <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 2, mb: 2, flexWrap: 'wrap' }}>
                <Box sx={{ flex: 1, minWidth: 240 }}>
                    {/* fit-content keeps a small anchor: the coach mark sits beside this row, not beside the whole stretched block. */}
                    <Box ref={headerRef} sx={{ display: 'flex', alignItems: 'center', gap: 1, color: 'text.primary', width: 'fit-content' }}>
                        {icon}
                        <Typography variant="h5" component="h2">{title}</Typography>
                    </Box>
                    <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>{body}</Typography>
                </Box>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                    {guide.offer && <GuideButton open={guide.asked} onToggle={guide.toggle} label={t('workspace.howItWorks')} hideLabel={t('workspace.hideGuide')} />}
                    {empty === false && onViewAll && (
                        <Button variant="outlined" color="inherit" endIcon={<ArrowForward />} aria-label={viewAll} onClick={onViewAll} sx={{ color: 'text.secondary', borderColor: 'divider' }}>{t('workspace.viewAll')}</Button>
                    )}
                    {/* Solid only while the section is empty and this is its one next step. */}
                    <Button variant={empty ? 'contained' : 'outlined'} startIcon={<Add />} onClick={onAction}>{action}</Button>
                </Box>
            </Box>
            {loading ? (
                <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr', lg: '1fr 1fr 1fr' }, gap: 2 }}>
                    {[0, 1, 2].map((i) => <Skeleton key={i} variant="rounded" height={120} />)}
                </Box>
            ) : empty ? (
                <StepGuide steps={steps} />
            ) : (
                <>
                    {/* Past the empty state the first step (create one) is done. */}
                    {guide.shown && <StepGuide steps={steps.map((text, i) => ({ text, done: i === 0 }))} sx={{ mb: 2 }} />}
                    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr', lg: '1fr 1fr 1fr' }, gap: 2 }}>{children}</Box>
                </>
            )}
        </Box>
    );
}

/** IM bindings once there are some: one line (how many, which chats), with the page that manages them one click away. */
function ImLine({ bindings, directory, headerRef, steps, onManage }: {
    bindings: ChannelBinding[] | null;
    directory: Map<string, ProjectSummary>;
    headerRef: RefObject<HTMLDivElement | null>;
    steps: string[];
    onManage: () => void;
}) {
    const { t } = useTranslation('projects');
    const guide = useStepGuide(bindings === null ? null : false);
    const newest = [...(bindings ?? [])].sort((a, b) => b.updated_at.localeCompare(a.updated_at)).slice(0, RECENT);
    const places = newest.map((b) => `${b.chat_title} → ${directory.get(b.project_id)?.name ?? t('im.place.elsewhere')}`).join(' · ');
    return (
        <Box component="section" aria-label={t('im.title')} sx={{ mb: 5 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, px: 2, py: 1.25, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper' }}>
                <Box ref={headerRef} sx={{ display: 'flex', alignItems: 'center', gap: 1, flexShrink: 0, color: 'text.primary' }}>
                    <ChatBubble sx={{ fontSize: 18 }} />
                    <Typography component="h2" sx={{ fontSize: fontSizes.base, fontWeight: 600 }}>{t('im.title')}</Typography>
                </Box>
                {bindings === null ? (
                    <Skeleton variant="text" sx={{ flex: 1, fontSize: fontSizes.sm }} />
                ) : (
                    <>
                        <Typography noWrap title={places} sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                            {t('workspace.imBound', { count: bindings.length })} · {places}
                        </Typography>
                        <GuideButton open={guide.asked} onToggle={guide.toggle} label={t('workspace.howItWorks')} hideLabel={t('workspace.hideGuide')} />
                        <Button size="small" variant="outlined" color="inherit" endIcon={<ArrowForward sx={{ fontSize: 14 }} />} sx={{ flexShrink: 0, color: 'text.secondary', borderColor: 'divider' }} onClick={onManage}>{t('workspace.imManage')}</Button>
                    </>
                )}
            </Box>
            {/* A bound chat means every step is done. */}
            {guide.shown && <StepGuide steps={steps.map((text) => ({ text, done: true }))} sx={{ mt: 1.5 }} />}
        </Box>
    );
}

/**
 * Where Workspace opens: Projects and Workdir side by side as entry points,
 * with IM binding underneath when the host has it. Each shows its most recent
 * items once the user has any, and a three-step guide until then (after
 * that, "How it works" unfolds the same guide). The full
 * pages stay as they are (.design/workspace-home.md).
 */
// TEMPORARY (mock mode only): design prototypes of this page, .design/workspace-onboarding.md §5.
const WorkspaceHomeProto = lazy(() => import('../prototypes/WorkspaceHomeProto'));

export default function WorkspaceHomePage() {
    const [proto] = useState(readHomeProto);
    if (proto) return <Suspense fallback={null}><WorkspaceHomeProto variant={proto} /></Suspense>;
    return <><CurrentWorkspaceHome /><HomeProtoSwitch value={null} /></>;
}

function CurrentWorkspaceHome() {
    const { t } = useTranslation('projects');
    useDocumentTitle([t('workspace.title')]);
    const navigate = useNavigate();
    const { paths: routes, embedded, im } = useProjectsHost();
    const hasIm = !!(im && routes.im);
    const { projects, folders } = useProjectList();
    const { bindings } = useChannelBindings(hasIm);
    const directory = useProjectDirectory(hasIm);
    const steps = (prefix: 'projects' | 'workdir' | 'im') => [1, 2, 3].map((n) => t(`workspace.${prefix}Step${n}`));

    // The IM entry sits at the sidebar's bottom; when the Workspace power-up
    // is turned on, the first render of this page points a coach mark at that
    // layout entry. The enable action arms the hint; dismissed is remembered
    // for good; while it is up but not dismissed, the rest of this visit
    // stays quiet (a refresh included).
    const [imHintAnchor, setImHintAnchor] = useState<HTMLElement | null>(null);
    const imHeader = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!hasIm || imHintDismissed() || !imHintArmed() || readSession(IM_HINT_THIS_VISIT) === '1') return;
        // The dismissed check here is belt and braces: armWorkspaceImHint
        // already refuses to arm a dismissed hint.
        let poll: number | undefined;
        const show = (anchor: HTMLElement | null) => {
            // Marked only once actually shown, so a strict double render still shows it.
            writeSession(IM_HINT_THIS_VISIT, '1');
            disarmWorkspaceImHint();
            setImHintAnchor(anchor);
        };
        const look = (tries: number) => {
            const sidebar = document.getElementById(IM_SIDEBAR_ANCHOR_ID);
            if (sidebar) {
                show(sidebar);
                return;
            }
            // The sidebar is lazy-mounted; give it a moment. A layout without
            // the IM entry gets the hint on the page's own IM section instead.
            if (tries <= 0) {
                imHeader.current?.scrollIntoView({ block: 'center' });
                show(imHeader.current);
                return;
            }
            poll = window.setTimeout(() => look(tries - 1), 150);
        };
        const timer = window.setTimeout(() => look(20), 500);
        return () => {
            window.clearTimeout(timer);
            if (poll !== undefined) window.clearTimeout(poll);
        };
    }, [hasIm]);
    const closeImHint = () => {
        setImHintAnchor(null);
        dismissWorkspaceImHint();
    };

    return (
        <Box sx={{ flex: 1, overflowY: 'auto' }}>
            <Box sx={{ maxWidth: 1040, mx: 'auto', px: { xs: 2, md: embedded ? 3 : 4 }, pt: embedded ? { xs: 2, md: 3 } : { xs: 7, md: 5 }, pb: 6 }}>
                {/* The one preference the workspace owns everywhere (the standalone
                    app keeps it in its Settings page instead). */}
                <PageHeader title={t('workspace.title')} subtitle={t('workspace.intro')} actions={<NotificationControl />} sx={{ mb: 4 }} />

                <NeedsYou />

                <Section
                    icon={<Stack sx={{ fontSize: 22 }} />}
                    title={t('nav.projects')}
                    body={t('workspace.projectsBody')}
                    action={t('projects.new')}
                    onAction={() => navigate(`${routes.list}?new=1`)}
                    viewAll={t('workspace.viewAllProjects')}
                    onViewAll={() => navigate(routes.list)}
                    steps={steps('projects')}
                    empty={projects && projects.length === 0}
                >
                    {recent(projects ?? []).map((p) => <ProjectCard key={p.id} p={p} />)}
                </Section>

                <Section
                    icon={<FolderOpen sx={{ fontSize: 22 }} />}
                    title={t('workdir.title')}
                    body={t('workspace.workdirBody')}
                    action={t('workdir.add')}
                    onAction={() => navigate(`${routes.folder()}${routes.folder().includes('?') ? '&' : '?'}add=1`)}
                    viewAll={t('workspace.viewAllWorkdirs')}
                    onViewAll={() => navigate(routes.folder())}
                    steps={steps('workdir')}
                    empty={folders && folders.length === 0}
                >
                    {recent(folders ?? []).map((f) => <WorkdirCard key={f.id} f={f} />)}
                </Section>

                {hasIm && (bindings !== null && bindings.length === 0 ? (
                    <Section
                        icon={<ChatBubble sx={{ fontSize: 22 }} />}
                        title={t('im.title')}
                        body={t('workspace.imBody')}
                        action={t('workspace.imAction')}
                        onAction={() => navigate(routes.im!)}
                        headerRef={imHeader}
                        steps={steps('im')}
                        empty
                    />
                ) : (
                    <ImLine bindings={bindings} directory={directory} headerRef={imHeader} steps={steps('im')} onManage={() => navigate(routes.im!)} />
                ))}
            </Box>

            {hasIm && (
                <CoachMark
                    open={!!imHintAnchor}
                    anchorEl={imHintAnchor}
                    title={t('workspace.imHintTitle')}
                    text={t('workspace.imHintBody')}
                    gotItLabel={t('workspace.imHintGotIt')}
                    onDismiss={closeImHint}
                />
            )}
        </Box>
    );
}
