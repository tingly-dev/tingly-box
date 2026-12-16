import { useEffect, useState } from 'react';
import { Alert, Box, Breadcrumbs, Button, Checkbox, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, List, ListItemButton, ListItemIcon, ListItemText, TextField, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { apiFetch } from '../../client';
import { folderName } from '../../utils/format';
import { ArrowUpward, ChevronRight, Folder, Home, NewFolder } from '../icons';

interface Listing { home: string; root: string; path: string; absolute: string; directories: string[] }

// The separator the server used: a Windows answer has backslashes, while a
// Unix directory name may contain one.
const separatorOf = (path: string) => (path.includes('\\') && !path.includes('/') ? '\\' : '/');

const joinPath = (base: string, name: string) => {
    const trimmed = base.replace(/[\\/]+$/, '');
    return trimmed ? trimmed + separatorOf(base) + name : separatorOf(base) + name;
};

// The path below root, or null when it is not root or under it.
const under = (path: string, root: string): string | null => {
    const base = root.replace(/[\\/]+$/, '');
    if (!base) return null;
    if (path === base) return '';
    const sep = separatorOf(base);
    const caseInsensitive = /^[a-zA-Z]:/.test(base);
    const prefix = base + sep;
    const matches = caseInsensitive ? path.toLowerCase().startsWith(prefix.toLowerCase()) : path.startsWith(prefix);
    return matches ? path.slice(prefix.length) : null;
};

const parentOf = (path: string): string | null => {
    const trimmed = path.replace(/[\\/]+$/, '');
    if (!trimmed) return null;
    const cut = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'));
    if (cut < 0) return null;
    if (cut === 0) return separatorOf(path);
    const parent = trimmed.slice(0, cut);
    return /^[a-zA-Z]:$/.test(parent) ? parent + '\\' : parent;
};

// The server's message when it wrote one (a refused name, an expired login),
// otherwise the one for the status.
async function responseMessage(response: Response, t: (key: string) => string) {
    try {
        const body = await response.json() as { error?: string };
        if (body?.error) return body.error;
    } catch {
        // Not JSON: the status says what happened.
    }
    return t(response.status === 401 ? 'directory.unauthorized' : response.status === 403 ? 'directory.blocked' : 'directory.failed');
}

/**
 * Browses the directories the app may use (the server user's home and the
 * directories projects already work in) and returns one. Breadcrumbs, up,
 * typing a path, a filter, hidden folders on request and "new folder"; picking
 * a folder is the only thing that touches the create dialog's field.
 */
export function DirectoryPicker({ onClose, onSelect, initialPath }: {
    onClose: () => void;
    onSelect: (path: string) => void;
    /** Where to open: the dialog's typed path, so Browse continues there. */
    initialPath?: string;
}) {
    const { t } = useTranslation('projects');
    // Paths sent to the server may be relative to its home, absolute, or ~.
    const [request, setRequest] = useState({ path: initialPath?.trim() || '.', hidden: false });
    const [listing, setListing] = useState<Listing | null>(null);
    const [error, setError] = useState('');
    const [pathText, setPathText] = useState(initialPath?.trim() || '');
    const [filter, setFilter] = useState('');
    const [creating, setCreating] = useState(false);
    const [folderText, setFolderText] = useState('');
    const [createError, setCreateError] = useState('');
    const [createBusy, setCreateBusy] = useState(false);

    useEffect(() => {
        const controller = new AbortController();
        setError('');
        void apiFetch('/api/v1/projects/directories', {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ path: request.path, hidden: request.hidden }), signal: controller.signal,
        })
            .then(async (response) => {
                if (!response.ok) throw new Error(await responseMessage(response, t));
                return response.json() as Promise<Listing>;
            })
            .then((result) => {
                if (controller.signal.aborted) return;
                setListing(result);
                setPathText(result.absolute);
            })
            .catch((e: Error) => { if (!controller.signal.aborted) setError(e.message || t('directory.failed')); });
        return () => controller.abort();
    }, [request, t]);

    const navigate = (path: string) => {
        const next = path.trim();
        if (!next) return;
        setListing(null);
        setError('');
        setFilter('');
        setCreating(false);
        setCreateError('');
        setRequest((r) => ({ path: next, hidden: r.hidden }));
    };
    const retry = () => navigate(request.path);
    const parent = listing ? parentOf(listing.absolute) : null;
    // Up stops at the allowed root: its parent is somewhere the server will
    // not list, so the button is disabled rather than failing.
    const goUp = listing && parent && under(parent, listing.root) !== null ? parent : null;
    const setHidden = (hidden: boolean) => setRequest((r) => ({ path: listing?.absolute ?? r.path, hidden }));

    // Breadcrumbs start at the allowed root, so every crumb is a place the
    // server will list.
    const crumbs: { label: string; path: string }[] = [];
    if (listing) {
        const below = under(listing.absolute, listing.root);
        const parts = below === null ? [] : below.split(separatorOf(listing.root)).filter(Boolean);
        const rootLabel = listing.root === listing.home ? t('directory.home') : folderName(listing.root) || listing.root;
        crumbs.push({ label: rootLabel, path: listing.root });
        let at = listing.root;
        for (const part of parts) {
            at = joinPath(at, part);
            crumbs.push({ label: part, path: at });
        }
        if (below === null) crumbs.push({ label: listing.absolute, path: listing.absolute });
    }

    const directories = listing ? listing.directories.filter((name) => name.toLowerCase().includes(filter.trim().toLowerCase())) : [];

    const create = async () => {
        const name = folderText.trim();
        if (!name || !listing || createBusy) return;
        setCreateBusy(true);
        setCreateError('');
        try {
            const response = await apiFetch('/api/v1/projects/directories/create', {
                method: 'POST', headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ path: listing.absolute, name }),
            });
            if (!response.ok) throw new Error(await responseMessage(response, t));
            const created = await response.json() as { absolute?: string };
            setFolderText('');
            navigate(created.absolute || joinPath(listing.absolute, name));
        } catch (e) {
            setCreateError((e as Error).message || t('directory.createFailed'));
        } finally {
            setCreateBusy(false);
        }
    };

    return (
        <Dialog open onClose={onClose} fullWidth maxWidth="sm" aria-labelledby="directory-picker-title" data-directory-picker
            slotProps={{ paper: { sx: { height: { xs: 'min(660px, 90dvh)', sm: 600 }, maxHeight: '90dvh' } } }}>
            <DialogTitle id="directory-picker-title" sx={{ pb: 1.5 }}>{t('directory.title')}</DialogTitle>
            <DialogContent sx={{ p: 0, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
                <Box sx={{ display: 'flex', flex: 1, minHeight: 0, borderTop: 1, borderBottom: 1, borderColor: 'divider' }}>
                    <Box component="nav" aria-label={t('directory.places')} sx={{ width: { xs: 56, sm: 150 }, flexShrink: 0, bgcolor: 'action.hover', borderRight: 1, borderColor: 'divider', p: 1 }}>
                        <Typography variant="overline" color="text.secondary" sx={{ px: 1, display: { xs: 'none', sm: 'block' }, lineHeight: 2 }}>{t('directory.places')}</Typography>
                        <ListItemButton onClick={() => navigate('.')} selected={!!listing && listing.absolute === listing.home} aria-label={t('directory.home')} sx={{ borderRadius: radius.row, gap: 1, px: 1, minHeight: 36 }}>
                            <Home fontSize="small" /><Typography variant="body2" sx={{ display: { xs: 'none', sm: 'block' } }}>{t('directory.home')}</Typography>
                        </ListItemButton>
                    </Box>
                    <Box sx={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column' }}>
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, px: 1, py: 0.75, borderBottom: 1, borderColor: 'divider' }}>
                            <Tooltip title={t('directory.parent')}><span><IconButton size="small" aria-label={t('directory.parent')} disabled={!goUp} onClick={() => goUp && navigate(goUp)}><ArrowUpward fontSize="small" /></IconButton></span></Tooltip>
                            <Breadcrumbs aria-label={t('directory.currentLocation')} maxItems={4} sx={{ flex: 1, minWidth: 0, '& ol': { flexWrap: 'nowrap' }, overflow: 'auto' }}>
                                {crumbs.map((crumb) => (
                                    <Button size="small" key={crumb.path} onClick={() => navigate(crumb.path)} title={crumb.path}
                                        sx={{ minWidth: 0, whiteSpace: 'nowrap', maxWidth: 180, display: 'block', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                                        {crumb.label}
                                    </Button>
                                ))}
                            </Breadcrumbs>
                        </Box>
                        <Box component="form" onSubmit={(e) => { e.preventDefault(); navigate(pathText); }}
                            sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1, py: 0.75, borderBottom: 1, borderColor: 'divider' }}>
                            <TextField size="small" fullWidth value={pathText} onChange={(e) => setPathText(e.target.value)}
                                placeholder={t('directory.pathPlaceholder')}
                                slotProps={{ htmlInput: { 'aria-label': t('directory.path'), style: { fontFamily: fontMono, fontSize: fontSizes.sm }, spellCheck: false } }} />
                            <Button size="small" type="submit" disabled={!pathText.trim()} sx={{ flexShrink: 0 }}>{t('directory.go')}</Button>
                        </Box>
                        {creating ? (
                            <Box component="form" onSubmit={(e) => { e.preventDefault(); void create(); }}
                                sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1, py: 0.75, borderBottom: 1, borderColor: 'divider', flexWrap: 'wrap' }}>
                                <TextField size="small" autoFocus value={folderText} onChange={(e) => { setFolderText(e.target.value); setCreateError(''); }}
                                    placeholder={t('directory.folderName')} error={!!createError} helperText={createError || undefined}
                                    slotProps={{ htmlInput: { 'aria-label': t('directory.folderName'), style: { fontFamily: fontMono } } }} sx={{ flex: 1, minWidth: 160 }} />
                                <Button size="small" variant="contained" type="submit" disabled={!folderText.trim() || createBusy}>{t('directory.create')}</Button>
                                <Button size="small" onClick={() => { setCreating(false); setCreateError(''); setFolderText(''); }}>{t('common.cancel')}</Button>
                            </Box>
                        ) : (
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1, py: 0.25, borderBottom: 1, borderColor: 'divider', flexWrap: 'wrap' }}>
                                <TextField size="small" value={filter} onChange={(e) => setFilter(e.target.value)}
                                    placeholder={t('directory.filter')}
                                    slotProps={{ htmlInput: { 'aria-label': t('directory.filter') } }} sx={{ flex: 1, minWidth: 140, maxWidth: 260 }} />
                                <FormControlLabel sx={{ mr: 'auto' }} control={<Checkbox size="small" checked={request.hidden} onChange={(e) => setHidden(e.target.checked)} />}
                                    label={<Typography variant="body2" color="text.secondary">{t('directory.showHidden')}</Typography>} />
                                <Button size="small" startIcon={<NewFolder />} onClick={() => setCreating(true)} disabled={!listing}>{t('directory.newFolder')}</Button>
                            </Box>
                        )}
                        <Box sx={{ flex: 1, minHeight: 0, overflow: 'auto', p: 1 }}>
                            {error && <Alert severity="error" action={<Button color="inherit" onClick={retry}>{t('directory.retry')}</Button>}>{error}</Alert>}
                            {!listing && !error && <Box role="status" sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 2, color: 'text.secondary' }}><CircularProgress size={16} /><Typography variant="body2">{t('directory.loading')}</Typography></Box>}
                            {listing && directories.length === 0 ? (
                                <Typography color="text.secondary" variant="body2" sx={{ p: 2 }}>{listing.directories.length === 0 ? t('directory.empty') : t('directory.noMatch')}</Typography>
                            ) : (
                                <List dense disablePadding aria-label={t('directory.folders')}>
                                    {directories.map((name) => <ListItemButton key={name} onClick={() => navigate(joinPath(listing!.absolute, name))} sx={{ borderRadius: radius.row, minHeight: 40 }}>
                                        <ListItemIcon sx={{ minWidth: 36, color: 'primary.main' }}><Folder fontSize="small" /></ListItemIcon>
                                        <ListItemText primary={name} slotProps={{ primary: { noWrap: true, variant: 'body2' } }} />
                                        <ChevronRight fontSize="small" color="disabled" />
                                    </ListItemButton>)}
                                </List>
                            )}
                        </Box>
                        <Typography variant="caption" color="text.secondary" sx={{ px: 2, pb: 1 }}>{t('directory.help')}</Typography>
                    </Box>
                </Box>
            </DialogContent>
            <DialogActions sx={{ px: 3, py: 2, gap: 1, flexWrap: 'wrap' }}>
                <Box sx={{ flex: { xs: '1 0 100%', sm: '1 1 auto' }, minWidth: 0 }}>
                    <Typography variant="caption" color="text.secondary">{t('directory.selectedLocation')}</Typography>
                    <Typography variant="body2" noWrap title={listing?.absolute} data-testid="directory-selected" sx={{ fontFamily: fontMono }}>{listing?.absolute || '—'}</Typography>
                </Box>
                <Button onClick={onClose}>{t('common.cancel')}</Button>
                <Button variant="contained" disabled={!listing} onClick={() => listing && onSelect(listing.absolute)}>{t('directory.select')}</Button>
            </DialogActions>
        </Dialog>
    );
}
