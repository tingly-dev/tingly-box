import {useEffect, useState} from 'react';
import {Box, Button, Divider, ListItemText, Menu, MenuItem, Typography} from '@mui/material';
import {useTranslation} from 'react-i18next';
import {ArrowBack, AutoAwesome, Check, ChevronRight, ExpandMore, Route} from '@/components/icons';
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
    /** The project's profile inherited by a thread: a first option in the profile level. */
    allowInherit?: boolean;
    inherited?: boolean;
    onInherit?: () => void;
    onProfileChange: (profile: string) => void;
    onModelChange: (model: string) => void;
}

const concrete = (tier: ModelTier) => tier.provider_model || tier.model;

/**
 * The session's model as one picker: the trigger names the model, and the
 * profile is a second level inside the same menu (the first row opens the
 * profile list; a back row returns). Picking a profile starts from that
 * profile's default model, as the two separate pickers did. No border of its
 * own: it is one quiet item in the composer toolbar.
 */
const ModelProfileSelect = ({profile, model, disabled, outlined, allowInherit, inherited, onInherit, onProfileChange, onModelChange}: Props) => {
    const {t} = useTranslation();
    const profiles = useProfileContext().getProfiles('claude_code');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [level, setLevel] = useState<'model' | 'profile'>('model');
    const [choice, setChoice] = useState<{profile: string; data: ModelChoice} | null>(null);

    useEffect(() => {
        let live = true;
        profileApi.getClaudeCodeModels(profile)
            .then((data) => live && setChoice(data ? {profile, data} : null))
            .catch(() => live && setChoice(null));
        return () => {
            live = false;
        };
    }, [profile]);

    // A response for the previous profile is not shown under the new one.
    const data = choice?.profile === profile ? choice.data : undefined;
    const tiers = data ? (data.unified ? [data.tiers[0]] : data.tiers) : [];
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
    const modelLabel = !data
        ? (model || t('claudeSession.model', {defaultValue: 'Model'}))
        : !tiers.some((tier) => tier.alias === model)
            ? model
            : data.unified ? concrete(selected) : `${tierLabel(selected.alias)} · ${concrete(selected)}`;
    const showProfileLevelEntry = profiles.length > 0 || allowInherit;

    return (
        <>
            <Button
                size="small"
                color="inherit"
                disabled={disabled}
                onClick={(e) => {
                    setAnchor(e.currentTarget);
                    setLevel('model');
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
                {...composerPickerMenuProps}
                anchorEl={anchor}
                open={!!anchor && !disabled}
                onClose={() => setAnchor(null)}
                slotProps={{paper: {sx: {minWidth: 320, maxWidth: 420, maxHeight: 480}}}}
            >
                {level === 'model' ? (
                    <>
                        {showProfileLevelEntry && (
                            <>
                                <MenuItem onClick={() => setLevel('profile')}>
                                    <Route sx={{fontSize: 16, color: 'text.secondary', mr: 1, flexShrink: 0}} />
                                    <ListItemText
                                        primary={t('claudeSession.profile', {defaultValue: 'Configuration profile'})}
                                        secondary={profileName}
                                        slotProps={{primary: {sx: {fontSize: fontSizes.base}}, secondary: {sx: {fontSize: fontSizes.sm}}}}
                                    />
                                    <ChevronRight sx={{fontSize: 16, color: 'text.disabled', ml: 1}} />
                                </MenuItem>
                                <Divider />
                            </>
                        )}
                        {data ? (
                            <>
                                {!!model && !tiers.some((tier) => tier.alias === model) && (
                                    <MenuItem selected onClick={() => { onModelChange(model); setAnchor(null); }}>
                                        <ListItemText primary={model} slotProps={{primary: {sx: {fontFamily: fontMono, fontSize: fontSizes.base}}}} />
                                        <Check fontSize="small" color="primary" sx={{ml: 1}} />
                                    </MenuItem>
                                )}
                                {tiers.map((tier) => {
                                    const route = tier.provider_name ? `${concrete(tier)} @ ${tier.provider_name}` : tier.model;
                                    return (
                                        <MenuItem key={tier.alias} selected={tier.alias === model} onClick={() => { onModelChange(tier.alias); setAnchor(null); }}>
                                            <ListItemText
                                                primary={data.unified ? concrete(tier) : tierLabel(tier.alias)}
                                                secondary={route}
                                                slotProps={{
                                                    primary: {sx: {fontSize: fontSizes.base}},
                                                    secondary: {sx: {fontFamily: fontMono, fontSize: fontSizes.sm}},
                                                }}
                                            />
                                            {tier.alias === model && <Check fontSize="small" color="primary" sx={{ml: 1}} />}
                                        </MenuItem>
                                    );
                                })}
                                {data.unified && (
                                    <Typography component="li" sx={{px: 2, py: 1, maxWidth: 320, fontSize: fontSizes.sm, color: 'text.secondary'}}>
                                        {t('claudeSession.modelUnifiedHint', {defaultValue: "This profile uses one model for every tier. Change it in the profile's rules."})}
                                    </Typography>
                                )}
                            </>
                        ) : (
                            <Typography component="li" sx={{px: 2, py: 1, fontSize: fontSizes.sm, color: 'text.secondary'}}>
                                {t('claudeSession.modelUnavailable', {defaultValue: 'Models unavailable'})}
                            </Typography>
                        )}
                    </>
                ) : (
                    <>
                        <MenuItem onClick={() => setLevel('model')}>
                            <ArrowBack sx={{fontSize: 16, color: 'text.secondary', mr: 1, flexShrink: 0}} />
                            <ListItemText
                                primary={t('claudeSession.model', {defaultValue: 'Model'})}
                                secondary={modelLabel}
                                slotProps={{primary: {sx: {fontSize: fontSizes.base}}, secondary: {sx: {fontSize: fontSizes.sm}}}}
                            />
                        </MenuItem>
                        <Divider />
                        {allowInherit && (
                            <MenuItem selected={inherited} onClick={() => { onInherit?.(); setLevel('model'); }}>
                                <ListItemText primary={t('claudeSession.projectProfile', {defaultValue: 'Project profile'})} />
                                {inherited && <Check fontSize="small" color="primary" sx={{ml: 1}} />}
                            </MenuItem>
                        )}
                        <MenuItem selected={!inherited && !profile} onClick={() => { onProfileChange(''); setLevel('model'); }}>
                            <ListItemText primary={defaultLabel} />
                            {!inherited && !profile && <Check fontSize="small" color="primary" sx={{ml: 1}} />}
                        </MenuItem>
                        {profiles.map((p) => (
                            <MenuItem key={p.id} selected={!inherited && p.id === profile} onClick={() => { onProfileChange(p.id); setLevel('model'); }}>
                                <ListItemText
                                    primary={p.name}
                                    secondary={p.id}
                                    slotProps={{primary: {sx: {fontSize: fontSizes.base}}, secondary: {sx: {fontFamily: fontMono, fontSize: fontSizes.sm}}}}
                                />
                                {!inherited && p.id === profile && <Check fontSize="small" color="primary" sx={{ml: 1}} />}
                            </MenuItem>
                        ))}
                    </>
                )}
            </Menu>
        </>
    );
};

export default ModelProfileSelect;
