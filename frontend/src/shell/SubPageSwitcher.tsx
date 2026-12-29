import { EnableDesign } from '@/features/design/EnableDesign';
import { Box, ButtonBase, Divider, Drawer, IconButton, List, ListItem, ListItemButton, ListItemIcon, ListItemText, Typography } from '@mui/material';
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink } from 'react-router-dom';
import { Check, ExpandMore, Visibility, VisibilityOff } from '@/components/icons';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { mobile, safeAreaBottom } from '@tingly/ui/theme/mobile';
import { useHiddenScenarios } from '@/features/scenario/scenarioRegistry';
import { ExperimentalLabel } from '@/layout/ExperimentalLabel';
import { GatewayHeading, useGatewayGroups } from '@/layout/GatewayGroups';
import type { SubPage } from './mobileSubPages';
import { iconSize } from '@tingly/ui/theme/iconSize';

/**
 * The phone's stand-in for the desktop secondary sidebar: a bar naming the
 * page you are on, and a sheet listing every page of the activity to switch to.
 */
export function SubPageSwitcher({ title, groups, editGroups }: { title: string; groups: SubPage[][]; editGroups?: SubPage[][] }) {
    const { t } = useTranslation();
    const [open, setOpen] = useState(false);

    const current = groups.flat().find((page) => page.active);

    const [editing, setEditing] = useState(false);
    const { toggleHidden } = useHiddenScenarios();
    const folds = useGatewayGroups(current?.group, editing);
    const close = () => {
        setOpen(false);
        setEditing(false);
    };
    const visibleGroups = editing && editGroups ? editGroups : groups;

    return (
        <>
            <ButtonBase
                onClick={() => setOpen(true)}
                aria-haspopup="dialog"
                aria-label={t('mobile.subPages.switch', { title })}
                sx={{
                    flexShrink: 0, width: '100%', minHeight: mobile.tapMin, px: 2, gap: 1.25, justifyContent: 'flex-start',
                    borderBottom: 1, borderColor: 'divider', bgcolor: 'background.paper', textAlign: 'left',
                }}
            >
                <Box sx={{ display: 'flex', color: 'text.secondary', '& svg': { fontSize: iconSize.lg } }}>{current?.icon}</Box>
                <Typography noWrap sx={{ flex: 1, minWidth: 0, fontWeight: 600 }}>{current?.label ?? title}</Typography>
                <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>{title}</Typography>
                <ExpandMore sx={{ color: 'text.secondary', fontSize: iconSize.lg }} />
            </ButtonBase>
            <Drawer
                anchor="bottom"
                open={open}
                onClose={close}
                slotProps={{ paper: { 'aria-label': title, sx: { maxHeight: '80dvh', borderTopLeftRadius: (theme) => theme.spacing(mobile.sheetRadius), borderTopRightRadius: (theme) => theme.spacing(mobile.sheetRadius), pb: safeAreaBottom } } }}
            >
                <Box sx={{ display: 'flex', alignItems: 'center', pl: 2.5, pr: 1.5, pt: 1 }}>
                    <Typography variant="subtitle1" component="h2" sx={{ flex: 1, py: 1 }}>{title}</Typography>
                    {editGroups && <IconButton
                        aria-label={editing ? t('layout.sidebar.doneEditing') : t('scenarioOverview.editTooltip')}
                        aria-pressed={editing}
                        onClick={() => setEditing(!editing)}
                        sx={{ minWidth: mobile.tapMin, minHeight: mobile.tapMin }}
                    >{editing ? <Check /> : <Visibility />}</IconButton>}
                </Box>
                <List disablePadding sx={{ overflowY: 'auto', pb: 1 }}>
                    {visibleGroups.map((group, i) => (
                        <Fragment key={group[0].group ?? i}>
                            {i > 0 && group[0].group && !visibleGroups[i - 1][0].group && <Divider component="li" sx={{ mx: 2, my: 0.75 }} />}
                            {group[0].group ? <GatewayHeading group={group[0].group} state={folds} phone />
                                : i > 0 && <Divider component="li" sx={{ mx: 2, my: 0.5 }} />}
                            {(!group[0].group || folds.isOpen(group[0].group)) && <Box component="li" sx={{ listStyle: 'none' }}>
                                {group[0].sectionActionFor && <Typography variant="subtitle2" sx={{ px: 2.5, pt: 1, color: 'text.secondary' }}>{group[0].sectionActionFor}</Typography>}
                                {group.map((page) => page.path === '#enable-design' ? <EnableDesign key={page.path} /> : (
                                    <ListItem key={page.path} component="div" disablePadding sx={{ opacity: page.hidden ? 0.5 : 1 }}>
                                        <ListItemButton
                                            component={RouterLink}
                                            to={page.path}
                                            onClick={close}
                                            selected={page.active}
                                            aria-current={page.active ? 'page' : undefined}
                                            sx={{ minHeight: mobile.rowMin, gap: 1.5, px: 2.5, ...(editGroups && { pl: 3.5 }) }}
                                        >
                                            {page.icon && <ListItemIcon aria-hidden sx={{ minWidth: 0, color: 'text.secondary', '& svg': { fontSize: iconSize.lg } }}>{page.icon}</ListItemIcon>}
                                            <ListItemText
                                                primary={page.experimental ? <ExperimentalLabel label={page.label} /> : page.label}
                                                secondary={page.subtitle}
                                                slotProps={{ primary: { noWrap: true, sx: { fontWeight: 600 } }, secondary: { noWrap: true, sx: { fontSize: fontSizes.base } } }}
                                            />
                                            {page.active && <Check sx={{ color: 'primary.main' }} />}
                                        </ListItemButton>
                                        {editing && page.hideId && <IconButton
                                            aria-label={`${t(page.hidden ? 'scenarioOverview.showInSidebar' : 'scenarioOverview.hideFromSidebar')}: ${page.label}`}
                                            onClick={() => toggleHidden(page.hideId!)}
                                            sx={{ minWidth: mobile.tapMin, minHeight: mobile.tapMin, mr: 1.5 }}
                                        >{page.hidden ? <VisibilityOff /> : <Visibility />}</IconButton>}
                                    </ListItem>
                                ))}
                            </Box>}
                        </Fragment>
                    ))}
                </List>
            </Drawer>
        </>
    );
}
