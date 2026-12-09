import { useState } from 'react';
import { ButtonBase, Divider, Menu, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceItem } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { folderName } from '../../utils/format';
import { composerPickerLabelSx, composerPickerSx } from '../composerPicker';
import { Add, ExpandMore, FolderOpen } from '../icons';

interface Props {
    value: string;
    onChange: (path: string) => void;
    /** The known folders' paths. */
    folders: string[];
    /** Shows "New Workdir" at the end of the list. */
    onAddFolder?: () => void;
    disabled?: boolean;
}

/**
 * The first picker in a new session's message box: the folder it works in,
 * named by its folder name (the full path on hover and in the list). Pick a
 * known folder, or "New Workdir" for the same dialog the sidebar and the
 * Workdirs page open (one way to add a folder everywhere, not a path box here).
 */
export function FolderPicker({ value, onChange, folders, onAddFolder, disabled }: Props) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const close = () => setAnchor(null);
    const pick = (path: string) => {
        if (!disabled) onChange(path);
        close();
    };
    const label = value ? folderName(value) : t('session.chooseFolder');

    return (
        <>
            <ButtonBase
                disabled={disabled}
                onClick={(e) => setAnchor(e.currentTarget)}
                title={value || undefined}
                aria-label={`${t('session.folder')}: ${label}`}
                aria-haspopup="menu"
                sx={{ ...composerPickerSx, display: 'inline-flex', alignItems: 'center', gap: 0.5, py: { xs: 0.75, md: 0.5 }, color: value ? 'text.primary' : 'text.secondary', fontWeight: 500 }}
            >
                <FolderOpen />
                <Typography noWrap sx={{ ...composerPickerLabelSx, fontWeight: 'inherit', maxWidth: 220 }}>{label}</Typography>
                <ExpandMore sx={{ fontSize: '16px !important' }} />
            </ButtonBase>
            <Menu
                anchorEl={anchor}
                open={!!anchor && !disabled}
                onClose={close}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
                slotProps={{ paper: { sx: { minWidth: 300, maxWidth: 440 } } }}
            >
                {folders.map((path) => (
                    <MenuChoiceItem key={path} selected={path === value} onClick={() => pick(path)}
                        label={folderName(path)}
                        description={path}
                        labelSx={{ fontSize: fontSizes.md }}
                        descriptionSx={{ fontFamily: fontMono, fontSize: fontSizes.micro }} />
                ))}
                {folders.length > 0 && <Divider />}
                {onAddFolder && (
                    <MenuChoiceItem onClick={() => { close(); onAddFolder(); }}
                        icon={<Add fontSize="small" />}
                        label={t('workdir.add')}
                        labelSx={{ fontSize: fontSizes.md }} />
                )}
            </Menu>
        </>
    );
}
