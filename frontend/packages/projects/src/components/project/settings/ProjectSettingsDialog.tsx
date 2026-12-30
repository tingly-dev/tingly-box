import { createContext, Fragment, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode, type Ref } from 'react';
import { textRole, fontWeights } from '@tingly/ui/theme/text';
import {
    Alert, Autocomplete, Box, Button, CircularProgress, Dialog, DialogContent, DialogTitle, Divider, IconButton, MenuItem, Stack, Switch,
    TableHead, TableRow, TextField, Tooltip, Typography, useMediaQuery, useTheme,
} from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { ConfirmDialog, EmptyState } from '@tingly/ui';
import { api, onHost, unwrap, type components, type CoordinatorPrompt, type MemoryFile, type OutputStyle, type paths, type Project, type ProjectRuntime, type PublishedFile, type SandboxRuntime, type Schedule, type Usage } from '../../../client';
import { TextEditDialog } from '../../TextEditDialog';
import { EffortPicker } from '../../EffortPicker';
import { Add, ArrowBack, ChevronRight, Close, Delete, Description, Info, Pencil, PlayArrow, Refresh } from '../../icons';
import { ForkProjectDialog } from './ForkProjectDialog';
import { DeleteProjectDialog } from './DeleteProjectDialog';
import { ScheduleEditDialog } from './ScheduleEditDialog';
import { ProjectFilesPanel } from '../library/PublishedFiles';
import { THREAD_PERMISSION_MODES } from '../../workdir/PermissionModeSelect';
import { useModels } from '../../../hooks/useModels';
import { subscribeProjectList } from '../../../hooks/projectListStore';
import { useNotify } from '../../../hooks/useNotify';
import { useProjectsHost } from '../../../host/ProjectsHost';
import { useMachine } from '../../../host/machine';
import { backgroundHeaders, hostOf } from '../../../utils/hosts';
import { useChannelBindings } from '../../im/useImBindings';
import { formatBytes, formatTokens, timeAgo } from '../../../utils/format';
import { estimateTokens } from '../../../utils/tokens';
import { usageEntries } from '../../usage/usageData';
import { UsageCard, UsageHeadCell, UsageRows, UsageStatStrip } from '../../usage/UsageViews';
import { quotaErrors, quotaOf, quotaValues, type MemoryUnit, type Quota } from './quota';
import { directoryPayload, primaryPath, projectDirectories, RepoField, type RepoEntry } from './RepoField';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { buttonMinWidth, iconButtonPadding } from '@tingly/ui/theme/buttons';
import { form } from '@tingly/ui/theme/forms';
import { settingsLayout } from '../../../theme/tokens';

// Keep the runtime ID for existing ?settings=runtime links. Defaults use the
// same order, omitting tabs whose contents belong to a single project.
const SETTINGS_TABS = [
    { id: 'basic', label: 'tabBasic', group: 'project', defaults: true },
    { id: 'directories', label: 'tabDirectories', group: 'project', defaults: false },
    { id: 'automation', label: 'tabAutomation', group: 'agents', defaults: true },
    { id: 'prompt', label: 'tabPrompt', group: 'agents', defaults: true },
    { id: 'memory', label: 'tabMemory', group: 'agents', defaults: false },
    { id: 'skills', label: 'tabSkills', group: 'agents', defaults: true },
    { id: 'schedule', label: 'tabSchedule', group: 'work', defaults: false },
    { id: 'github', label: 'tabGithub', group: 'work', defaults: true },
    { id: 'files', label: 'tabFiles', group: 'work', defaults: false },
    { id: 'runtime', label: 'sandbox', group: 'runtime', defaults: true },
    { id: 'usage', label: 'tabUsage', group: 'runtime', defaults: false },
] as const;
const SETTINGS_GROUPS = ['project', 'agents', 'work', 'runtime'] as const;
export type SettingsTab = (typeof SETTINGS_TABS)[number]['id'] | 'notifications';
// The dialog edits the project defaults rather than one project: the tabs
// leave out what belongs to one project (name, directories, sources).
const DefaultsMode = createContext(false);

// In one project's settings: the project defaults, read as the dialog opens,
// and how to make a tab's saved settings the defaults (after a confirm).
type TabDefaults = { defaults: Project; saveAs: (body: Patch) => void };
const TabDefaultsContext = createContext<TabDefaults | null>(null);

/** A tab's link to the project defaults: whether its saved settings differ
 * from them, and a save of the tab's saved settings as the defaults (in the
 * footer). bodyOf reads the tab's settings off a project. */
function useTabDefaults(project: Project, bodyOf: (p: Project) => Patch): TabDefaultsBar | undefined {
    const ctx = useContext(TabDefaultsContext);
    if (!ctx) return undefined;
    const mine = bodyOf(project);
    return {
        differs: JSON.stringify(mine) !== JSON.stringify(bodyOf(ctx.defaults)),
        onSaveAs: () => ctx.saveAs(mine),
    };
}
type TabDefaultsBar = { differs: boolean; onSaveAs: () => void };

/** One card's reset to the project defaults: shown in the card's header when
 * its saved settings differ from them; it fills only that card's form (saved
 * only with Save). bodyOf reads the card's settings off a project, fill puts
 * them into the card's form. */
function useCardDefaults(project: Project, bodyOf: (p: Project) => Patch, fill: (p: Project) => void): CardReset | undefined {
    const ctx = useContext(TabDefaultsContext);
    if (!ctx) return undefined;
    return {
        differs: JSON.stringify(bodyOf(project)) !== JSON.stringify(bodyOf(ctx.defaults)),
        onReset: () => fill(ctx.defaults),
    };
}
type CardReset = { differs: boolean; onReset: () => void };

const MAX_INSTRUCTIONS = 16000;
// Until the server reports its limit (/projects/runtime).
const MAX_RUNNING_FALLBACK = 100;
// The groups of GitHub writes a project can let its threads do on their own,
// in the order the server lists them (project.GitHubGroups).
const GITHUB_GROUPS = ['publish', 'rewrite', 'others', 'close', 'merge'] as const;
// The three shortcuts above the five switches. They set the same field.
const GITHUB_PRESETS = [
    { key: 'askAll', groups: [] as string[] },
    { key: 'daily', groups: ['publish'] },
    { key: 'autonomous', groups: [...GITHUB_GROUPS] },
] as const;
const mono = { fontFamily: fontMono } as const;

/** The server's cap on the decision card expiry (MaxDecisionExpiryHours): thirty days. */
const MAX_DECISION_EXPIRY_HOURS = 720;
/** The auto-answer choices the Automation tab offers; a custom wait set elsewhere is kept as one more. */
const AUTO_ANSWER_CHOICES = ['off', 'delay', 'delay:15', 'delay:30', 'delay:60', 'now'] as const;

type Patch = NonNullable<paths['/api/v1/projects/{id}']['patch']['requestBody']>['content']['application/json'];
type Mode = NonNullable<Patch['thread_permission_mode']>;
type Effort = '' | 'low' | 'medium' | 'high' | 'max';
// The isolation axes, in the order the server lists them (sandbox.Axes).
const AXES = ['storage', 'network', 'exec', 'credentials', 'resources'] as const;

const sameGroups = (a: readonly string[], b: readonly string[]) => [...a].sort().join() === [...b].sort().join();

// One control height and one numeric width for the whole dialog, so inputs in
// 基本 and 运行 line up instead of sizing to their value.
const CONTROL_HEIGHT = form.height.regular;
const NUMERIC_WIDTH = 200;
// The two switch columns of the notification settings.
const CHANNEL_WIDTH = 72;
// The trailing unit/suffix slot inside a numeric control; memory puts the
// MiB/GiB picker here, the other quotas reserve it so their number area matches.
const UNIT_WIDTH = 72;

// The quiet pickers the host renders (profile, model) become the same
// outlined, fixed-height controls as every other field. A long value is
// ellipsised by the picker's own no-wrap label, so the control never resizes.
const pickerStackSx = {
    display: 'flex', flexDirection: 'column', gap: 1, width: '100%', minWidth: 0,
    '& > .MuiInputBase-root': {
        width: '100%', minWidth: 0, height: CONTROL_HEIGHT, boxSizing: 'border-box',
        border: 1, borderColor: 'divider', borderRadius: radius.row, px: 1.5, color: 'text.primary',
    },
    '& .MuiSelect-select': { minWidth: 0, overflow: 'hidden', px: '0 !important', py: '0 !important', display: 'flex', alignItems: 'center' },
    '& .MuiSelect-icon': { right: 0 },
    '& .MuiTypography-root': { overflow: 'hidden', textOverflow: 'ellipsis', fontSize: fontSizes.base },
} as const;

// A container for a quiet control (the effort button) at the shared height.
const controlSx = {
    display: 'flex', alignItems: 'center', width: '100%', minWidth: 0,
    height: CONTROL_HEIGHT, boxSizing: 'border-box',
    border: 1, borderColor: 'divider', borderRadius: radius.row, px: 1.5,
    '& > .MuiButton-root': { width: '100%', height: '100%', px: 0, justifyContent: 'space-between', color: 'text.primary', fontSize: fontSizes.base },
} as const;

// Give numeric fields the whole column, including on phones.
function FormGrid({ children, columns = 2 }: { children: ReactNode; columns?: 2 | 3 }) {
    return (
        <Box sx={{ display: 'grid', gridTemplateColumns: { xs: 'minmax(0, 1fr)', sm: 'repeat(2, minmax(0, 1fr))', md: `repeat(${columns}, minmax(0, 1fr))` }, gap: 2, alignItems: 'start' }}>
            {children}
        </Box>
    );
}

function Control({ children }: { children: ReactNode }) {
    return <Box sx={controlSx}>{children}</Box>;
}

// The one numeric control: sized by its grid column, label above, optional trailing
// unit slot, error/help underneath. Concurrency and every quota use it.
function NumericField({ label, hint, value, onChange, inputMode, disabled, error, helperText, unit }: {
    label: string; hint?: string; value: string; onChange: (v: string) => void;
    inputMode: 'numeric' | 'decimal'; disabled?: boolean; error?: boolean; helperText?: string; unit?: ReactNode;
}) {
    return (
        <Box sx={{ minWidth: 0 }}>
            <Field label={label} hint={hint}>
                <TextField value={value} onChange={(e) => onChange(e.target.value)} disabled={disabled} error={error} helperText={helperText}
                    size="small" fullWidth
                    slotProps={{
                        htmlInput: { inputMode, 'aria-label': label },
                        input: { sx: { height: CONTROL_HEIGHT, boxSizing: 'border-box' }, endAdornment: unit },
                    }} />
            </Field>
        </Box>
    );
}

// The runtime threads run in: the ones this server ships, from
// /projects/runtime. Its level on each axis is shown under it, so what a
// choice means is spelled out, whatever the runtime.
function SandboxField({ value, onChange, runtimes, inputRef }: { value: string; onChange: (v: string) => void; runtimes: SandboxRuntime[]; inputRef?: Ref<HTMLInputElement> }) {
    const { t } = useTranslation('projects');
    const name = (s: SandboxRuntime) => t(`projectSettings.sandboxes.${s.name}`, { defaultValue: s.name });
    const current = runtimes.find((s) => s.name === value);
    return (
        <TextField select value={value} onChange={(e) => onChange(e.target.value)} inputRef={inputRef} size="small" fullWidth
            helperText={current && !current.available ? `${t('projectSettings.sandboxUnavailable')}: ${current.reason}` : undefined}
            error={!!current && !current.available}
            slotProps={{ select: { inputProps: { 'aria-label': t('projectSettings.sandbox') } } }}>
            {runtimes.map((s) => (
                <MenuItem key={s.name} value={s.name} disabled={!s.available && s.name !== value}>
                    <Box>
                        <Typography>{name(s)}</Typography>
                        {!s.available && <Typography variant="body2" color="text.secondary">{s.reason}</Typography>}
                    </Box>
                </MenuItem>
            ))}
            {!current && <MenuItem value={value}>{value}</MenuItem>}
        </TextField>
    );
}

// What the chosen runtime gives on each axis, one line each. The project's
// own quotas turn "resources" into "limited" without a second control.
function SandboxAxes({ current, limited, sandbox }: { current?: SandboxRuntime; limited: boolean; sandbox: string }) {
    const { t } = useTranslation('projects');
    if (!current) return null;
    const level = (a: (typeof AXES)[number]) => (a === 'resources' && limited && sandbox !== 'host' ? 'limited' : current.levels[a]);
    return (
        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, overflow: 'hidden' }}>
            {AXES.map((a, i) => (
                <Box key={a} sx={{ display: 'flex', gap: 2, px: 1.5, py: 1, borderTop: i === 0 ? 0 : 1, borderColor: 'divider' }}>
                    <Typography variant="body2" color="text.secondary" sx={{ width: settingsLayout.axisLabelWidth, flexShrink: 0 }}>{t(`projectSettings.axes.${a}`)}</Typography>
                    <Typography variant="body2" sx={{ color: 'text.primary' }}>{t(`projectSettings.levels.${a}.${level(a)}`, { defaultValue: level(a) ?? '' })}</Typography>
                </Box>
            ))}
        </Box>
    );
}

function ModelField({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
    const { models } = useModels('projects');
    const { t } = useTranslation('projects');
    return (
        <Autocomplete
            freeSolo
            options={models.map((m) => m.id)}
            value={value}
            onInputChange={(_, v) => onChange(v)}
            renderInput={(params) => (
                <TextField {...params} size="small" placeholder={t('projectSettings.modelDefault')}
                    slotProps={{ ...params.slotProps, htmlInput: { ...params.slotProps?.htmlInput, 'aria-label': label, title: value || undefined, style: { ...mono, fontSize: fontSizes.base } } }} />
            )}
        />
    );
}

// The detail behind an info icon. It reads on hover and on keyboard focus,
// and its accessible name is the detail itself, so a screen reader gets the
// full explanation without the icon having visible text.
function Hint({ text }: { text: string }) {
    return (
        <Tooltip title={text} arrow enterTouchDelay={0}>
            <IconButton size="small" aria-label={text}
                sx={{ p: iconButtonPadding.inline, color: 'text.disabled', '&:hover, &:focus-visible': { color: 'text.secondary' } }}>
                <Info sx={{ fontSize: fontSizes.title }} />
            </IconButton>
        </Tooltip>
    );
}

/** A label row (short label + optional info icon) above its control. */
function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
    return (
        <Stack spacing={0.75} sx={{ minWidth: 0 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minHeight: 24 }}>
                <Typography variant="body2" sx={{ fontWeight: fontWeights.medium, color: 'text.primary' }}>{label}</Typography>
                {hint && <Hint text={hint} />}
            </Box>
            {children}
        </Stack>
    );
}

/** One settings block: a titled card, its explanation behind an info icon. */
function Card({ title, hint, action, reset, children }: { title: string; hint?: string; action?: ReactNode; reset?: CardReset; children: ReactNode }) {
    const { t } = useTranslation('projects');
    return (
        <Box component="section" aria-label={title}
            sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 1, minHeight: 48, px: 2, py: 1, borderBottom: 1, borderColor: 'divider' }}>
                <Typography sx={{ fontWeight: fontWeights.semibold, color: 'text.primary', flex: '1 1 auto', minWidth: 0 }}>{title}</Typography>
                {hint && <Hint text={hint} />}
                {action}
                {reset?.differs && <Button size="small" color="inherit" onClick={reset.onReset}>{t('projectDefaults.resetCard')}</Button>}
            </Box>
            <Stack spacing={2} sx={{ p: 2 }}>{children}</Stack>
        </Box>
    );
}

/** The card of the actions that take the project away: outlined in red, last on the page. */
function DangerZone({ title, hint, children }: { title: string; hint: string; children: ReactNode }) {
    return (
        <Box component="section" aria-label={title}
            sx={{ border: 1, borderColor: 'error.main', borderRadius: radius.card, bgcolor: 'background.paper' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minHeight: 48, px: 2, py: 1, borderBottom: 1, borderColor: 'divider' }}>
                <Typography sx={{ fontWeight: fontWeights.semibold, color: 'error.main', flex: 1, minWidth: 0 }}>{title}</Typography>
                <Hint text={hint} />
            </Box>
            <Stack spacing={2} sx={{ p: 2 }}>{children}</Stack>
        </Box>
    );
}

/** An ActionRow's button: one word, all the same width, so the column lines up. */
function ActionButton({ color, onClick, children }: { color?: 'error'; onClick: () => void; children: ReactNode }) {
    return <Button variant="outlined" color={color} onClick={onClick} sx={{ minWidth: buttonMinWidth }}>{children}</Button>;
}

/** One settings action: what it does on the left, its button on the right. */
function ActionRow({ title, hint, action }: { title: string; hint: string; action: ReactNode }) {
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 2 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flex: 1, minWidth: 0 }}>
                <Typography sx={{ fontWeight: fontWeights.semibold, color: 'text.primary' }}>{title}</Typography>
                <Hint text={hint} />
            </Box>
            {action}
        </Box>
    );
}

// The per-thread limits: empty is no limit, no value is suggested. They apply
// inside a sandbox, so they wait on the runtime being one.
function QuotaFields({ value, onChange, enabled, onEnableSandbox }: { value: Quota; onChange: (q: Quota) => void; enabled: boolean; onEnableSandbox?: () => void }) {
    const { t } = useTranslation('projects');
    const err = quotaErrors(value);
    const set = (patch: Partial<Quota>) => onChange({ ...value, ...patch });
    return (
        <Box role="group" aria-label={t('projectSettings.quotaTitle')}>
            <FormGrid columns={3}>
                <NumericField label={t('projectSettings.quota.memory')} value={value.memory} onChange={(v) => set({ memory: v })}
                    inputMode="decimal" disabled={!enabled} error={err.memory} helperText={err.memory ? t('projectSettings.quota.memoryMin') : undefined}
                    unit={
                        <Box sx={{ width: UNIT_WIDTH, display: 'flex', justifyContent: 'flex-end' }}>
                            <TextField select variant="standard" value={value.unit} onChange={(e) => set({ unit: e.target.value as MemoryUnit })} disabled={!enabled}
                                sx={{ width: '100%' }} slotProps={{ input: { disableUnderline: true } }}>
                                <MenuItem value="MiB">MiB</MenuItem>
                                <MenuItem value="GiB">GiB</MenuItem>
                            </TextField>
                        </Box>
                    } />
                <NumericField label={t('projectSettings.quota.processes')} value={value.tasks} onChange={(v) => set({ tasks: v })}
                    inputMode="numeric" disabled={!enabled} error={err.tasks} helperText={err.tasks ? t('projectSettings.quota.processesMin') : undefined}
                    unit={<Box sx={{ width: UNIT_WIDTH }} />} />
                <NumericField label={t('projectSettings.quota.cpu')} value={value.cores} onChange={(v) => set({ cores: v })}
                    inputMode="decimal" disabled={!enabled} error={err.cores} helperText={err.cores ? t('projectSettings.quota.cpuMin') : undefined}
                    unit={<Box sx={{ width: UNIT_WIDTH }} />} />
            </FormGrid>
            {!enabled && onEnableSandbox && <Box sx={{ mt: 1 }}><Button size="small" onClick={onEnableSandbox}>{t('projectSettings.switchToSandbox')}</Button></Box>}
        </Box>
    );
}

// The footer every tab shares: one save for this tab, and a reset that never
// touches the project until Save is pressed.
function SaveBar({ dirty, canSave, onSave, onDiscard, tabDefaults }: { dirty: boolean; canSave: boolean; onSave: () => void; onDiscard: () => void; tabDefaults?: TabDefaultsBar }) {
    const { t } = useTranslation('projects');
    const defaults = useContext(DefaultsMode);
    // A project's tab, saved: how it stands against the project defaults.
    const vsDefaults = !dirty && tabDefaults && (tabDefaults.differs ? (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flex: '1 1 auto', minWidth: 0, ml: -1 }}>
            <Button size="small" color="inherit" onClick={tabDefaults.onSaveAs}>{t('projectDefaults.saveTabAs')}</Button>
        </Box>
    ) : <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>{t('projectDefaults.sameAsDefaults')}</Typography>);
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 1.5, rowGap: 0.5, py: 1.5, borderTop: 1, borderColor: 'divider', bgcolor: 'background.paper', flexShrink: 0 }}>
            {vsDefaults || <Typography variant="caption" color="text.secondary" sx={{ flex: 1 }}>{dirty ? t('projectSettings.unsavedChanges') : defaults ? t('projectDefaults.footer') : ''}</Typography>}
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, ml: 'auto' }}>
                <Button size="small" disabled={!dirty} onClick={onDiscard}>{t('projectSettings.discard')}</Button>
                <Button variant="contained" disabled={!dirty || !canSave} onClick={onSave}>{defaults ? t('projectDefaults.save') : t('common.save')}</Button>
            </Box>
        </Box>
    );
}

// A tab's body scrolls; its save bar stays at the bottom of the dialog.
function TabPage({ children, footer }: { children: ReactNode; footer: ReactNode }) {
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', pr: 0.5, pt: 1, pb: 2 }}>{children}</Box>
            {footer}
        </Box>
    );
}

// One scope's model and thinking effort, side by side: the model takes the
// width, the effort sits at a fixed narrower width to its right. They share a
// row (and bottom-aligned controls) from `sm` up; below it the two stack.
function ModelEffort({ label, hint, effortLabel, value, onChange, effort, onEffort, launch }: {
    label: string; hint: string; effortLabel: string; value: string; onChange: (v: string) => void;
    effort: Effort; onEffort: (v: Effort) => void; launch?: ReactNode;
}) {
    const { t } = useTranslation('projects');
    return (
        <Box role="group" aria-label={label} sx={{ display: 'flex', flexDirection: { xs: 'column', sm: 'row' }, alignItems: { sm: 'flex-end' }, gap: 2, minWidth: 0 }}>
            <Box sx={{ flex: 1, minWidth: 0 }}>
                <Field label={label} hint={hint}>
                    {launch ? <Stack sx={pickerStackSx} title={value || undefined}>{launch}</Stack> : <ModelField label={label} value={value} onChange={onChange} />}
                </Field>
            </Box>
            <Box sx={{ width: { xs: '100%', sm: NUMERIC_WIDTH }, flexShrink: 0 }}>
                <Field label={effortLabel} hint={t('projectSettings.effortHelp')}>
                    <Control><EffortPicker value={effort} onChange={(v) => onEffort(v as Effort)} /></Control>
                </Field>
            </Box>
        </Box>
    );
}

function Basic({ project, patch, runtime, runtimeError, maxLimit, onDirtyChange, onFork, onDelete }: {
    project: Project; patch: (p: Patch) => Promise<void>; runtime: ProjectRuntime | null; runtimeError: boolean;
    maxLimit: number; onDirtyChange: (dirty: boolean) => void; onFork: () => void; onDelete: () => void;
}) {
    const { t } = useTranslation('projects');
    const { session } = useProjectsHost();
    const notify = useNotify();
    const defaults = useContext(DefaultsMode);
    const [name, setName] = useState(project.name);
    const [goal, setGoal] = useState(project.goal);
    const [coord, setCoord] = useState(project.coordinator_model);
    const [threadModel, setThreadModel] = useState(project.thread_model);
    const [coordProfile, setCoordProfile] = useState(project.coordinator_profile || '');
    const [threadProfile, setThreadProfile] = useState(project.thread_profile || '');
    type Reset = components['schemas']['ThreadModelReset'];
    const [preview, setPreview] = useState<Reset | null>(null);
    const [resetting, setResetting] = useState(false);
    const [resetResult, setResetResult] = useState('');
    const modelsDirty = threadModel !== project.thread_model || threadProfile !== (project.thread_profile || '')
        || coord !== project.coordinator_model || coordProfile !== (project.coordinator_profile || '');
    useEffect(() => {
        if (modelsDirty) setPreview(null);
    }, [modelsDirty, preview]);

    const resetModels = async (confirmed?: Reset) => {
        if (modelsDirty || resetting) return;
        setResetting(true);
        setResetResult('');
        setPreview(null);
        const params = { path: { id: project.id } };
        try {
            if (confirmed) {
                const result = await unwrap(api.POST('/api/v1/projects/{id}/thread-model-reset', { params, body: confirmed }));
                setResetResult(t('projectSettings.resetDone', { count: result.affected }));
            } else {
                const result = await unwrap(api.GET('/api/v1/projects/{id}/thread-model-reset', { params }));
                if (result.affected) setPreview(result);
                else setResetResult(t('projectSettings.resetNone'));
            }
        } catch (e) {
            setResetResult(t('projectSettings.resetFailed'));
            notify((e as Error).message, 'error');
        } finally {
            setResetting(false);
        }
    };
    const [coordEffort, setCoordEffort] = useState<Effort>((project.coordinator_effort || '') as Effort);
    const [threadEffort, setThreadEffort] = useState<Effort>((project.thread_effort || '') as Effort);
    const [mode, setMode] = useState<Mode>((project.thread_permission_mode || 'auto') as Mode);
    const [maxRunning, setMaxRunning] = useState(String(project.max_running_threads));

    useEffect(() => setName(project.name), [project.name]);
    useEffect(() => setGoal(project.goal), [project.goal]);
    useEffect(() => setCoord(project.coordinator_model), [project.coordinator_model]);
    useEffect(() => setThreadModel(project.thread_model), [project.thread_model]);
    useEffect(() => setCoordProfile(project.coordinator_profile || ''), [project.coordinator_profile]);
    useEffect(() => setThreadProfile(project.thread_profile || ''), [project.thread_profile]);
    useEffect(() => setCoordEffort((project.coordinator_effort || '') as Effort), [project.coordinator_effort]);
    useEffect(() => setThreadEffort((project.thread_effort || '') as Effort), [project.thread_effort]);
    useEffect(() => setMode((project.thread_permission_mode || 'auto') as Mode), [project.thread_permission_mode]);
    useEffect(() => setMaxRunning(String(project.max_running_threads)), [project.max_running_threads]);

    const runningValue = /^\d+$/.test(maxRunning.trim()) ? Number(maxRunning) : NaN;
    const runningInvalid = !(runningValue >= 1 && runningValue <= maxLimit);
    const dirty = name !== project.name || goal !== project.goal || coord !== project.coordinator_model || threadModel !== project.thread_model
        || coordEffort !== (project.coordinator_effort || '') || threadEffort !== (project.thread_effort || '')
        || mode !== (project.thread_permission_mode || 'auto')
        || runningValue !== project.max_running_threads
        || (!!session?.launchPickers && (coordProfile !== (project.coordinator_profile || '') || threadProfile !== (project.thread_profile || '')));
    const canSave = (defaults || !!name.trim()) && !runningInvalid;

    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);

    // Only the thread defaults carry over to new projects from this tab.
    const fillDefaults = (src: Project) => {
        setCoord(src.coordinator_model); setThreadModel(src.thread_model);
        setCoordProfile(src.coordinator_profile || ''); setThreadProfile(src.thread_profile || '');
        setCoordEffort((src.coordinator_effort || '') as Effort); setThreadEffort((src.thread_effort || '') as Effort);
        setMode((src.thread_permission_mode || 'auto') as Mode);
        setMaxRunning(String(src.max_running_threads));
    };
    const basicDefaultsOf = (src: Project): Patch => ({
        coordinator_model: src.coordinator_model, thread_model: src.thread_model,
        coordinator_effort: (src.coordinator_effort || '') as Effort, thread_effort: (src.thread_effort || '') as Effort,
        thread_permission_mode: (src.thread_permission_mode || 'auto') as Mode, max_running_threads: src.max_running_threads,
        ...(session?.launchPickers ? { coordinator_profile: src.coordinator_profile || '', thread_profile: src.thread_profile || '' } : {}),
    });
    const tabDefaults = useTabDefaults(project, basicDefaultsOf);
    const threadDefaultsReset = useCardDefaults(project, basicDefaultsOf, fillDefaults);
    const discard = () => {
        setName(project.name); setGoal(project.goal); fillDefaults(project);
    };

    const save = () => {
        const body: Patch = {
            // The defaults hold no name or goal.
            ...(defaults ? {} : { name, goal }),
            coordinator_model: coord, thread_model: threadModel,
            coordinator_effort: coordEffort, thread_effort: threadEffort,
            thread_permission_mode: mode, max_running_threads: runningValue,
        };
        if (session?.launchPickers) {
            body.coordinator_profile = coordProfile;
            body.thread_profile = threadProfile;
        }
        void patch(body);
    };

    const launch = (value: { profile: string; model: string }, onChange: (next: { profile: string; model: string }) => void) =>
        session?.launchPickers?.({ value, onChange, variant: 'field' });

    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave={canSave} onSave={save} onDiscard={discard} tabDefaults={tabDefaults} />}>
            <Stack spacing={2}>
                {!defaults && <Box sx={{ display: 'grid', gridTemplateColumns: { md: 'minmax(0, 1fr) minmax(0, 2fr)' }, gap: 2 }}>
                    <Field label={t('project.name')}>
                        <TextField value={name} onChange={(e) => setName(e.target.value)} size="small" fullWidth
                            slotProps={{ htmlInput: { 'aria-label': t('project.name') } }} />
                    </Field>
                    <Field label={t('project.goal')} hint={t('project.goalHelp')}>
                        <TextField value={goal} onChange={(e) => setGoal(e.target.value)} placeholder={t('project.goalPlaceholder')} size="small" fullWidth
                            slotProps={{ htmlInput: { 'aria-label': t('project.goal') } }} />
                    </Field>
                </Box>}

                <Card title={t('projectSettings.threadDefaults')} hint={t('projectSettings.threadDefaultsHelp')} reset={threadDefaultsReset}>
                    <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', sm: `minmax(0, 1fr) ${NUMERIC_WIDTH}px` }, gap: 2 }}>
                        <Field label={t('projectSettings.permissionMode')} hint={t(`projectSettings.mode.${mode}Help`)}>
                            <TextField select value={mode} onChange={(e) => setMode(e.target.value as Mode)} size="small"
                                slotProps={{ select: { inputProps: { 'aria-label': t('projectSettings.permissionMode') } } }}>
                                {(THREAD_PERMISSION_MODES.includes(mode) ? THREAD_PERMISSION_MODES : [...THREAD_PERMISSION_MODES, mode]).map((m) => (
                                    <MenuItem key={m} value={m}><Box component="span" sx={{ ...mono, fontSize: fontSizes.base, mr: 1 }}>{m}</Box>{t(`projectSettings.mode.${m}`)}</MenuItem>
                                ))}
                            </TextField>
                        </Field>
                        <NumericField label={t('projectSettings.maxRunning')} hint={t('projectSettings.maxRunningHelp')} value={maxRunning} onChange={setMaxRunning}
                            inputMode="numeric" error={runningInvalid}
                            helperText={runningInvalid ? t('projectSettings.maxRunningInvalid', { max: maxLimit }) : undefined} />
                    </Box>
                    {mode === 'bypassPermissions' && <Alert severity="warning">{t('projectSettings.bypassWarning')}</Alert>}
                    <ModelEffort label={t('projectSettings.coordinatorModel')} hint={t('projectSettings.coordinatorModelHelp')}
                        effortLabel={t('projectSettings.coordinatorEffort')}
                        value={coord} onChange={setCoord} effort={coordEffort} onEffort={setCoordEffort}
                        launch={launch({ profile: coordProfile, model: coord }, (next) => { setCoordProfile(next.profile); setCoord(next.model); })} />
                    <ModelEffort label={t('projectSettings.threadModel')} hint={t('projectSettings.threadModelHelp')}
                        effortLabel={t('projectSettings.threadEffort')}
                        value={threadModel} onChange={setThreadModel} effort={threadEffort} onEffort={setThreadEffort}
                        launch={launch({ profile: threadProfile, model: threadModel }, (next) => { setThreadProfile(next.profile); setThreadModel(next.model); })} />
                    {!defaults && !project.archived_at && project.type === 'project' && <Stack sx={{ alignItems: 'flex-start' }}>
                        <Button size="small" color="inherit" startIcon={<Refresh />} disabled={modelsDirty || resetting}
                            onClick={() => void resetModels()}>{t('projectSettings.resetModels')}</Button>
                        <Typography variant="caption" color="text.secondary" role="status">
                            {modelsDirty ? t('projectSettings.resetSave') : resetResult}
                        </Typography>
                        <ConfirmDialog open={!!preview && !modelsDirty} title={t('projectSettings.resetModels')}
                            description={preview && t('projectSettings.resetBody', {
                                project: project.name, count: preview.affected,
                                model: [preview.profile, preview.model || t('projectSettings.modelDefault')].filter(Boolean).join(' / '),
                            })}
                            confirmLabel={t('projectSettings.resetConfirm')} cancelLabel={t('common.cancel')}
                            onClose={() => setPreview(null)} onConfirm={() => preview && void resetModels(preview)} />
                    </Stack>}
                </Card>

                {!defaults && <><Card title={t('projectSettings.runtimeDiagnostics')} hint={t('projectSettings.runtimeDiagnosticsHelp')}>
                    {runtime ? runtime.cli_path ? (
                        <Typography variant="body2" color="text.secondary">
                            {t('projectSettings.runtimeCli')} <Box component="span" sx={{ ...mono, color: 'text.primary' }}>{runtime.cli_path}</Box>
                        </Typography>
                    ) : (
                        <Alert severity="warning">{t('projectSettings.runtimeMissing')} <Box component="code" sx={mono}>npm install -g @anthropic-ai/claude-code</Box></Alert>
                    ) : (
                        <Typography variant="body2" color="text.secondary">{runtimeError ? t('projectSettings.runtimeLoadFailed') : t('projectSettings.runtimeLoading')}</Typography>
                    )}
                    {runtime && (
                        <Typography variant="body2" color="text.secondary">
                            {runtime.base_url
                                ? <>{t('projectSettings.runtimeVia')} <Box component="span" sx={{ ...mono, color: 'text.primary' }}>{runtime.base_url}</Box></>
                                : t('projectSettings.runtimeOwnLogin')}
                        </Typography>
                    )}
                </Card>

                <Card title={t('projectSettings.projectManagement')} hint={t('projectSettings.projectManagementHelp')}>
                    <Stack spacing={1.5} divider={<Divider />}>
                        <ActionRow title={project.paused ? t('projectSettings.resume') : t('projectSettings.pause')} hint={t('projectSettings.pauseHelp')}
                            action={<ActionButton onClick={() => void patch({ paused: !project.paused })}>{project.paused ? t('projectSettings.resumeAction') : t('projectSettings.pauseAction')}</ActionButton>} />
                        {project.type !== 'folder' && (
                            <ActionRow title={t('projectSettings.fork')} hint={t('projectSettings.forkHelp')}
                                action={<ActionButton onClick={onFork}>{t('projectSettings.forkAction')}</ActionButton>} />
                        )}
                    </Stack>
                </Card>

                <DangerZone title={t('deletion.dangerZone')} hint={t('deletion.dangerZoneHelp')}>
                    <Stack spacing={1.5} divider={<Divider />}>
                        <ActionRow title={project.archived_at ? t('projectSettings.unarchive') : t('projectSettings.archive')} hint={t('projectSettings.archiveHelp')}
                            action={<ActionButton color="error" onClick={() => void patch({ archived: !project.archived_at })}>{project.archived_at ? t('projectSettings.unarchiveAction') : t('projectSettings.archiveAction')}</ActionButton>} />
                        {project.type !== 'folder' && (
                            <ActionRow title={t('deletion.deleteTitle')} hint={t('deletion.deleteHelp')}
                                action={<ActionButton color="error" onClick={onDelete}>{t('deletion.deleteAction')}</ActionButton>} />
                        )}
                    </Stack>
                </DangerZone></>}
            </Stack>
        </TabPage>
    );
}

// The Directories tab: the project's working directories and whether the
// Project files tab reads them. One save bar; a rename on Basic does not wait
// on the server's directory checks. Not a defaults tab: paths are on disk.
function DirectoriesTab({ project, patch, onDirtyChange }: {
    project: Project; patch: (p: Patch) => Promise<void>; onDirtyChange: (dirty: boolean) => void;
}) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    // Its directories are on the machine it is on (D14).
    const machineScope = useMachine();
    const machine = machineScope ?? hostOf(project.id);
    const [repos, setRepos] = useState<RepoEntry[]>(projectDirectories(project));
    const [primary, setPrimary] = useState(primaryPath(project));
    // The Project files tab reads these directories; off until turned on here.
    const savedFiles = !!project.config?.project_files;
    const [filesOn, setFilesOn] = useState(savedFiles);
    const filesDirty = filesOn !== savedFiles;
    useEffect(() => { setRepos(projectDirectories(project)); setPrimary(primaryPath(project)); }, [project.repos, project.primary_repo_path]);
    useEffect(() => setFilesOn(savedFiles), [savedFiles]);
    // A directory's remote page is recorded when it is added; a remote changed
    // later (or a directory added before pages were recorded) is caught up here,
    // by hand. The rows keep any edit begun meanwhile.
    const [readingRemotes, setReadingRemotes] = useState(false);
    const readRemotes = () => {
        setReadingRemotes(true);
        unwrap(api.POST('/api/v1/projects/{id}/directories/remotes', { params: { path: { id: project.id } } })).then((p) => {
            const pages = new Map((p.repos ?? []).map((r) => [r.path, r.remote_url]));
            setRepos((rows) => rows.map((r) => pages.has(r.root) ? { ...r, remote_url: pages.get(r.root) } : r));
        }).catch((e: Error) => notify(e.message, 'error')).finally(() => setReadingRemotes(false));
    };
    const dirPayload = directoryPayload(repos, primary);
    const dirDirty = JSON.stringify(dirPayload) !== JSON.stringify(directoryPayload(projectDirectories(project), primaryPath(project)));
    const dirty = dirDirty || filesDirty;
    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);
    const discard = () => { setRepos(projectDirectories(project)); setPrimary(primaryPath(project)); setFilesOn(savedFiles); };
    const save = () => void patch({
        // The directory list goes only when it changed: the server checks the
        // directories a save names.
        ...(dirDirty ? dirPayload : {}),
        ...(filesDirty ? { config: { project_files: filesOn } } : {}),
    });
    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave onSave={save} onDiscard={discard} />}>
            <Stack spacing={2}>
                <Card title={t('projectSettings.workingDir')} hint={t('projectSettings.reposHelp')}
                    action={repos.some((r) => r.kind === 'git') && (
                        <Tooltip title={t('projectSettings.refreshRemotes')}>
                            <span>
                                <IconButton size="small" onClick={readRemotes} disabled={readingRemotes} aria-label={t('projectSettings.refreshRemotes')}>
                                    {readingRemotes ? <CircularProgress size={16} /> : <Refresh fontSize="small" />}
                                </IconButton>
                            </span>
                        </Tooltip>
                    )}>
                    <RepoField host={machine} value={repos} onChange={setRepos} primary={primary} onPrimaryChange={setPrimary} />
                    <Divider />
                    <SwitchRow label={t('projectSettings.projectFiles')} hint={t('projectSettings.projectFilesHelp')}
                        checked={filesOn} onChange={setFilesOn} />
                </Card>
            </Stack>
        </TabPage>
    );
}

// The minutes of a `delay:<minutes>` auto-answer setting, 5 for plain delay.
const delayMinutes = (v: string) => (v === 'delay' ? 5 : Number(/^delay:(\d+)$/.exec(v)?.[1] ?? NaN));

// One auto-answer setting as a settings select: off, a few waits, right away,
// and (for the thread default) the threads' own default. A custom wait set
// from a message box is kept as a choice so the tab never rewrites it.
function AutoAnswerField({ label, hint, value, onChange, withDefault }: {
    label: string; hint: string; value: string; onChange: (v: string) => void; withDefault?: boolean;
}) {
    const { t } = useTranslation('projects');
    const choices: string[] = [...(withDefault ? [''] : []), ...AUTO_ANSWER_CHOICES];
    if (!choices.includes(value)) choices.splice(choices.length - 1, 0, value);
    const name = (v: string) => {
        if (v === '') return t('projectSettings.automation.threadDefault');
        if (v === 'off' || v === 'now' || v === 'delay') return t(`autoAnswer.${v}`);
        return t('projectSettings.automation.afterMinutes', { minutes: delayMinutes(v) });
    };
    return (
        <Field label={label} hint={hint}>
            <TextField select value={value} onChange={(e) => onChange(e.target.value)} size="small"
                slotProps={{ select: { displayEmpty: true, renderValue: (v) => name(v as string), inputProps: { 'aria-label': label } } }}>
                {choices.map((v) => <MenuItem key={v || 'default'} value={v}>{name(v)}</MenuItem>)}
            </TextField>
        </Field>
    );
}

/** A switch row: what it turns on at the left with its explanation, the switch at the right. */
function SwitchRow({ label, hint, checked, onChange }: { label: string; hint: string; checked: boolean; onChange: (on: boolean) => void }) {
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flex: 1, minWidth: 0 }}>
                <Typography variant="body2" sx={{ fontWeight: fontWeights.medium, color: 'text.primary' }}>{label}</Typography>
                <Hint text={hint} />
            </Box>
            <Switch checked={checked} onChange={(_, on) => onChange(on)} slotProps={{ input: { role: 'switch', 'aria-label': label } }} />
        </Box>
    );
}

// The notification kinds a project can switch, in the order the server lists
// them (db.NotificationKinds). The labels are the workspace's own words for
// what a notification says.
const NOTIFICATION_KINDS = ['coordinator', 'threads', 'needs_you', 'permissions', 'failures'] as const;
type NotificationKind = (typeof NOTIFICATION_KINDS)[number];
type NotificationChannels = { browser: boolean; im: boolean };
type NotificationPrefs = Record<NotificationKind, NotificationChannels>;

/** The project's notification switches as the form edits them. A project that
 * has no config yet (or an older server) has everything on: the behaviour
 * every project had before the setting. */
function notificationsOf(project: Project): NotificationPrefs {
    const saved = project.config?.notifications;
    return Object.fromEntries(NOTIFICATION_KINDS.map((kind) => [kind, {
        browser: saved?.[kind]?.browser !== false,
        im: saved?.[kind]?.im !== false,
    }])) as NotificationPrefs;
}

// Who hears what, where: one row per kind, a switch per channel. The IM column
// is shown only when a chat is bound to this project, because otherwise there
// is nothing to send to. The switches sit in the project's config field
// (.design/notification-settings.md).
function NotificationsCard({ project, value, onChange, reset }: {
    project: Project; value: NotificationPrefs; onChange: (v: NotificationPrefs) => void; reset?: CardReset;
}) {
    const { t } = useTranslation('projects');
    const { im } = useProjectsHost();
    const { bindings } = useChannelBindings(!!im);
    const defaults = useContext(DefaultsMode);
    // The defaults have no chat of their own: they carry the IM switches for the projects that will.
    const bound = defaults || (!!im && !!bindings?.some((b) => b.project_id === project.id));
    const set = (kind: NotificationKind, channel: keyof NotificationChannels, on: boolean) =>
        onChange({ ...value, [kind]: { ...value[kind], [channel]: on } });
    const toggle = (kind: NotificationKind, channel: keyof NotificationChannels) =>
        t('projectSettings.notifications.toggle', {
            kind: t(`projectSettings.notifications.kind.${kind}`),
            channel: t(`projectSettings.notifications.channel.${channel}`),
        });
    return (
        <Card title={t('projectSettings.notifications.title')} hint={t('projectSettings.notifications.help')} reset={reset}>
            <Box role="group" aria-label={t('projectSettings.notifications.title')}
                sx={{ display: 'grid', gridTemplateColumns: { xs: `minmax(0, 1fr)${bound ? ' 56px 56px' : ' 56px'}`, sm: `minmax(0, 1fr)${bound ? ` ${CHANNEL_WIDTH}px ${CHANNEL_WIDTH}px` : ` ${CHANNEL_WIDTH}px`}` }, alignItems: 'center', mb: 1.5 }}>
                <Box />
                <Typography variant="caption" color="text.secondary" align="center" sx={{ pb: 0.5 }}>{t('projectSettings.notifications.channel.browser')}</Typography>
                {bound && <Typography variant="caption" color="text.secondary" align="center" sx={{ pb: 0.5 }}>{t('projectSettings.notifications.channel.im')}</Typography>}
                {NOTIFICATION_KINDS.map((kind) => (
                    <Fragment key={kind}>
                        <Box sx={{ minWidth: 0, py: 1, pr: 1, borderTop: 1, borderColor: 'divider', alignSelf: 'stretch', display: 'flex', alignItems: 'center' }}>
                            <Typography variant="body2" component="div" sx={{ fontWeight: fontWeights.medium, color: 'text.primary' }}>
                                {t(`projectSettings.notifications.kind.${kind}`)}
                                <Box component="span" sx={{ ml: 0.5, display: 'inline-flex', verticalAlign: 'middle' }}><Hint text={t(`projectSettings.notifications.kindHelp.${kind}`)} /></Box>
                            </Typography>
                        </Box>
                        <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', borderTop: 1, borderColor: 'divider', alignSelf: 'stretch' }}>
                            <Switch checked={value[kind].browser} onChange={(_, on) => set(kind, 'browser', on)}
                                slotProps={{ input: { role: 'switch', 'aria-label': toggle(kind, 'browser') } }} />
                        </Box>
                        {bound && (
                            <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', borderTop: 1, borderColor: 'divider', alignSelf: 'stretch' }}>
                                <Switch checked={value[kind].im} onChange={(_, on) => set(kind, 'im', on)}
                                    slotProps={{ input: { role: 'switch', 'aria-label': toggle(kind, 'im') } }} />
                            </Box>
                        )}
                    </Fragment>
                ))}
            </Box>
            <Typography variant="caption" color="text.secondary">
                {bound ? t('projectSettings.notifications.foot') : t('projectSettings.notifications.footNoIM')}
            </Typography>
        </Card>
    );
}

// The Automation tab: what the project does without the user (the Automation
// card) and who hears about what, where (the Notifications card), under one
// save bar. Both belong to the project defaults.
function AutomationTab({ project, patch, onDirtyChange }: {
    project: Project; patch: (p: Patch) => Promise<void>; onDirtyChange: (dirty: boolean) => void;
}) {
    const automation = useAutomation(project);
    // Reset the switches only when the saved values change, not on every list
    // refresh: a new project object with the same config must not wipe an edit
    // in progress.
    const saved = notificationsOf(project);
    const savedKey = JSON.stringify(saved);
    const [value, setValue] = useState<NotificationPrefs>(saved);
    // eslint-disable-next-line react-hooks/exhaustive-deps
    useEffect(() => setValue(notificationsOf(project)), [savedKey]);
    const notificationsDirty = JSON.stringify(value) !== savedKey;
    const dirty = automation.dirty || notificationsDirty;
    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);
    const tabDefaults = useTabDefaults(project, (src) => ({ ...automationOf(src), config: { notifications: notificationsOf(src) } }));
    const automationReset = useCardDefaults(project, automationOf, automation.fill);
    const notificationsReset = useCardDefaults(project, (src) => ({ config: { notifications: notificationsOf(src) } }), (src) => setValue(notificationsOf(src)));
    const save = () => void patch({
        ...(automation.dirty ? automation.body : {}),
        ...(notificationsDirty ? { config: { notifications: value } } : {}),
    });
    const discard = () => { automation.fill(project); setValue(notificationsOf(project)); };
    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave={!automation.expiryInvalid} onSave={save} onDiscard={discard} tabDefaults={tabDefaults} />}>
            <Stack spacing={2}>
                <AutomationCard form={automation} reset={automationReset} />
                <NotificationsCard project={project} value={value} onChange={setValue} reset={notificationsReset} />
            </Stack>
        </TabPage>
    );
}

// What the project does without the user, in one card: who answers
// questions when the user is away, when unanswered cards close, and whether
// threads a thread asks for start on their own. Every switch is off for a new
// project (.design/automation-settings.md in projects/).
function automationOf(src: Project): Patch {
    return {
        coordinator_auto_answer: src.coordinator_auto_answer || '', thread_auto_answer: src.thread_auto_answer || '',
        decision_expiry_hours: src.decision_expiry_hours ?? 0, auto_start_requests: !!src.auto_start_requests, prompt_suggestions: !!src.prompt_suggestions,
    };
}

function useAutomation(project: Project) {
    const formOf = (src: Project) => ({
        coordinator: src.coordinator_auto_answer || 'off',
        thread: src.thread_auto_answer || '',
        expiry: String(src.decision_expiry_hours ?? 0),
        autoStart: !!src.auto_start_requests,
        autoReopen: !!src.auto_reopen,
        suggest: !!src.prompt_suggestions,
    });
    const saved = formOf(project);
    const [coordinator, setCoordinator] = useState(saved.coordinator);
    const [thread, setThread] = useState(saved.thread);
    const [expiry, setExpiry] = useState(saved.expiry);
    const [autoOn, setAutoOn] = useState(saved.autoStart);
    const [autoReopenOn, setAutoReopenOn] = useState(saved.autoReopen);
    const [suggestOn, setSuggestOn] = useState(saved.suggest);
    const fill = (src: Project) => {
        const f = formOf(src);
        setCoordinator(f.coordinator); setThread(f.thread); setExpiry(f.expiry);
        setAutoOn(f.autoStart); setAutoReopenOn(f.autoReopen); setSuggestOn(f.suggest);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
    useEffect(() => fill(project), [project.coordinator_auto_answer, project.thread_auto_answer, project.decision_expiry_hours, project.auto_start_requests, project.auto_reopen, project.prompt_suggestions]);

    // Empty reads as 0: off.
    const expiryValue = expiry.trim() === '' ? 0 : /^\d+$/.test(expiry.trim()) ? Number(expiry) : NaN;
    const expiryInvalid = !(expiryValue >= 0 && expiryValue <= MAX_DECISION_EXPIRY_HOURS);
    const dirty = coordinator !== saved.coordinator || thread !== saved.thread || expiryValue !== Number(saved.expiry) || autoOn !== saved.autoStart || autoReopenOn !== saved.autoReopen || suggestOn !== saved.suggest;
    const body: Patch = {
        coordinator_auto_answer: coordinator === 'off' ? '' : coordinator, thread_auto_answer: thread,
        decision_expiry_hours: expiryValue, auto_start_requests: autoOn, auto_reopen: autoReopenOn, prompt_suggestions: suggestOn,
    };
    return { coordinator, setCoordinator, thread, setThread, expiry, setExpiry, autoOn, setAutoOn, autoReopenOn, setAutoReopenOn, suggestOn, setSuggestOn, expiryInvalid, dirty, body, fill };
}

function AutomationCard({ form, reset }: { form: ReturnType<typeof useAutomation>; reset?: CardReset }) {
    const { t } = useTranslation('projects');
    const { coordinator, setCoordinator, thread, setThread, expiry, setExpiry, autoOn, setAutoOn, autoReopenOn, setAutoReopenOn, suggestOn, setSuggestOn, expiryInvalid } = form;
    return (
        <Card title={t('projectSettings.automation.title')} hint={t('projectSettings.automation.help')} reset={reset}>
            <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: `repeat(2, minmax(0, 1fr)) ${NUMERIC_WIDTH}px` }, gap: 2 }}>
                <AutoAnswerField label={t('projectSettings.automation.coordinatorAnswer')} hint={t('projectSettings.automation.coordinatorAnswerHelp')}
                    value={coordinator} onChange={setCoordinator} />
                <AutoAnswerField label={t('projectSettings.automation.threadAnswer')} hint={t('projectSettings.automation.threadAnswerHelp')}
                    value={thread} onChange={setThread} withDefault />
                <NumericField label={t('projectSettings.decisionExpiry')} hint={t('projectSettings.decisionExpiryHelp')} value={expiry} onChange={setExpiry}
                    inputMode="numeric" error={expiryInvalid}
                    unit={<Typography variant="body2" color="text.secondary" sx={{ flexShrink: 0, ml: 0.5 }}>{t('projectSettings.hoursUnit')}</Typography>}
                    helperText={expiryInvalid ? t('projectSettings.decisionExpiryInvalid', { max: MAX_DECISION_EXPIRY_HOURS }) : undefined} />
            </Box>
            <Divider />
            <SwitchRow label={t('projectSettings.automation.autoStart')} hint={t('projectSettings.automation.autoStartHelp')}
                checked={autoOn} onChange={setAutoOn} />
            <Divider />
            <SwitchRow label={t('projectSettings.automation.autoReopen')} hint={t('projectSettings.automation.autoReopenHelp')}
                checked={autoReopenOn} onChange={setAutoReopenOn} />
            <Divider />
            <SwitchRow label={t('projectSettings.automation.suggestNext')} hint={t('projectSettings.automation.suggestNextHelp')}
                checked={suggestOn} onChange={setSuggestOn} />
        </Card>
    );
}

// Where the composer reads skills from: the project's own folders (always),
// the repository and the user's home (a switch each), with what each place
// holds right now (.design/composer-skills.md).
type SkillSource = { scope: string; kind: string; path: string; enabled: boolean; count: number };

function SkillsTab({ project, patch, onDirtyChange }: {
    project: Project; patch: (p: Patch) => Promise<void>; onDirtyChange: (dirty: boolean) => void;
}) {
    const { t } = useTranslation('projects');
    const saved = { repo: !project.skills_repo_off, home: !project.skills_home_off };
    const [repoOn, setRepoOn] = useState(saved.repo);
    const [homeOn, setHomeOn] = useState(saved.home);
    const fill = (src: Project) => { setRepoOn(!src.skills_repo_off); setHomeOn(!src.skills_home_off); };
    const reset = () => fill(project);
    const skillsBody = (src: Project) => ({ skills_repo_off: !!src.skills_repo_off, skills_home_off: !!src.skills_home_off });
    const tabDefaults = useTabDefaults(project, skillsBody);
    const skillsReset = useCardDefaults(project, skillsBody, fill);
    // eslint-disable-next-line react-hooks/exhaustive-deps
    useEffect(reset, [project.skills_repo_off, project.skills_home_off]);
    const dirty = repoOn !== saved.repo || homeOn !== saved.home;
    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);

    const defaults = useContext(DefaultsMode);
    const [sources, setSources] = useState<SkillSource[] | null>(null);
    const [sourcesFailed, setSourcesFailed] = useState(false);
    useEffect(() => {
        if (defaults) return;
        let alive = true;
        void unwrap(api.GET('/api/v1/projects/{id}/skill-sources', { params: { path: { id: project.id } } }))
            .then((r) => { if (alive) { setSources(r.sources ?? []); setSourcesFailed(false); } })
            .catch(() => { if (alive) { setSources([]); setSourcesFailed(true); } });
        return () => { alive = false; };
        // The list reflects what is saved, so it is read again after a save.
    }, [defaults, project.id, project.skills_repo_off, project.skills_home_off]);

    const save = () => void patch({ skills_repo_off: !repoOn, skills_home_off: !homeOn });
    // A switched-off source reads as off whatever the saved state says, so the
    // list follows the switches before they are saved.
    const effective = (s: SkillSource) => (s.scope === 'repo' ? repoOn : s.scope === 'user' ? homeOn : true);

    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave onSave={save} onDiscard={reset} tabDefaults={tabDefaults} />}>
            <Stack spacing={2}>
            <Card title={t('projectSettings.skills.title')} hint={t('projectSettings.skills.help')} reset={skillsReset}>
                <SwitchRow label={t('projectSettings.skills.repo')} hint={t('projectSettings.skills.repoHelp')} checked={repoOn} onChange={setRepoOn} />
                <SwitchRow label={t('projectSettings.skills.home')} hint={t('projectSettings.skills.homeHelp')} checked={homeOn} onChange={setHomeOn} />
            </Card>
            {!defaults && <Card title={t('projectSettings.skills.sources')}>
                {sources === null && <CircularProgress size={18} aria-label={t('common.loading')} />}
                {sourcesFailed && <Alert severity="error">{t('projectSettings.skills.loadFailed')}</Alert>}
                {!sourcesFailed && sources?.length === 0 && <Typography variant="body2" color="text.secondary">{t('projectSettings.skills.none')}</Typography>}
                {sources?.map((s) => (
                    <Box key={`${s.scope}|${s.path}`} data-testid="skill-source" sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr auto', sm: '64px minmax(0, 1fr) auto' }, alignItems: 'baseline', columnGap: 1, opacity: effective(s) ? 1 : 0.55 }}>
                        <Typography variant="caption" color="text.secondary">{t(`projectSettings.skills.scope.${s.scope}`)}</Typography>
                        <Typography title={s.path} sx={{ ...textRole.monoSmall, gridColumn: { xs: '1 / -1', sm: 'auto' }, gridRow: { xs: 2, sm: 'auto' }, overflowWrap: 'anywhere' }}>{s.path}</Typography>
                        <Typography variant="caption" color="text.secondary">
                            {effective(s) ? t('projectSettings.skills.count', { count: s.count }) : t('projectSettings.skills.off')}
                        </Typography>
                    </Box>
                ))}
            </Card>}
            </Stack>
        </TabPage>
    );
}

// GitHub approval on its own tab: the directories it applies to, the three
// presets and the five write groups. Without a working directory there is
// nothing for threads to push to, so it says that instead of dead toggles.
function GithubTab({ project, patch, onDirtyChange, onOpenDirectories }: {
    project: Project; patch: (p: Patch) => Promise<void>; onDirtyChange: (dirty: boolean) => void; onOpenDirectories: () => void;
}) {
    const { t } = useTranslation('projects');
    const savedGithub = GITHUB_GROUPS.filter((g) => (project.github_auto ?? []).includes(g));
    const [github, setGithub] = useState<string[]>(savedGithub);

    useEffect(() => setGithub(GITHUB_GROUPS.filter((g) => (project.github_auto ?? []).includes(g))), [project.github_auto]);
    const savedNotify = !!project.notify_pr_conflicts;
    const [notify, setNotify] = useState(savedNotify);
    const groupsOf = (src: Project) => GITHUB_GROUPS.filter((g) => (src.github_auto ?? []).includes(g));
    const tabDefaults = useTabDefaults(project, (src) => ({ github_auto: groupsOf(src), notify_pr_conflicts: !!src.notify_pr_conflicts }));
    const autoReset = useCardDefaults(project, (src) => ({ github_auto: groupsOf(src) }), (src) => setGithub(groupsOf(src)));
    const conflictsReset = useCardDefaults(project, (src) => ({ notify_pr_conflicts: !!src.notify_pr_conflicts }), (src) => setNotify(!!src.notify_pr_conflicts));
    useEffect(() => setNotify(!!project.notify_pr_conflicts), [project.notify_pr_conflicts]);

    const dirty = github.join() !== savedGithub.join() || notify !== savedNotify;
    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);

    const defaults = useContext(DefaultsMode);
    const roots = projectDirectories(project).map((r) => r.root);
    // The defaults apply to whatever directories a new project gets.
    const applies = defaults || roots.length > 0;

    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave onSave={() => void patch({ github_auto: github, notify_pr_conflicts: notify })} onDiscard={() => { setGithub(savedGithub); setNotify(savedNotify); }} tabDefaults={tabDefaults} />}>
            <Stack spacing={2}>
                <Card title={t('projectSettings.githubAuto')} hint={t('projectSettings.githubAutoFoot')} reset={autoReset}
                    action={applies ? <Typography variant="caption" color="text.secondary">{t('projectSettings.githubPresetCount', { on: github.length, total: GITHUB_GROUPS.length })}</Typography> : undefined}>
                    {!applies ? (
                        <EmptyState compact title={t('projectSettings.githubNoReposTitle')} description={t('projectSettings.githubNoReposBody')}
                            primaryAction={{ label: t('projectSettings.githubOpenBasic'), onClick: onOpenDirectories }} />
                    ) : (
                        <>
                            {defaults ? <Typography variant="body2" color="text.secondary">{t('projectDefaults.githubAppliesTo')}</Typography> : <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 1 }}>
                                <Typography variant="body2" color="text.secondary">{t('projectSettings.githubAppliesTo')}</Typography>
                                <Typography variant="body2" title={roots.join(', ')}
                                    sx={{ ...mono, color: 'text.primary', minWidth: 0, overflowWrap: 'anywhere' }}>
                                    {roots.join(', ')}
                                </Typography>
                                <Button size="small" onClick={onOpenDirectories}>{t('projectSettings.githubChangeDir')}</Button>
                            </Box>}
                            <Stack direction="row" useFlexGap spacing={1} sx={{ flexWrap: 'wrap' }}>
                                {GITHUB_PRESETS.map((p) => {
                                    const active = sameGroups(github, p.groups);
                                    return <Tag key={p.key} label={t(`projectSettings.githubPresets.${p.key}`)} tone={active ? 'primary' : 'neutral'} look={active ? 'soft' : 'outline'} onClick={() => setGithub(Array.from(p.groups as readonly string[]))} size="lg" />;
                                })}
                            </Stack>
                            <Stack spacing={1.5}>
                                {GITHUB_GROUPS.map((g) => (
                                    <SwitchRow key={g} label={t(`projectSettings.githubGroups.${g}`)} hint={t(`projectSettings.githubGroups.${g}Help`)}
                                        checked={github.includes(g)} onChange={(on) => setGithub(GITHUB_GROUPS.filter((x) => (x === g ? on : github.includes(x))))} />
                                ))}
                            </Stack>
                        </>
                    )}
                </Card>
                {applies && <Card title={t('projectSettings.githubConflicts')} hint={t('projectSettings.githubConflictsFoot')} reset={conflictsReset}>
                    <SwitchRow label={t('projectSettings.githubConflictsNotify')} hint={t('projectSettings.githubConflictsHelp')}
                        checked={notify} onChange={setNotify} />
                </Card>}
            </Stack>
        </TabPage>
    );
}

function Runtime({ project, patch, runtime, runtimeError, onDirtyChange }: {
    project: Project; patch: (p: Patch) => Promise<void>; runtime: ProjectRuntime | null; runtimeError: boolean; onDirtyChange: (dirty: boolean) => void;
}) {
    const { t } = useTranslation('projects');
    const [sandbox, setSandbox] = useState<string>(project.thread_sandbox || 'host');
    const [quota, setQuota] = useState<Quota>(quotaOf(project));
    const selectRef = useRef<HTMLInputElement>(null);

    useEffect(() => setSandbox(project.thread_sandbox || 'host'), [project.thread_sandbox]);
    useEffect(() => setQuota(quotaOf(project)), [project.thread_memory_bytes, project.thread_tasks, project.thread_cpu]);

    const runtimes = runtime?.sandboxes ?? [];
    const current = runtimes.find((s) => s.name === sandbox);
    const quotaNow = quotaValues(quota);
    const quotaInvalid = Object.values(quotaErrors(quota)).some(Boolean);
    const limited = Object.values(quotaNow).some((v) => v > 0);
    const dirty = sandbox !== (project.thread_sandbox || 'host')
        || quotaNow.thread_memory_bytes !== (project.thread_memory_bytes ?? 0)
        || quotaNow.thread_tasks !== (project.thread_tasks ?? 0)
        || quotaNow.thread_cpu !== (project.thread_cpu ?? 0);

    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);

    const fill = (src: Project) => { setSandbox(src.thread_sandbox || 'host'); setQuota(quotaOf(src)); };
    const discard = () => fill(project);
    const sandboxBody = (src: Project) => ({ thread_sandbox: src.thread_sandbox || '' });
    const quotaBody = (src: Project) => ({ thread_memory_bytes: src.thread_memory_bytes ?? 0, thread_tasks: src.thread_tasks ?? 0, thread_cpu: src.thread_cpu ?? 0 });
    const tabDefaults = useTabDefaults(project, (src) => ({ ...sandboxBody(src), ...quotaBody(src) }));
    const sandboxReset = useCardDefaults(project, sandboxBody, (src) => setSandbox(src.thread_sandbox || 'host'));
    const quotaReset = useCardDefaults(project, quotaBody, (src) => setQuota(quotaOf(src)));
    const save = () => void patch({ thread_sandbox: sandbox === 'host' ? '' : sandbox, ...quotaNow });

    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave={!quotaInvalid} onSave={save} onDiscard={discard} tabDefaults={tabDefaults} />}>
            <Stack spacing={2}>
                <Card title={t('projectSettings.sandbox')} hint={t('projectSettings.sandboxHelp')} reset={sandboxReset}>
                    {runtime ? (runtimes.length > 0 ? (
                        <SandboxField value={sandbox} onChange={setSandbox} runtimes={runtimes} inputRef={selectRef} />
                    ) : (
                        <Alert severity="warning">{t('projectSettings.sandboxNone')}</Alert>
                    )) : (
                        <Typography variant="body2" color="text.secondary">{runtimeError ? t('projectSettings.sandboxLoadFailed') : t('projectSettings.sandboxLoading')}</Typography>
                    )}
                    <SandboxAxes current={current} limited={limited} sandbox={sandbox} />
                </Card>
                <Card title={t('projectSettings.quotaTitle')} hint={sandbox !== 'host' ? t('projectSettings.quota.help') : t('projectSettings.quota.hostHelp')} reset={quotaReset}>
                    <QuotaFields value={quota} onChange={setQuota} enabled={sandbox !== 'host'}
                        onEnableSandbox={runtimes.length > 0 ? () => { selectRef.current?.focus(); selectRef.current?.scrollIntoView({ block: 'center' }); } : undefined} />
                </Card>
            </Stack>
        </TabPage>
    );
}

function Memory({ project, patch, refreshKey, onDirtyChange }: { project: Project; patch: (p: Patch) => Promise<void>; refreshKey: number; onDirtyChange: (dirty: boolean) => void }) {
    const { t, i18n } = useTranslation('projects');
    const notify = useNotify();
    const [instructions, setInstructions] = useState(project.instructions);
    const [files, setFiles] = useState<MemoryFile[]>([]);
    const [filesLoaded, setFilesLoaded] = useState(false);
    const [deletingFile, setDeletingFile] = useState<string | null>(null);
    const [dir, setDir] = useState('');
    const [editing, setEditing] = useState<{ name: string; content: string; isNew?: boolean } | null>(null);
    const [tick, setTick] = useState(0);

    useEffect(() => setInstructions(project.instructions), [project.instructions]);
    useEffect(() => {
        unwrap(api.GET('/api/v1/projects/{id}/memory', { params: { path: { id: project.id } } }))
            .then((r) => {
                setFiles(r.files);
                setDir(r.dir);
                setFilesLoaded(true);
            })
            .catch((e: Error) => notify(e.message, 'error'));
    }, [project.id, refreshKey, tick, notify]);

    const dirty = instructions !== project.instructions;
    const over = instructions.length > MAX_INSTRUCTIONS;
    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);

    const open = async (name: string) => {
        try {
            const f = await unwrap(api.GET('/api/v1/projects/{id}/memory/{name}', { params: { path: { id: project.id, name } } }));
            setEditing({ name, content: f.content });
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    return (
        <>
            <TabPage footer={<SaveBar dirty={dirty} canSave={!over} onSave={() => void patch({ instructions })} onDiscard={() => setInstructions(project.instructions)} />}>
                <Stack spacing={2}>
                    <Box>
                        <Typography sx={{ fontWeight: fontWeights.semibold, color: 'text.primary' }}>{t('projectSettings.instructions')}</Typography>
                        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>{t('projectSettings.instructionsHelp')}</Typography>
                        <TextField multiline minRows={8} maxRows={18} fullWidth value={instructions} onChange={(e) => setInstructions(e.target.value)}
                            placeholder={t('projectSettings.instructionsPlaceholder')} error={over}
                            helperText={`${instructions.length.toLocaleString()} / ${MAX_INSTRUCTIONS.toLocaleString()}`}
                            slotProps={{ htmlInput: { 'aria-label': t('projectSettings.instructions'), style: { fontSize: fontSizes.base, lineHeight: 1.6 } } }} />
                    </Box>
                    <Divider />
                    <Box>
                        <Box sx={{ display: 'flex', alignItems: 'center' }}>
                            <Typography sx={{ fontWeight: fontWeights.semibold, color: 'text.primary', flex: 1 }}>{t('projectSettings.memory')}</Typography>
                            <Button size="small" startIcon={<Add />} onClick={() => setEditing({ name: '', content: '', isNew: true })}>{t('projectSettings.newMemory')}</Button>
                        </Box>
                        <Typography variant="body2" color="text.secondary">{t('projectSettings.memoryHelp')}</Typography>
                        {dir && <Typography variant="caption" sx={{ ...mono, color: 'text.disabled', display: 'block', mt: 0.5, wordBreak: 'break-all' }}>{dir}</Typography>}
                        <Box sx={{ mt: 1 }}>
                            {filesLoaded && files.length === 0 && (
                                <EmptyState compact title={t('projectSettings.memoryEmptyTitle')} description={t('projectSettings.memoryEmptyBody')} />
                            )}
                            {files.map((f) => (
                                <Box key={f.name} role="button" tabIndex={0} onClick={() => void open(f.name)}
                                    onKeyDown={(e) => { if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); void open(f.name); } }}
                                    sx={{ display: 'flex', alignItems: 'center', gap: 1, py: 0.75, px: 1, borderRadius: radius.card, cursor: 'pointer', '&:hover, &:focus-visible': { bgcolor: 'action.hover' } }}>
                                    <Description sx={{ fontSize: iconSize.md, color: 'text.secondary' }} />
                                    <Typography sx={{ ...mono, fontSize: fontSizes.base, flex: 1, overflowWrap: 'anywhere', color: 'text.primary' }}>{f.name}</Typography>
                                    <Typography variant="caption" color="text.secondary">{formatBytes(f.size)} · {timeAgo(f.updated_at, i18n.language)}</Typography>
                                    {f.name !== 'MEMORY.md' && (
                                        <IconButton size="small" aria-label={t('common.delete')} onClick={(e) => {
                                            e.stopPropagation();
                                            setDeletingFile(f.name);
                                        }}><Delete fontSize="small" /></IconButton>
                                    )}
                                </Box>
                            ))}
                        </Box>
                    </Box>
                </Stack>
            </TabPage>
            <ConfirmDialog
                open={deletingFile !== null}
                title={t('projectSettings.memoryDeleteTitle')}
                description={t('projectSettings.memoryDeleteBody', { name: deletingFile ?? '' })}
                confirmLabel={t('common.delete')}
                cancelLabel={t('common.cancel')}
                confirmColor="error"
                onClose={() => setDeletingFile(null)}
                onConfirm={() => {
                    const name = deletingFile;
                    setDeletingFile(null);
                    if (!name) return;
                    unwrap(api.DELETE('/api/v1/projects/{id}/memory/{name}', { params: { path: { id: project.id, name } } }))
                        .then(() => setTick((x) => x + 1))
                        .catch((err: Error) => notify(err.message, 'error'));
                }}
            />
            <TextEditDialog
                open={!!editing}
                title={editing?.isNew ? t('projectSettings.newMemory') : editing?.name ?? ''}
                nameField={editing?.isNew ? { label: t('projectSettings.memoryFileName'), initial: '' } : undefined}
                initialText={editing?.content ?? ''}
                onClose={() => setEditing(null)}
                onSubmit={async ({ text, name }) => {
                    const fileName = editing?.isNew ? (name.endsWith('.md') ? name : `${name}.md`) : editing!.name;
                    try {
                        await unwrap(api.PUT('/api/v1/projects/{id}/memory/{name}', { params: { path: { id: project.id, name: fileName } }, body: { content: text } }));
                        setTick((x) => x + 1);
                    } catch (e) {
                        notify((e as Error).message, 'error');
                        throw e;
                    }
                }}
            />
        </>
    );
}

// The times on a schedule are shown in the entry's own zone, the way the cron
// is read. A missing or invalid zone falls back to the browser's formatting.
function scheduleTime(iso: string | undefined, timezone: string, locale: string): string {
    if (!iso) return '';
    try {
        return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short', timeZone: timezone || undefined }).format(new Date(iso));
    } catch {
        return new Date(iso).toLocaleString();
    }
}

const SCHEDULES_SAFETY_MS = 5 * 60_000;

// Scheduled prompts, applied as they are edited: no Save bar. Each row shows
// its expression, message, next run and last result; the tab reads the list
// again when the stream says a schedule of the project changed or ran, so a
// fire that happened while it was open shows up.
function SchedulesTab({ project, onDirtyChange }: { project: Project; onDirtyChange: (dirty: boolean) => void }) {
    const { t, i18n } = useTranslation('projects');
    const notify = useNotify();
    const [items, setItems] = useState<Schedule[]>([]);
    const [loaded, setLoaded] = useState(false);
    const [loadFailed, setLoadFailed] = useState(false);
    const [editing, setEditing] = useState<Schedule | null | undefined>(undefined);
    const [deleting, setDeleting] = useState<Schedule | null>(null);
    const [busyId, setBusyId] = useState('');
    const [runningId, setRunningId] = useState('');
    // A poll that started before a write must not overwrite its result.
    const loadSeq = useRef(0);
    const mutating = useRef(false);

    useEffect(() => onDirtyChange(false), [onDirtyChange]);

    const load = useCallback((background = false) => {
        const seq = ++loadSeq.current;
        unwrap(api.GET('/api/v1/projects/{id}/schedules', {
            params: { path: { id: project.id } },
            headers: background ? backgroundHeaders(project.id) : undefined,
        }))
            .then((res) => {
                if (seq !== loadSeq.current) return;
                setItems(res.schedules);
                setLoaded(true);
                setLoadFailed(false);
            })
            .catch(() => {
                if (seq !== loadSeq.current) return;
                setLoaded(true);
                setLoadFailed(true);
            });
    }, [project.id]);

    // Only while the tab is visible and no edit is in flight.
    const refresh = useCallback(() => {
        if (document.visibilityState === 'hidden' || mutating.current) return;
        load(true);
    }, [load]);

    useEffect(() => {
        if (!document.hidden) load();
        // The page's shared all-projects stream (the sidebar's); a reconnect
        // may have dropped an event, so it reads again then too. The slow
        // poll only catches what the stream may have dropped.
        const leave = subscribeProjectList(() => undefined, (ev) => {
            if (ev.type === 'schedules' && ev.project_id === project.id) refresh();
        }, refresh);
        const timer = window.setInterval(refresh, SCHEDULES_SAFETY_MS);
        const onVisible = () => {
            if (document.visibilityState === 'visible' && !mutating.current) load();
        };
        document.addEventListener('visibilitychange', onVisible);
        return () => {
            leave();
            window.clearInterval(timer);
            document.removeEventListener('visibilitychange', onVisible);
        };
    }, [load, refresh, project.id]);

    const beginMutation = () => {
        mutating.current = true;
        loadSeq.current++; // drop reads already in flight
    };

    const toggle = async (sc: Schedule) => {
        beginMutation();
        setBusyId(sc.id);
        try {
            const saved = await unwrap(api.PATCH('/api/v1/projects/{id}/schedules/{scheduleId}', {
                params: { path: { id: project.id, scheduleId: sc.id } }, body: { enabled: !sc.enabled, version: sc.version },
            }));
            setItems((list) => list.map((x) => (x.id === saved.id ? saved : x)));
        } catch (e) {
            notify((e as Error).message, 'error');
            load(); // a stale version reloads instead of leaving a lying switch
        } finally {
            mutating.current = false;
            setBusyId('');
        }
    };

    // Runs the entry once now, as its schedule would: same prompt, recorded
    // as its last run; the next run and the switch stay as they are.
    const runNow = async (sc: Schedule) => {
        beginMutation();
        setRunningId(sc.id);
        try {
            const ran = await unwrap(api.POST('/api/v1/projects/{id}/schedules/{scheduleId}/run', {
                params: { path: { id: project.id, scheduleId: sc.id } },
            }));
            setItems((list) => list.map((x) => (x.id === ran.id ? ran : x)));
            if (ran.last_status === 'ok') notify(t('projectSettings.scheduleRunSent'), 'success');
            else notify(t('projectSettings.scheduleRunNotSent', { reason: ran.last_error || ran.last_status }), ran.last_status === 'failed' ? 'error' : 'warning');
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            mutating.current = false;
            setRunningId('');
        }
    };

    const remove = async () => {
        if (!deleting) return;
        beginMutation();
        try {
            await unwrap(api.DELETE('/api/v1/projects/{id}/schedules/{scheduleId}', { params: { path: { id: project.id, scheduleId: deleting.id } } }));
            setItems((list) => list.filter((x) => x.id !== deleting.id));
            notify(t('projectSettings.scheduleDeleted'), 'success');
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            mutating.current = false;
            setDeleting(null);
        }
    };

    const onSaved = (saved: Schedule) => {
        setItems((list) => {
            const i = list.findIndex((x) => x.id === saved.id);
            if (i < 0) return [...list, saved];
            return list.map((x) => (x.id === saved.id ? saved : x));
        });
    };

    const lastLine = (sc: Schedule) => {
        if (!sc.last_run_at) return t('projectSettings.scheduleNeverRun');
        const status = t(`projectSettings.scheduleStatus.${sc.last_status || 'ok'}`, { defaultValue: sc.last_status || '' });
        let line = t('projectSettings.scheduleLastRun', { when: scheduleTime(sc.last_run_at, sc.timezone, i18n.language), status });
        if (sc.last_skipped > 0) line += ` · ${t('projectSettings.scheduleSkipped', { count: sc.last_skipped })}`;
        if (sc.last_status === 'failed' && sc.last_error) line += ` — ${sc.last_error}`;
        return line;
    };

    if (!loaded) {
        return (
            <Box sx={{ display: 'grid', placeItems: 'center', py: 6, flex: 1 }}>
                <CircularProgress size={24} aria-label={t('projectSettings.scheduleLoading')} />
            </Box>
        );
    }

    return (
        <>
            <TabPage footer={<Box sx={{ py: 1.5, borderTop: 1, borderColor: 'divider', bgcolor: 'background.paper', flexShrink: 0 }}><Typography variant="caption" color="text.secondary">{t('projectSettings.scheduleFoot')}</Typography></Box>}>
                <Stack spacing={2}>
                    <Card title={t('projectSettings.scheduleTitle')} hint={t('projectSettings.scheduleHelp')}
                        action={(loadFailed || items.length > 0) && <Button size="small" variant="outlined" startIcon={<Add />} onClick={() => setEditing(null)}>{t('projectSettings.scheduleAdd')}</Button>}>
                        {loadFailed ? (
                            <Alert severity="error">{t('projectSettings.scheduleLoadFailed')}</Alert>
                        ) : items.length === 0 ? (
                            <EmptyState compact title={t('projectSettings.scheduleEmptyTitle')} description={t('projectSettings.scheduleEmptyBody')}
                                primaryAction={{ label: t('projectSettings.scheduleAdd'), onClick: () => setEditing(null) }} />
                        ) : (
                            <Box component="ul" sx={{ listStyle: 'none', m: 0, p: 0, '& > li + li': { borderTop: 1, borderColor: 'divider' } }}>
                                {items.map((sc) => (
                                    <Box component="li" key={sc.id} sx={{ display: 'flex', flexDirection: { xs: 'column', sm: 'row' }, alignItems: { sm: 'flex-start' }, gap: 1.5, py: 1.5, overflowWrap: 'anywhere' }}>
                                        <Box sx={{ flex: 1, minWidth: 0 }}>
                                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                                                <Box component="code" sx={{ ...mono, fontSize: fontSizes.base, bgcolor: 'action.hover', px: 0.75, py: 0.25, borderRadius: radius.row }}>{sc.cron}</Box>
                                                <Typography variant="caption" color="text.secondary">{sc.timezone}</Typography>
                                                {!sc.enabled && <Tag label={t('projectSettings.schedulePaused')} size="lg" />}
                                            </Box>
                                            <Typography variant="body2" title={sc.prompt}
                                                sx={{ color: 'text.primary', mt: 0.5, overflow: 'hidden', display: '-webkit-box', WebkitLineClamp: 2, WebkitBoxOrient: 'vertical' }}>
                                                {sc.prompt}
                                            </Typography>
                                            {sc.enabled && sc.next_run_at && (
                                                <Typography variant="caption" sx={{ display: 'block', mt: 0.75, color: 'text.secondary' }}>
                                                    {t('projectSettings.scheduleNext', { when: scheduleTime(sc.next_run_at, sc.timezone, i18n.language) })}
                                                </Typography>
                                            )}
                                            <Typography variant="caption" sx={{ display: 'block', mt: 0.25, color: sc.last_status === 'failed' ? 'error.main' : 'text.disabled' }}>
                                                {lastLine(sc)}
                                            </Typography>
                                        </Box>
                                        <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', flexShrink: 0, alignSelf: { xs: 'flex-end', sm: 'auto' } }}>
                                            <Switch checked={sc.enabled} disabled={busyId === sc.id} onChange={() => void toggle(sc)}
                                                slotProps={{ input: { 'aria-label': t('projectSettings.scheduleEnabledFor', { cron: sc.cron }) } }} />
                                            <Tooltip title={t('projectSettings.scheduleRunNow')}>
                                                <span>
                                                    <IconButton size="small" aria-label={t('projectSettings.scheduleRunNow')} disabled={runningId !== ''} onClick={() => void runNow(sc)}>
                                                        {runningId === sc.id ? <CircularProgress size={16} aria-label={t('projectSettings.scheduleRunning')} /> : <PlayArrow fontSize="small" />}
                                                    </IconButton>
                                                </span>
                                            </Tooltip>
                                            <IconButton size="small" aria-label={t('projectSettings.scheduleEdit')} onClick={() => setEditing(sc)}><Pencil fontSize="small" /></IconButton>
                                            <IconButton size="small" aria-label={t('projectSettings.scheduleDelete')} onClick={() => setDeleting(sc)}><Delete fontSize="small" /></IconButton>
                                        </Stack>
                                    </Box>
                                ))}
                            </Box>
                        )}
                    </Card>
                </Stack>
            </TabPage>
            <ScheduleEditDialog projectId={project.id} schedule={editing ?? undefined} open={editing !== undefined}
                onClose={() => setEditing(undefined)} onSaved={onSaved} />
            <ConfirmDialog
                open={deleting !== null}
                title={t('projectSettings.scheduleDeleteTitle')}
                description={t('projectSettings.scheduleDeleteBody', { cron: deleting?.cron ?? '' })}
                confirmLabel={t('projectSettings.scheduleDelete')}
                cancelLabel={t('common.cancel')}
                confirmColor="error"
                onClose={() => setDeleting(null)}
                onConfirm={() => void remove()}
            />
        </>
    );
}

type StyleForm = { style: string; text: string; scope: string };
const sameStyle = (a: StyleForm, b: StyleForm) => a.style === b.style && a.text === b.text && a.scope === b.scope;

// The output style: how the project's agents write, above all the last
// message of each turn. Off (their own way), a preset whose text is shown as
// it is sent, or the project's own text; "Customize" starts that from the
// preset in view. The custom text is kept while a preset is picked
// (projects/.design/output-style.md).
/** A titled part of a card: its title and hint, an action on the right, then its content. */
function CardSection({ title, hint, action, children }: { title: string; hint?: string; action?: ReactNode; children: ReactNode }) {
    return (
        <Stack spacing={2} role="group" aria-label={title}>
            <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 1, minHeight: 32 }}>
                <Typography variant="subtitle2" sx={{ fontWeight: fontWeights.semibold, color: 'text.primary', flex: '1 1 auto', minWidth: 0 }}>{title}</Typography>
                {hint && <Hint text={hint} />}
                {action}
            </Box>
            {children}
        </Stack>
    );
}

function OutputStyleSection({ data, form, onChange }: { data: OutputStyle; form: StyleForm; onChange: (f: StyleForm) => void }) {
    const { t } = useTranslation('projects');
    const preset = data.presets.find((p) => p.id === form.style);
    const off = form.style === '';
    const custom = form.style === 'custom';
    const over = form.text.length > data.max_length;
    const styleName = (id: string) => (id === '' ? t('projectSettings.outputStyle.off') : t(`projectSettings.outputStyle.preset.${id}`));
    const scopeName = (v: string) => t(v === 'threads' ? 'projectSettings.outputStyle.scopeThreads' : v === 'coordinator' ? 'projectSettings.outputStyle.scopeCoordinator' : 'projectSettings.outputStyle.scopeBoth');
    const textStyle = { ...mono, fontSize: fontSizes.md, lineHeight: 1.6 };
    return (
        <CardSection title={t('projectSettings.outputStyle.title')} hint={t('projectSettings.outputStyle.help')}
            action={preset && (
                <Button size="small" startIcon={<Pencil />} onClick={() => onChange({ ...form, style: 'custom', text: preset.text })}>
                    {t('projectSettings.outputStyle.customize')}
                </Button>
            )}>
            <FormGrid>
                <Field label={t('projectSettings.outputStyle.style')}>
                    <TextField select size="small" value={form.style} onChange={(e) => onChange({ ...form, style: e.target.value })}
                        slotProps={{ select: { displayEmpty: true, renderValue: (v) => styleName(v as string), inputProps: { 'aria-label': t('projectSettings.outputStyle.style') } } }}>
                        {['', ...data.presets.map((p) => p.id), 'custom'].map((id) => <MenuItem key={id || 'off'} value={id}>{styleName(id)}</MenuItem>)}
                    </TextField>
                </Field>
                <Field label={t('projectSettings.outputStyle.scope')} hint={t('projectSettings.outputStyle.scopeHelp')}>
                    <TextField select size="small" value={form.scope} disabled={off} onChange={(e) => onChange({ ...form, scope: e.target.value })}
                        slotProps={{ select: { displayEmpty: true, renderValue: (v) => scopeName(v as string), inputProps: { 'aria-label': t('projectSettings.outputStyle.scope') } } }}>
                        {['', 'threads', 'coordinator'].map((v) => <MenuItem key={v || 'both'} value={v}>{scopeName(v)}</MenuItem>)}
                    </TextField>
                </Field>
            </FormGrid>
            {off && <Typography variant="body2" color="text.secondary">{t('projectSettings.outputStyle.offHint')}</Typography>}
            {preset && (
                <Box aria-label={t('projectSettings.outputStyle.presetText')} role="note"
                    sx={{ ...textStyle, whiteSpace: 'pre-wrap', color: 'text.secondary', bgcolor: 'action.hover', borderRadius: radius.card, px: 1.5, py: 1 }}>
                    {preset.text}
                </Box>
            )}
            {custom && (
                <TextField multiline minRows={6} maxRows={12} fullWidth value={form.text} onChange={(e) => onChange({ ...form, text: e.target.value })}
                    placeholder={t('projectSettings.outputStyle.placeholder')} error={over}
                    helperText={`${over ? t('projectSettings.promptTooLong') + ' · ' : ''}${form.text.length.toLocaleString()} / ${data.max_length.toLocaleString()}`}
                    slotProps={{ htmlInput: { 'aria-label': t('projectSettings.outputStyle.text'), spellCheck: false, style: textStyle } }} />
            )}
        </CardSection>
    );
}

// The Prompt tab: how the agents write (output style) and the coordinator's
// system prompt, saved together. The prompt editor starts from what the
// coordinator runs with, the built-in prompt until the project sets its own;
// saving the built-in text (or nothing) goes back to following the built-in
// one, so later updates to it still reach the project.
function PromptTab({ projectId, onDirtyChange }: { projectId: string; onDirtyChange: (dirty: boolean) => void }) {
    const { t } = useTranslation('projects');
    // In the project defaults it is the prompt new projects start with.
    const inDefaults = useContext(DefaultsMode);
    const notify = useNotify();
    const [data, setData] = useState<CoordinatorPrompt | null>(null);
    const [style, setStyle] = useState<OutputStyle | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [text, setText] = useState('');
    const [styleForm, setStyleForm] = useState<StyleForm>({ style: '', text: '', scope: '' });
    const [saving, setSaving] = useState(false);

    useEffect(() => {
        const path = { params: { path: { id: projectId } } };
        const prompt = unwrap(inDefaults ? api.GET('/api/v1/projects/defaults/coordinator-prompt') : api.GET('/api/v1/projects/{id}/coordinator-prompt', path));
        Promise.all([prompt, unwrap(inDefaults ? api.GET('/api/v1/projects/defaults/output-style') : api.GET('/api/v1/projects/{id}/output-style', path))])
            .then(([p, s]) => { setData(p); setText(p.prompt); setStyle(s); setStyleForm({ style: s.style, text: s.text, scope: s.scope }); })
            .catch((e: Error) => setError(e.message));
    }, [projectId, inDefaults]);

    const promptDirty = data !== null && text !== data.prompt;
    const styleDirty = style !== null && !sameStyle(styleForm, style);
    const dirty = promptDirty || styleDirty;
    useEffect(() => { onDirtyChange(dirty); }, [dirty, onDirtyChange]);
    const followsDefault = data !== null && (text.trim() === '' || text.trim() === data.default.trim());
    const max = data?.max_length ?? 0;
    const over = data !== null && text.length > max;
    const styleInvalid = style !== null && (styleForm.text.length > style.max_length || (styleForm.style === 'custom' && styleForm.text.trim() === ''));

    const save = async () => {
        if (!data || !style) return;
        setSaving(true);
        const path = { params: { path: { id: projectId } } };
        try {
            if (styleDirty) {
                const s = await unwrap(inDefaults ? api.PUT('/api/v1/projects/defaults/output-style', { body: styleForm }) : api.PUT('/api/v1/projects/{id}/output-style', { ...path, body: styleForm }));
                setStyle(s);
                setStyleForm({ style: s.style, text: s.text, scope: s.scope });
            }
            if (promptDirty) {
                const body = { prompt: followsDefault ? '' : text };
                const r = await unwrap(inDefaults ? api.PUT('/api/v1/projects/defaults/coordinator-prompt', { body }) : api.PUT('/api/v1/projects/{id}/coordinator-prompt', { ...path, body }));
                setData(r);
                setText(r.prompt);
            }
            notify(t('settings.saved'), 'success');
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setSaving(false);
        }
    };
    const discard = () => {
        if (data) setText(data.prompt);
        if (style) setStyleForm({ style: style.style, text: style.text, scope: style.scope });
    };

    return (
        <TabPage footer={<SaveBar dirty={dirty} canSave={!over && !styleInvalid && !saving} onSave={() => void save()} onDiscard={discard} />}>
            {error && <Alert severity="error">{error}</Alert>}
            {(!data || !style) && !error && <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}><CircularProgress size={24} /></Box>}
            {data && style && (
                <Card title={t('projectSettings.tabPrompt')}>
                    <OutputStyleSection data={style} form={styleForm} onChange={setStyleForm} />
                    <Divider />
                    <CardSection title={t('projectSettings.coordinatorPrompt')} hint={t('projectSettings.coordinatorPromptHelp')}
                        action={<>
                            <Tag look="outline" tone={followsDefault ? 'neutral' : 'primary'} label={followsDefault ? t('projectSettings.promptDefault') : t('projectSettings.promptCustom')} size="lg" />
                            <Button size="small" startIcon={<Refresh />} disabled={followsDefault} onClick={() => setText(data.default)}>
                                {t('projectSettings.restoreDefault')}
                            </Button>
                        </>}>
                        <Typography variant="body2" color="text.secondary">{t(inDefaults ? 'projectSettings.coordinatorPromptIntroDefaults' : 'projectSettings.coordinatorPromptIntro')}</Typography>
                        <TextField multiline minRows={18} maxRows={18} fullWidth value={text} onChange={(e) => setText(e.target.value)}
                            error={over}
                            helperText={`${over ? t('projectSettings.promptTooLong') + ' · ' : ''}${text.length.toLocaleString()} / ${max.toLocaleString()} · ${t('common.tokensApprox', { value: formatTokens(estimateTokens(text)) })}`}
                            slotProps={{ htmlInput: { 'aria-label': t('projectSettings.coordinatorPrompt'), spellCheck: false, style: { ...mono, fontSize: fontSizes.md, lineHeight: 1.6 } } }} />
                    </CardSection>
                </Card>
            )}
        </TabPage>
    );
}

function UsageTab({ projectId, onDirtyChange }: { projectId: string; onDirtyChange: (dirty: boolean) => void }) {
    const { t } = useTranslation('projects');
    const [usage, setUsage] = useState<Usage | null>(null);
    const [failed, setFailed] = useState(false);
    useEffect(() => onDirtyChange(false), [onDirtyChange]);
    useEffect(() => {
        setFailed(false);
        unwrap(api.GET('/api/v1/projects/{id}/usage', { params: { path: { id: projectId } } })).then(setUsage).catch(() => setFailed(true));
    }, [projectId]);
    if (failed) return <Box sx={{ flex: 1, pt: 2 }}><Alert severity="error">{t('projectSettings.usage.loadFailed')}</Alert></Box>;
    if (!usage) {
        return (
            <Box sx={{ display: 'grid', placeItems: 'center', py: 6, flex: 1 }}>
                <CircularProgress size={24} aria-label={t('projectSettings.usage.loading')} />
            </Box>
        );
    }
    const { models, threads, totals } = usageEntries(usage);
    if (models.length === 0 && threads.length === 0) {
        return <Box sx={{ flex: 1, overflowY: 'auto' }}><EmptyState compact title={t('projectSettings.usage.emptyTitle')} description={t('projectSettings.usage.emptyBody')} /></Box>;
    }
    // Compact strings carry the tile and cells; the exact figures ride on
    // title attributes for the hover.
    const exact = (n: number) => ({ value: formatTokens(n), title: String(n) });
    return (
        <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', pr: 0.5, pt: 1, pb: 2 }}>
            <Stack spacing={2}>
                <Typography variant="body2" color="text.secondary">{t('projectSettings.usage.help')}</Typography>
                <UsageStatStrip stats={[
                    { label: t('projectSettings.usage.totalTokens'), ...exact(totals.total) },
                    { label: t('projectSettings.usage.input'), ...exact(totals.input) },
                    { label: t('projectSettings.usage.output'), ...exact(totals.output) },
                    { label: t('projectSettings.usage.threads'), value: String(totals.threads) },
                ]} />
                <UsageCard title={t('projectSettings.usage.models')} count={models.length} maxHeight={280}>
                    <TableHead>
                        <TableRow>
                            <UsageHeadCell label={t('projectSettings.usage.model')} />
                            <UsageHeadCell label={t('projectSettings.usage.threads')} numeric />
                            <UsageHeadCell label={t('projectSettings.usage.share')} numeric />
                            <UsageHeadCell label={t('projectSettings.usage.in')} numeric />
                            <UsageHeadCell label={t('projectSettings.usage.out')} numeric />
                        </TableRow>
                    </TableHead>
                    <UsageRows rows={models} countTitle={t('projectSettings.usage.threads')} formatTokens={formatTokens} />
                </UsageCard>
                <UsageCard title={t('projectSettings.usage.threads')} count={threads.length} maxHeight={320}>
                    <TableHead>
                        <TableRow>
                            <UsageHeadCell label={t('projectSettings.usage.thread')} />
                            <UsageHeadCell label={t('projectSettings.usage.turns')} numeric />
                            <UsageHeadCell label={t('projectSettings.usage.share')} numeric />
                            <UsageHeadCell label={t('projectSettings.usage.in')} numeric />
                            <UsageHeadCell label={t('projectSettings.usage.out')} numeric />
                        </TableRow>
                    </TableHead>
                    <UsageRows rows={threads} countTitle={t('projectSettings.usage.turns')} formatTokens={formatTokens} />
                </UsageCard>
            </Stack>
        </Box>
    );
}

/** The files the project's threads and coordinator sent: read-only, so no
 * save bar. "Show in conversation" leaves the settings for the message. */
function FilesTab({ projectId, onDirtyChange, onJump }: { projectId: string; onDirtyChange: (dirty: boolean) => void; onJump?: (file: PublishedFile) => void }) {
    useEffect(() => onDirtyChange(false), [onDirtyChange]);
    return (
        <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', pr: 0.5, pt: 1, pb: 2 }}>
            <ProjectFilesPanel projectId={projectId} onJump={onJump} />
        </Box>
    );
}

/** The page list of the settings: the groups of SETTINGS_TABS, in a side
 * column on a wide screen (a vertical tab list) and as the drill-down list on
 * a narrow one. A project's defaults show only the pages that carry over. */
function SettingsNav({ tab, onPick, defaults, list }: { tab: SettingsTab; onPick: (t: SettingsTab) => void; defaults: boolean; list: boolean }) {
    const { t } = useTranslation('projects');
    const groups = SETTINGS_GROUPS.map((g) => ({ g, items: SETTINGS_TABS.filter((x) => x.group === g && (!defaults || x.defaults)) })).filter((x) => x.items.length > 0);
    // A vertical tab list moves between its tabs with the arrow keys; Enter or
    // Space opens the one that has focus.
    const onKeyDown = (e: React.KeyboardEvent<HTMLElement>) => {
        if (list || !['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return;
        const tabs = Array.from(e.currentTarget.querySelectorAll<HTMLElement>('[role="tab"]'));
        const at = tabs.indexOf(document.activeElement as HTMLElement);
        const next = e.key === 'Home' ? 0 : e.key === 'End' ? tabs.length - 1 : (at + (e.key === 'ArrowDown' ? 1 : -1) + tabs.length) % tabs.length;
        e.preventDefault();
        tabs[next]?.focus();
    };
    return (
        <Box component="nav" aria-label={t('projectSettings.title')} onKeyDown={onKeyDown}
            role={list ? undefined : 'tablist'} aria-orientation={list ? undefined : 'vertical'}>
            {groups.map(({ g, items }) => (
                <Box key={g} role={list ? undefined : 'presentation'} sx={{ '& + &': { mt: list ? 1 : 1.5 } }}>
                    <Typography variant="caption" color="text.secondary" component="div" sx={{ px: list ? 0 : 1.5, pt: 0.5, pb: 0.5 }}>{t(`projectSettings.groups.${g}`)}</Typography>
                    {items.map(({ id, label }) => {
                        const selected = !list && id === tab;
                        return (
                            <Box key={id} component="button" type="button" role={list ? undefined : 'tab'} aria-selected={list ? undefined : selected} tabIndex={list || selected ? 0 : -1}
                                onClick={() => onPick(id)}
                                sx={{
                                    display: 'flex', alignItems: 'center', justifyContent: 'space-between', width: '100%', textAlign: 'left', cursor: 'pointer',
                                    font: 'inherit', fontSize: fontSizes.base, color: 'text.primary', border: 0, borderRadius: radius.row,
                                    px: list ? 0 : 1.5, py: list ? 1.5 : 0.75, bgcolor: selected ? 'action.selected' : 'transparent', fontWeight: selected ? 600 : 400,
                                    ...(list ? { borderRadius: 0, borderBottom: 1, borderColor: 'divider' } : {}),
                                    '&:hover': { bgcolor: selected ? 'action.selected' : 'action.hover' },
                                    '&:focus-visible': { outline: 2, outlineStyle: 'solid', outlineColor: 'primary.main', outlineOffset: -2 },
                                }}>
                                {t(`projectSettings.${label}`)}
                                {list && <ChevronRight fontSize="small" sx={{ color: 'text.disabled' }} />}
                            </Box>
                        );
                    })}
                </Box>
            ))}
        </Box>
    );
}

interface Props {
    project: Project;
    open: boolean;
    tab: SettingsTab;
    onTab: (t: SettingsTab) => void;
    onClose: () => void;
    onChanged: (p: Project) => void;
    memoryKey: number;
    /** Edit the project defaults instead of one project: `project` is the
     * defaults (GET /projects/defaults), saves go there, and only the tabs
     * of settings that carry over are shown. */
    defaults?: boolean;
    /** Shows the message that carried a sent file (the Files page); the
     * settings close first. Without it the Files page offers no jump. */
    onShowFile?: (file: PublishedFile) => void;
}

export function ProjectSettingsDialog({ project, open, tab: requestedTab, onTab, onClose, onChanged, memoryKey, defaults = false, onShowFile }: Props) {
    const tab = requestedTab === 'notifications' ? 'automation' : requestedTab;
    // The machine the project is on: its runtime and defaults are that machine's (D14).
    const machineScope = useMachine();
    const machine = machineScope ?? (defaults ? undefined : hostOf(project.id));
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const { onProjectsChanged, paths: routes } = useProjectsHost();
    const [forking, setForking] = useState(false);
    const [deleting, setDeleting] = useState(false);
    const navigate = useNavigate();
    const [runtime, setRuntime] = useState<ProjectRuntime | null>(null);
    const [runtimeError, setRuntimeError] = useState(false);
    const [pending, setPending] = useState<SettingsTab | 'close' | 'list' | null>(null);
    // A narrow screen shows one thing at a time: the list of pages, or a page.
    // The gear opens on Basic, which is the list there; a link to any other
    // page opens that page.
    const narrow = useMediaQuery(useTheme().breakpoints.down('md'));
    const [view, setView] = useState<'list' | 'page'>(requestedTab === 'basic' ? 'list' : 'page');
    useEffect(() => { if (open) setView(requestedTab === 'basic' ? 'list' : 'page'); }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
    const tabSeen = useRef(requestedTab);
    useEffect(() => {
        if (tabSeen.current === requestedTab) return;
        tabSeen.current = requestedTab;
        setView('page');
    }, [requestedTab]);
    const dirtyRef = useRef(false);
    const onDirtyChange = useCallback((dirty: boolean) => { dirtyRef.current = dirty; }, []);

    useEffect(() => {
        if (!open) return;
        setRuntimeError(false);
        unwrap(api.GET('/api/v1/projects/runtime', onHost(machine))).then(setRuntime).catch(() => setRuntimeError(true));
    }, [open, machine]);

    const [restoring, setRestoring] = useState(false);
    // A project's settings read the project defaults, so each tab can say how
    // it stands against them and offer reset / save as defaults.
    const [projectDefaults, setProjectDefaults] = useState<Project | null>(null);
    const [savingAs, setSavingAs] = useState<Patch | null>(null);
    useEffect(() => {
        if (!open || defaults) return;
        let alive = true;
        unwrap(api.GET('/api/v1/projects/defaults', onHost(machine))).then((r) => { if (alive) setProjectDefaults(r.defaults); }).catch(() => undefined);
        return () => { alive = false; };
    }, [open, defaults, machine]);
    const saveAsDefaults = async () => {
        const body = savingAs;
        setSavingAs(null);
        if (!body) return;
        try {
            const r = await unwrap(api.PATCH('/api/v1/projects/defaults', { body, ...onHost(machine) }));
            setProjectDefaults(r.defaults);
            notify(t('projectDefaults.saved'), 'success');
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };
    const tabDefaultsValue = useMemo(() => (projectDefaults ? { defaults: projectDefaults, saveAs: setSavingAs } : null), [projectDefaults]);
    const restore = async () => {
        setRestoring(false);
        try {
            const r = await unwrap(api.DELETE('/api/v1/projects/defaults', onHost(machine)));
            onChanged(r.defaults);
            notify(t('projectDefaults.restored'), 'success');
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    const patch = async (body: Patch) => {
        if (defaults) {
            try {
                const r = await unwrap(api.PATCH('/api/v1/projects/defaults', { body, ...onHost(machine) }));
                onChanged(r.defaults);
                notify(t('projectDefaults.saved'), 'success');
            } catch (e) {
                notify((e as Error).message, 'error');
            }
            return;
        }
        try {
            const p = await unwrap(api.PATCH('/api/v1/projects/{id}', { params: { path: { id: project.id } }, body }));
            onChanged(p);
            onProjectsChanged();
            notify(t('settings.saved'), 'success');
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    const requestTab = (next: SettingsTab) => {
        if (next === tab) return;
        if (dirtyRef.current) setPending(next);
        else onTab(next);
    };
    const requestClose = () => {
        if (dirtyRef.current) setPending('close');
        else onClose();
    };
    const requestBack = () => {
        if (dirtyRef.current) setPending('list');
        else setView('list');
    };
    const pickFromList = (next: SettingsTab) => {
        if (next === tab) setView('page');
        else requestTab(next);
    };
    const confirmDiscard = () => {
        const next = pending;
        setPending(null);
        dirtyRef.current = false;
        if (next === 'close') onClose();
        else if (next === 'list') setView('list');
        else if (next) onTab(next);
    };

    const maxLimit = runtime?.max_running_threads_limit ?? MAX_RUNNING_FALLBACK;

    return (
        <Dialog open={open} onClose={requestClose} maxWidth="md" fullWidth
            slotProps={{ paper: { sx: { height: { xs: '100%', md: '82vh' }, maxHeight: { xs: 'none', md: 'calc(100% - 64px)' }, m: { xs: 0, md: 4 }, width: { xs: '100%', md: 'calc(100% - 64px)' }, maxWidth: { xs: 'none', md: 1000 }, borderRadius: { xs: 0, md: undefined }, display: 'flex', flexDirection: 'column' } } }}>
            <DialogTitle sx={{ display: 'flex', alignItems: 'center', pb: 1.5, flexShrink: 0 }}>
                {narrow && view === 'page' && <IconButton onClick={requestBack} aria-label={t('projectSettings.back')} edge="start" sx={{ mr: 0.5 }}><ArrowBack /></IconButton>}
                <Box component="span" sx={{ flex: 1 }}>
                    {narrow && view === 'page'
                        ? t(`projectSettings.${SETTINGS_TABS.find((x) => x.id === tab)?.label ?? 'tabBasic'}`)
                        : defaults ? t('projectDefaults.title') : t('projectSettings.title')}
                </Box>
                {defaults && <Button size="small" color="inherit" onClick={() => setRestoring(true)} sx={{ mr: 1 }}>{t('projectDefaults.restore')}</Button>}
                <IconButton onClick={requestClose} aria-label={t('common.close')}><Close /></IconButton>
            </DialogTitle>
            {defaults && <Alert severity="info" sx={{ mx: 3, mt: 2, flexShrink: 0 }}>{t('projectDefaults.intro')}</Alert>}
            <Box sx={{ flex: 1, minHeight: 0, display: 'flex', borderTop: 1, borderColor: 'divider' }}>
            {!narrow && (
                <Box sx={{ width: settingsLayout.navWidth, flexShrink: 0, overflowY: 'auto', borderRight: 1, borderColor: 'divider', p: 1.5 }}>
                    <SettingsNav tab={tab} onPick={requestTab} defaults={defaults} list={false} />
                </Box>
            )}
            {narrow && view === 'list' && (
                <Box sx={{ flex: 1, overflowY: 'auto', px: 3, pb: 2 }}>
                    <SettingsNav tab={tab} onPick={pickFromList} defaults={defaults} list />
                </Box>
            )}
            <DefaultsMode.Provider value={defaults}>
            <TabDefaultsContext.Provider value={tabDefaultsValue}>
            {(!narrow || view === 'page') && <DialogContent sx={{ pt: 2.5, pb: 0, flex: 1, minWidth: 0, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
                {tab === 'basic' && <Basic project={project} patch={patch} runtime={runtime} runtimeError={runtimeError} maxLimit={maxLimit} onDirtyChange={onDirtyChange} onFork={() => setForking(true)} onDelete={() => setDeleting(true)} />}
                {!defaults && tab === 'directories' && <DirectoriesTab project={project} patch={patch} onDirtyChange={onDirtyChange} />}
                {tab === 'automation' && <AutomationTab project={project} patch={patch} onDirtyChange={onDirtyChange} />}
                {tab === 'skills' && <SkillsTab project={project} patch={patch} onDirtyChange={onDirtyChange} />}
                {tab === 'github' && <GithubTab project={project} patch={patch} onDirtyChange={onDirtyChange} onOpenDirectories={() => requestTab('directories')} />}
                {tab === 'runtime' && <Runtime project={project} patch={patch} runtime={runtime} runtimeError={runtimeError} onDirtyChange={onDirtyChange} />}
                {!defaults && tab === 'schedule' && <SchedulesTab project={project} onDirtyChange={onDirtyChange} />}
                {!defaults && tab === 'memory' && <Memory project={project} patch={patch} refreshKey={memoryKey} onDirtyChange={onDirtyChange} />}
                {!defaults && tab === 'files' && <FilesTab projectId={project.id} onDirtyChange={onDirtyChange} onJump={onShowFile && ((f) => { onClose(); onShowFile(f); })} />}
                {!defaults && tab === 'usage' && <UsageTab projectId={project.id} onDirtyChange={onDirtyChange} />}
                {tab === 'prompt' && <PromptTab projectId={project.id} onDirtyChange={onDirtyChange} />}
            </DialogContent>}
            </TabDefaultsContext.Provider>
            </DefaultsMode.Provider>
            </Box>
            <ConfirmDialog
                open={savingAs !== null}
                title={t('projectDefaults.saveAsTitle')}
                description={t('projectDefaults.saveAsBody')}
                confirmLabel={t('projectDefaults.saveAsConfirm')}
                cancelLabel={t('common.cancel')}
                onClose={() => setSavingAs(null)}
                onConfirm={() => void saveAsDefaults()}
            />
            <ConfirmDialog
                open={restoring}
                title={t('projectDefaults.restoreTitle')}
                description={t('projectDefaults.restoreBody')}
                confirmLabel={t('projectDefaults.restoreConfirm')}
                cancelLabel={t('common.cancel')}
                onClose={() => setRestoring(false)}
                onConfirm={() => void restore()}
            />
            {/* Forking can only be armed from Basic's guarded row above. */}
            <ForkProjectDialog project={project} open={forking} onClose={() => setForking(false)} onForked={onClose} />
            <DeleteProjectDialog project={project} open={deleting} onClose={() => setDeleting(false)}
                onDeleted={() => {
                    // The project is gone from the app: leave it, and show what is
                    // left on disk from the project list.
                    setDeleting(false);
                    onClose();
                    onProjectsChanged();
                    navigate(`${routes.list}?leftovers=${encodeURIComponent(project.id)}`);
                }} />
            <ConfirmDialog
                open={pending !== null}
                title={t('projectSettings.discardTitle')}
                description={t('projectSettings.discardBody')}
                confirmLabel={t('projectSettings.discardConfirm')}
                cancelLabel={t('common.cancel')}
                confirmColor="error"
                onClose={() => setPending(null)}
                onConfirm={confirmDiscard}
            />
        </Dialog>
    );
}
