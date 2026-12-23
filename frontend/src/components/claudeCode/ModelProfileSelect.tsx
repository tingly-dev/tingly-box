import {useEffect, useRef, useState} from 'react';
import {Box, Button, Divider, Menu, MenuList, Typography, useMediaQuery, useTheme} from '@mui/material';
import {useTranslation} from 'react-i18next';
import {MenuChoiceItem} from '@tingly/ui';
import {ArrowBack, AutoAwesome, ChevronRight, ExpandMore, Route} from '@/components/icons';
import {projectsProfileApi, type ClaudeCodeModels as ModelChoice, type ClaudeCodeModelTier as ModelTier, type LaunchProfile} from '@/services/projectsProfileApi';
import {composerPickerMenuProps, TailText, useMachine} from '@tingly/projects';
import {fontMono, fontSizes} from '@tingly/ui/theme/fonts';
import {radius} from '@tingly/ui/theme/radius';

interface Props {
    /** The effective profile whose tiers are offered ('' is the main routing). */
    profile: string;
    /** The chosen tier alias ('' is the profile's default model). */
    model: string;
    disabled?: boolean;
    /** Render as a bordered form control (settings fields) instead of the quiet toolbar button. */
    outlined?: boolean;
    onProfileChange: (profile: string, model: string) => void;
    onModelChange: (model: string) => void;
}

const concrete = (tier: ModelTier) => tier.provider_model || tier.model;

// Profiles and tiers are the page's machine's: a remote project's picker reads
// that host's through the Projects aliases (.design/remote-hosts.md D15).
function useTiers(profile: string | undefined, host: string | undefined) {
    const [result, setResult] = useState<{key: string; data?: ModelChoice}>();
    const key = `${host ?? ''}|${profile}`;
    useEffect(() => {
        if (profile === undefined) return;
        let live = true;
        projectsProfileApi.getModels(profile, host).catch(() => undefined).then(data => {
            if (live) setResult({key, data});
        });
        return () => { live = false; };
    }, [key, profile, host]);
    return profile !== undefined && result?.key === key ? result : undefined;
}

// The last list each machine answered, so a picker mounted later (another
// thread, the settings dialog) names the saved profile at once, and a failed
// read keeps the names it had.
const knownProfiles = new Map<string, LaunchProfile[]>();

function useLaunchProfiles(host: string | undefined) {
    const key = host ?? '';
    const [, setVersion] = useState(0);
    useEffect(() => {
        let live = true;
        projectsProfileApi.listProfiles(host).catch(() => undefined).then(profiles => {
            if (!profiles) return;
            knownProfiles.set(key, profiles);
            if (live) setVersion(v => v + 1);
        });
        return () => { live = false; };
    }, [key, host]);
    return knownProfiles.get(key) ?? [];
}

const visibleTiers = (data?: ModelChoice) => data?.unified ? data.tiers.slice(0, 1) : data?.tiers ?? [];

// Only a leaf commits; the trigger and checks always reflect saved props.
const ModelProfileSelect = ({profile, model, disabled, outlined, onProfileChange, onModelChange}: Props) => {
    const {t} = useTranslation();
    const host = useMachine();
    const profiles = useLaunchProfiles(host);
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [expanded, setExpanded] = useState(false);
    const [preview, setPreview] = useState<string>();
    const compact = useMediaQuery(useTheme().breakpoints.down('md'));
    const current = useTiers(profile, host);
    const other = useTiers(anchor && preview !== profile ? preview : undefined, host);
    const data = current?.data;
    const tiers = visibleTiers(data);
    const defaultLabel = t('claudeSession.profileDefault', {defaultValue: 'Default configuration profile'});
    const defaultDisplay = t('claudeSession.profileDefaultShort', {defaultValue: 'Default profile'});
    const label = (id: string) => profiles.find((p) => p.id === id)?.name ?? id;
    const profileName = profile ? label(profile) : defaultDisplay;
    const tierLabel = (alias: string) => (alias
        ? alias.charAt(0).toUpperCase() + alias.slice(1)
        : t('claudeSession.modelDefault', {defaultValue: 'Default'}));
    const selected = tiers.find((tier) => tier.alias === model)
        ?? {alias: model, model, provider_name: '', provider_model: ''};
    const modelLabel = !data || !tiers.length
        ? (model || t('claudeSession.model', {defaultValue: 'Model'}))
        : !tiers.some((tier) => tier.alias === model)
            ? model
            : data.unified ? concrete(selected) : `${tierLabel(selected.alias)} · ${concrete(selected)}`;
    const showProfileLevelEntry = profiles.length > 0 || !!profile;
    const profileTitle = t('claudeSession.profile', {defaultValue: 'Configuration profile'});
    const title = (id: string) => id ? label(id) : defaultLabel;
    const trigger = useRef<HTMLButtonElement>(null);
    const restore = useRef(false);
    useEffect(() => {
        // Saving temporarily disables the trigger, blocking MUI's focus restore.
        if (!disabled && restore.current) {
            if (document.activeElement === document.body) trigger.current?.focus();
            restore.current = false;
        }
    }, [disabled, anchor]);
    const close = () => {
        restore.current = true;
        setAnchor(null);
    };
    const parentRows = useRef<HTMLElement[]>([]);
    const back = () => {
        parentRows.current[preview === undefined ? 0 : 1]?.focus();
        if (preview !== undefined) setPreview(undefined);
        else setExpanded(false);
    };
    const branch = (level: 0 | 1, open: () => void, isOpen: boolean) => ({
        'aria-haspopup': 'menu' as const,
        'aria-expanded': isOpen,
        trailing: <ChevronRight sx={{fontSize: 16}} />,
        onClick: (e: React.MouseEvent<HTMLElement>) => {
            parentRows.current[level] = e.currentTarget;
            open();
        },
        onKeyDown: (e: React.KeyboardEvent<HTMLElement>) => {
            if (e.key === 'ArrowRight') {
                e.preventDefault();
                parentRows.current[level] = e.currentTarget;
                open();
            }
        },
    });
    const modelRows = (result: ReturnType<typeof useTiers>, id?: string) => {
        const options = visibleTiers(result?.data);
        const checked = id === undefined || id === profile ? model : undefined;
        const pick = (alias: string) => {
            close();
            if (id === undefined || id === profile) onModelChange(alias);
            else onProfileChange(id, alias);
        };
        return <>
            {!!checked && result?.data && !options.some(tier => tier.alias === checked) && (
                <MenuChoiceItem selected onClick={() => pick(checked)} label={checked}
                    labelSx={{fontFamily: fontMono, fontSize: fontSizes.base}} />
            )}
            {options.map(tier => (
                <MenuChoiceItem key={tier.alias} selected={tier.alias === checked} onClick={() => pick(tier.alias)}
                    label={result?.data?.unified ? concrete(tier) : tierLabel(tier.alias)}
                    description={tier.provider_name ? `${concrete(tier)} @ ${tier.provider_name}` : tier.model}
                    labelSx={{fontSize: fontSizes.base}}
                    descriptionSx={{fontFamily: fontMono, fontSize: fontSizes.sm}} />
            ))}
            {!options.length && result && id !== undefined && (
                <MenuChoiceItem selected={checked === ''} onClick={() => pick('')} label={tierLabel('')} />
            )}
            {(!options.length || result?.data?.unified) && (
                <Typography component="li" sx={{px: 2, py: 1, fontSize: fontSizes.sm, color: 'text.secondary'}}>
                    {!result ? t('common.loading') : !options.length
                        ? t('claudeSession.modelUnavailable', {defaultValue: 'Models unavailable'})
                        : t('claudeSession.modelUnifiedHint', {defaultValue: "This profile uses one model for every tier. Change it in the profile's rules."})}
                </Typography>
            )}
        </>;
    };
    const column = {
        width: compact ? 'min(320px, 100vw - 34px)' : 300, maxHeight: 'min(480px, 100dvh - 34px)',
        overflowY: 'auto', '& + ul': {borderLeft: 1, borderColor: 'divider'},
        '& .MuiMenuItem-root': {whiteSpace: 'normal', overflowWrap: 'anywhere'},
        '& [aria-expanded=true]': {bgcolor: 'action.hover'},
    };
    const ids = [...new Set(['', ...profiles.map(p => p.id), profile])];

    return (
        <>
            <Button
                ref={trigger}
                size="small"
                color="inherit"
                disabled={disabled}
                onClick={(e) => {
                    setAnchor(e.currentTarget);
                    setExpanded(false);
                    setPreview(undefined);
                }}
                title={`${profileName} · ${modelLabel}`}
                endIcon={<ExpandMore fontSize="small" />}
                aria-haspopup="menu"
                aria-expanded={!!anchor}
                sx={outlined ? {
                    // A normal form control: full width, bordered, aligned with
                    // the settings fields around it.
                    width: '100%', maxWidth: 'none', minWidth: 0, height: 40, boxSizing: 'border-box',
                    border: 1, borderColor: 'divider', borderRadius: radius.row, px: 1.5,
                    color: 'text.primary', fontWeight: 400, fontSize: fontSizes.base, textAlign: 'left',
                    textTransform: 'none', justifyContent: 'space-between',
                    '& .MuiButton-endIcon': {ml: 1},
                    '&:hover': {borderColor: 'text.disabled'},
                } : {
                    color: 'text.secondary', fontWeight: 500, fontSize: fontSizes.sm,
                    maxWidth: 320, minWidth: 0, px: 0.75, borderRadius: radius.row,
                    textTransform: 'none', justifyContent: 'flex-start',
                    '& .MuiButton-endIcon': {ml: 0.5},
                }}
            >
                <Box component="span" sx={{display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0, flex: 1}}>
                    {!outlined && <AutoAwesome sx={{fontSize: 14, flexShrink: 0}} />}
                    <TailText mono value={modelLabel} />
                </Box>
            </Button>
            <Menu
                autoFocus={false}
                anchorEl={anchor}
                open={!!anchor && !disabled}
                onClose={close}
                {...(compact ? composerPickerMenuProps : {
                    anchorOrigin: {vertical: 'top', horizontal: 'left'},
                    transformOrigin: {vertical: 'bottom', horizontal: 'left'},
                })}
                slotProps={{
                    paper: {sx: {maxWidth: 'calc(100vw - 32px)'}},
                    list: {component: 'div', role: 'presentation', sx: {display: 'flex', py: 0},
                        onKeyDown: (e: React.KeyboardEvent) => {
                            if (expanded && (e.key === 'ArrowLeft' || e.key === 'Escape')) {
                                e.preventDefault();
                                e.stopPropagation();
                                back();
                            }
                        }},
                }}
            >
                {(!compact || !expanded) && (
                    <MenuList sx={column} autoFocusItem={!expanded} aria-label={modelLabel}>
                        {showProfileLevelEntry && <>
                            <MenuChoiceItem {...branch(0, () => { setExpanded(true); setPreview(undefined); }, expanded)}
                                icon={<Route sx={{fontSize: 16}} />} label={profileTitle} description={profileName}
                                labelSx={{fontSize: fontSizes.base}} descriptionSx={{fontSize: fontSizes.sm}} />
                            <Divider />
                        </>}
                        {modelRows(current)}
                    </MenuList>
                )}
                {expanded && (!compact || preview === undefined) && (
                    <MenuList sx={{...column, ...(!compact && {width: 248})}} autoFocusItem={preview === undefined} aria-label={profileTitle}>
                        {compact && <>
                            <MenuChoiceItem onClick={back} icon={<ArrowBack sx={{fontSize: 16}} />}
                                label={t('claudeSession.model', {defaultValue: 'Model'})} description={modelLabel} />
                            <Divider />
                        </>}
                        {ids.map(id => (
                            <MenuChoiceItem key={id} selected={profile === id}
                                {...branch(1, () => setPreview(id), preview === id)}
                                label={title(id)} description={id || undefined}
                                labelSx={{fontSize: fontSizes.base}} descriptionSx={{fontFamily: fontMono, fontSize: fontSizes.sm}} />
                        ))}
                    </MenuList>
                )}
                {preview !== undefined && (
                    <MenuList key={preview} sx={column} autoFocusItem aria-label={title(preview)}>
                        {compact && <>
                            <MenuChoiceItem onClick={back} icon={<ArrowBack sx={{fontSize: 16}} />} label={title(preview)} />
                            <Divider />
                        </>}
                        {modelRows(preview === profile ? current : other, preview)}
                    </MenuList>
                )}
            </Menu>
        </>
    );
};

export default ModelProfileSelect;
