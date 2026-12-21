import {useEffect, useRef, useState} from 'react';
import {Box, Button, Divider, Menu, MenuList, Typography, useMediaQuery, useTheme} from '@mui/material';
import {useTranslation} from 'react-i18next';
import {MenuChoiceItem} from '@tingly/ui';
import {ArrowBack, AutoAwesome, ChevronRight, ExpandMore, Route} from '@/components/icons';
import {profileApi, type ClaudeCodeModels as ModelChoice, type ClaudeCodeModelTier as ModelTier} from '@/services/profileApi';
import {useProfileContext} from '@/contexts/ProfileContext';
import {composerPickerMenuProps, TailText} from '@tingly/projects';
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
    /** Project settings apply a profile immediately; only sessions preview its tiers. */
    cascade?: boolean;
    /** The project's profile inherited by a thread: a first option in the profile level. */
    projectProfile?: string;
    inherited?: boolean;
    onInherit?: (model: string) => void;
    onProfileChange: (profile: string, model: string) => void;
    onModelChange: (model: string) => void;
}

const concrete = (tier: ModelTier) => tier.provider_model || tier.model;

function useTiers(profile: string | undefined) {
    const [result, setResult] = useState<{profile: string; data?: ModelChoice}>();
    useEffect(() => {
        if (profile === undefined) return;
        let live = true;
        profileApi.getClaudeCodeModels(profile).catch(() => undefined).then(data => {
            if (live) setResult({profile, data});
        });
        return () => { live = false; };
    }, [profile]);
    return result?.profile === profile ? result : undefined;
}

const visibleTiers = (data?: ModelChoice) => data?.unified ? data.tiers.slice(0, 1) : data?.tiers ?? [];

// null follows the project, '' explicitly selects the default routing.
// Only a leaf commits; the trigger and checks always reflect saved props.
const ModelProfileSelect = ({profile, model, disabled, outlined, cascade = true, projectProfile, inherited, onInherit, onProfileChange, onModelChange}: Props) => {
    const {t} = useTranslation();
    const profiles = useProfileContext().getProfiles('claude_code');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [expanded, setExpanded] = useState(false);
    const [preview, setPreview] = useState<string | null>();
    const compact = useMediaQuery(useTheme().breakpoints.down('md')) || !cascade;
    const current = useTiers(profile);
    const target = preview === null ? projectProfile : preview;
    const other = useTiers(anchor && target !== profile ? target : undefined);
    const data = current?.data;
    const tiers = visibleTiers(data);
    const defaultLabel = t('claudeSession.profileDefault', {defaultValue: 'Default configuration profile'});
    const defaultDisplay = t('claudeSession.profileDefaultShort', {defaultValue: 'Default profile'});
    const label = (id: string) => profiles.find((p) => p.id === id)?.name ?? id;
    const profileName = inherited
        ? `${t('claudeSession.projectProfile', {defaultValue: 'Project profile'})} · ${profile ? label(profile) : defaultDisplay}`
        : profile ? label(profile) : defaultDisplay;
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
    const showProfileLevelEntry = profiles.length > 0 || projectProfile !== undefined;
    const profileTitle = t('claudeSession.profile', {defaultValue: 'Configuration profile'});
    const projectTitle = t('claudeSession.projectProfile', {defaultValue: 'Project profile'});
    const title = (id: string | null) => id === null ? projectTitle : id ? label(id) : defaultLabel;
    const active = inherited ? null : profile;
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
    const modelRows = (result: ReturnType<typeof useTiers>, id?: string | null) => {
        const options = visibleTiers(result?.data);
        const checked = id === undefined || id === active ? model : undefined;
        const pick = (alias: string) => {
            close();
            if (id === undefined) onModelChange(alias);
            else if (id === null) onInherit?.(alias);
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
    const ids = [...(projectProfile !== undefined ? [null] : []), '', ...profiles.map(p => p.id)];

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
                            <MenuChoiceItem key={JSON.stringify(id)} selected={active === id}
                                {...(!cascade ? {onClick: () => { onProfileChange(id ?? '', ''); back(); }}
                                    : branch(1, () => setPreview(id), preview === id))}
                                label={title(id)} description={id || undefined}
                                labelSx={{fontSize: fontSizes.base}} descriptionSx={{fontFamily: fontMono, fontSize: fontSizes.sm}} />
                        ))}
                    </MenuList>
                )}
                {preview !== undefined && (
                    <MenuList key={JSON.stringify(preview)} sx={column} autoFocusItem aria-label={title(preview)}>
                        {compact && <>
                            <MenuChoiceItem onClick={back} icon={<ArrowBack sx={{fontSize: 16}} />} label={title(preview)} />
                            <Divider />
                        </>}
                        {modelRows(target === profile ? current : other, preview)}
                    </MenuList>
                )}
            </Menu>
        </>
    );
};

export default ModelProfileSelect;
