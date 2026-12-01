import { Check as IconCheck } from '@/components/icons';
import {
    ListItemText,
    Menu,
    MenuItem,
    Tooltip,
    Typography,
} from '@mui/material';
import React, { useState } from 'react';
import ModelSelectDialog from '../ModelSelectDialog';
import type { ProviderSelectTabOption } from '../ModelSelectDialog';
import type { Provider } from '@/types/provider';
import PluginButton from './PluginButton';
import { ModelPickerDialog } from '@/components/model-select/ModelPickerDialog';

export interface VisionService {
    provider: string;
    model: string;
}

interface VisionProxyControlProps {
    value: VisionService | null;
    providers: Provider[];
    disabled?: boolean;
    onChange: (service: VisionService | null) => void;
    /** Drop the "Vision Proxy:" prefix where a row label already names it. */
    hideName?: boolean;
}

const VisionProxyControl: React.FC<VisionProxyControlProps> = ({ value, providers, disabled, onChange, hideName = false }) => {
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [pickerOpen, setPickerOpen] = useState(false);

    const providerName = (uuid: string) => providers.find(p => p.uuid === uuid)?.name || uuid;
    const isEnabled = !!value;
    const label = isEnabled ? value!.model : 'Off';
    const tooltip = isEnabled
        ? `Vision Proxy: images described by ${providerName(value!.provider)} / ${value!.model}`
        : 'Vision Proxy: describe images via a vision-capable model so text-only downstreams can read them';

    return (
        <>
            <Tooltip title={tooltip} placement="right" arrow>
                <PluginButton
                    active={isEnabled}
                    disabled={disabled}
                    onClick={(e) => !disabled && setAnchor(e.currentTarget)}
                >
                    {hideName ? label : `Vision Proxy: ${label}`}
                </PluginButton>
            </Tooltip>
            <Menu
                anchorEl={anchor}
                open={Boolean(anchor)}
                onClose={() => setAnchor(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
            >
                <MenuItem
                    selected={!isEnabled}
                    onClick={() => { setAnchor(null); if (isEnabled) onChange(null); }}
                >
                    <ListItemText primary="Off" slotProps={{ primary: { variant: 'body2' } }} />
                    {!isEnabled && <IconCheck sx={{ fontSize: 16 }} />}
                </MenuItem>
                <MenuItem
                    selected={isEnabled}
                    onClick={() => { setAnchor(null); setPickerOpen(true); }}
                >
                    <ListItemText
                        primary={isEnabled ? `On — ${value!.model}` : 'On — pick a model…'}
                        secondary={isEnabled ? providerName(value!.provider) : 'Choose a vision-capable model'}
                        slotProps={{ primary: { variant: 'body2' }, secondary: { variant: 'caption' } }}
                    />
                    {isEnabled && <IconCheck sx={{ fontSize: 16 }} />}
                </MenuItem>
            </Menu>
            <ModelPickerDialog
                open={pickerOpen}
                onClose={() => setPickerOpen(false)}
                title={<Typography variant="h6" component="span">Pick Vision Proxy Model</Typography>}
            >
                    <ModelSelectDialog
                        providers={providers}
                        selectedProvider={value?.provider}
                        selectedModel={value?.model}
                        onSelected={async (option: ProviderSelectTabOption) => {
                            onChange({ provider: option.provider.uuid, model: option.model });
                            setPickerOpen(false);
                        }}
                        onSelectionClear={async () => {
                            onChange(null);
                            setPickerOpen(false);
                        }}
                    />
            </ModelPickerDialog>
        </>
    );
};

export default VisionProxyControl;
