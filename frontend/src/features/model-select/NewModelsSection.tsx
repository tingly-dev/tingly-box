import { Close as CloseIcon } from '@/components/icons';
import { Box, Divider, IconButton, Typography } from '@mui/material';
import type { Provider } from '@/types/provider';
import ModelCard from './ModelCard';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';

export interface NewModelsSectionProps {
    provider: Provider;
    newModels: string[];
    selectedModel?: string;
    // Overrides selectedModel when several models can be selected at once.
    isModelSelected?: (model: string) => boolean;
    onModelSelect: (model: string) => void;
    onDismiss: () => void;
    columns: number;
}

export function NewModelsSection({
    provider,
    newModels,
    selectedModel,
    isModelSelected,
    onModelSelect,
    onDismiss,
    columns,
}: NewModelsSectionProps) {
    if (newModels.length === 0) {
        return null;
    }

    return (
        <Box>
            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', mb: 1 }}>
                <Typography variant="subtitle2" sx={{ fontWeight: 600 }}>
                    New Models
                </Typography>
                <IconButton
                    size="small"
                    onClick={onDismiss}
                    sx={{ p: iconButtonPadding.compact }}
                    title="Dismiss new models"
                >
                    <CloseIcon fontSize="small" />
                </IconButton>
            </Box>
            <Box sx={{ display: 'grid', gridTemplateColumns: `repeat(${columns}, 1fr)`, gap: 0.75 }}>
                {newModels.map((model) => (
                    <ModelCard
                        key={`${provider.uuid}:${model}`}
                        model={model}
                        isSelected={isModelSelected ? isModelSelected(model) : selectedModel === model}
                        onClick={() => onModelSelect(model)}
                        variant="standard"
                        showNewBadge
                        provider={provider}
                    />
                ))}
            </Box>
            <Divider sx={{ mt: 2 }} />
        </Box>
    );
}

export default NewModelsSection;
