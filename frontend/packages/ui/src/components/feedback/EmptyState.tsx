import { Add } from '../../icons';
import { Box, Button, Stack, Typography } from '@mui/material';
import { type ReactNode } from 'react';
import { radius } from '../../theme/radius';
import { pageState } from '../../theme/page';
import { space } from '../../theme/space';

interface EmptyStateAction {
    label: ReactNode;
    onClick: () => void;
    icon?: ReactNode;
    variant?: 'contained' | 'outlined' | 'text';
}

export interface EmptyStateProps {
    title: ReactNode;
    description?: ReactNode;
    icon?: ReactNode;
    primaryAction?: EmptyStateAction;
    secondaryAction?: EmptyStateAction;
    compact?: boolean;
    titleHeadingLevel?: 2 | 3 | 4 | 5 | 6;
}

const EmptyState = ({
    title,
    description,
    icon,
    primaryAction,
    secondaryAction,
    compact = false,
    titleHeadingLevel = 3,
}: EmptyStateProps) => {
    const actions = [
        secondaryAction && { ...secondaryAction, defaultVariant: 'outlined' as const },
        primaryAction && { ...primaryAction, defaultVariant: 'contained' as const },
    ].filter(Boolean) as Array<EmptyStateAction & { defaultVariant: 'contained' | 'outlined' }>;

    return (
        <Box
            sx={{
                width: '100%',
                px: space.stack,
                py: compact ? pageState.emptyPy.compact : pageState.emptyPy.default,
                textAlign: 'center',
            }}
        >
            {icon && (
                <Box
                    aria-hidden="true"
                    sx={{
                        width: pageState.emptyIconTile,
                        height: pageState.emptyIconTile,
                        mx: 'auto',
                        mb: space.stack,
                        borderRadius: radius.card,
                        bgcolor: 'action.hover',
                        color: 'primary.main',
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        '& > svg': {
                            fontSize: pageState.emptyIconSize,
                        },
                    }}
                >
                    {icon}
                </Box>
            )}
            <Typography
                component={`h${titleHeadingLevel}`}
                variant={compact ? 'h6' : 'h5'}
                sx={{ fontWeight: 600 }}
            >
                {title}
            </Typography>
            {description && (
                <Typography
                    variant="body1"
                    sx={{
                        color: 'text.secondary',
                        mt: space.inline,
                        maxWidth: pageState.emptyDescriptionMaxWidth,
                        mx: 'auto',
                    }}
                >
                    {description}
                </Typography>
            )}
            {actions.length > 0 && (
                <Stack
                    direction="row"
                    spacing={space.inlineLoose}
                    sx={{
                        justifyContent: 'center',
                        flexWrap: 'wrap',
                        mt: space.section,
                    }}
                >
                    {actions.map((action, index) => (
                        <Button
                            key={index}
                            variant={action.variant ?? action.defaultVariant}
                            startIcon={action.icon === undefined ? <Add /> : action.icon}
                            onClick={action.onClick}
                        >
                            {action.label}
                        </Button>
                    ))}
                </Stack>
            )}
        </Box>
    );
};

export default EmptyState;
