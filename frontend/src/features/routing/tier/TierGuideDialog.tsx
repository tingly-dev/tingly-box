import {
    Box,
    Button,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    IconButton,
    Paper,
    Step,
    StepLabel,
    Stepper,
    Typography,
    useMediaQuery,
    useTheme,
} from '@mui/material';
import { Close as CloseIcon } from '@/components/icons';
import React, { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { TIER_GUIDE_STEPS } from './diagrams';
import { StaticGraphViewer } from './StaticGraphViewer';
import { GuideLanguageToggle } from './GuideLanguageToggle';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { overlay } from '@tingly/ui/theme/overlay';
import { space } from '@tingly/ui/theme/space';
import { buttonMinWidth } from '@tingly/ui/theme/buttons';

export interface TierGuideDialogProps {
    open: boolean;
    onClose: () => void;
    initialStep?: number;
}

export const TierGuideDialog: React.FC<TierGuideDialogProps> = ({
    open,
    onClose,
    initialStep = 0,
}) => {
    const { t } = useTranslation();
    const theme = useTheme();
    const fullScreen = useMediaQuery(theme.breakpoints.down('sm'));
    const [activeStep, setActiveStep] = React.useState(initialStep);
    const maxSteps = TIER_GUIDE_STEPS.length;
    const currentStep = TIER_GUIDE_STEPS[activeStep];
    const triggerRef = useRef<HTMLElement | null>(null);

    // Store trigger element for focus restoration
    React.useEffect(() => {
        if (open && !triggerRef.current) {
            triggerRef.current = document.activeElement as HTMLElement;
        }
        return () => {
            triggerRef.current = null;
        };
    }, [open]);

    const handleClose = React.useCallback(() => {
        setActiveStep(0);
        onClose();
        // Restore focus to trigger element
        if (triggerRef.current) {
            triggerRef.current.focus();
        }
    }, [onClose]);

    // Handle keyboard escape
    React.useEffect(() => {
        if (!open) return;
        const handleEscape = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                handleClose();
            }
        };
        document.addEventListener('keydown', handleEscape);
        return () => document.removeEventListener('keydown', handleEscape);
    }, [handleClose, open]);

    const handleNext = () => {
        if (activeStep < maxSteps - 1) {
            setActiveStep(activeStep + 1);
        } else {
            handleClose();
        }
    };

    const handleBack = () => {
        setActiveStep(Math.max(0, activeStep - 1));
    };

    const handleStepChange = (step: number) => {
        setActiveStep(step);
    };

    const handleKeyDown = (e: React.KeyboardEvent) => {
        if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            handleNext();
        }
    };

    return (
        <Dialog
            open={open}
            onClose={handleClose}
            fullScreen={fullScreen}
            maxWidth="lg"
            aria-labelledby="tier-guide-dialog-title"
            aria-describedby="tier-guide-dialog-description"
            onKeyDown={handleKeyDown}
            slotProps={{
                paper: {
                    sx: {
                        borderRadius: fullScreen ? 0 : 2,
                        maxHeight: '90vh',
                        width: fullScreen ? '100%' : '90vw',
                        maxWidth: fullScreen ? '100vw' : '900px',
                    }
                }
            }}
        >
            <DialogTitle id="tier-guide-dialog-title" sx={{ display: 'flex', alignItems: 'flex-start', gap: 2, pr: 8 }}>
                <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Typography variant="h6" component="div">
                        {t(`rule.tier.guide.steps.${activeStep + 1}.title`)}
                    </Typography>
                    <Typography variant="caption" sx={{
                        color: "text.secondary"
                    }}>
                        {t('rule.tier.guide.subtitle', { defaultValue: 'Step {{current}} of {{total}}', current: activeStep + 1, total: maxSteps })}
                    </Typography>
                </Box>
                <Box sx={{ pt: 0.5 }}>
                    <GuideLanguageToggle />
                </Box>
            </DialogTitle>
            <IconButton
                aria-label={t('common.close', { defaultValue: 'Close' })}
                onClick={handleClose}
                sx={{
                    position: 'absolute',
                    right: 8,
                    top: 8,
                    color: (theme) => theme.palette.grey[500],
                }}
            >
                <CloseIcon />
            </IconButton>
            <DialogContent id="tier-guide-dialog-description" dividers sx={{ p: 0 }}>
                <Box sx={{ display: 'flex', flexDirection: { xs: 'column', sm: 'row' }, height: '100%' }}>
                    {/* Left side: step navigation rail */}
                    <Box sx={{
                        width: { xs: '100%', sm: 240 },
                        py: { xs: 2, sm: 3 },
                        px: { xs: 2, sm: 3 },
                        display: 'flex',
                        flexDirection: { xs: 'row', sm: 'column' },
                        alignItems: { xs: 'center', sm: 'stretch' },
                        overflowX: { xs: 'auto', sm: 'visible' },
                        flexShrink: 0,
                        bgcolor: 'background.default',
                        borderRight: { xs: 'none', sm: '1px solid' },
                        borderBottom: { xs: '1px solid', sm: 'none' },
                        borderColor: { xs: 'divider', sm: 'divider' },
                    }}>
                        <Stepper
                            activeStep={activeStep}
                            orientation={fullScreen ? 'horizontal' : 'vertical'}
                            sx={{
                                '& .MuiStepLabel-root': {
                                    cursor: 'pointer',
                                },
                                '& .Mui-completed,& .Mui-active': {
                                    '& .MuiStepLabel-iconContainer': {
                                        color: 'primary.main',
                                    },
                                },
                            }}
                        >
                            {TIER_GUIDE_STEPS.map((step, index) => (
                                <Step key={index} onClick={() => handleStepChange(index)}>
                                    <StepLabel>
                                        {fullScreen ? '' : t(step.title, { defaultValue: `Step ${index + 1}` })}
                                    </StepLabel>
                                </Step>
                            ))}
                        </Stepper>
                    </Box>

                    {/* Right side: Content */}
                    <Box sx={{
                        flex: 1,
                        display: 'flex',
                        flexDirection: 'column',
                        minWidth: 0,
                        py: { xs: 2, sm: 3 },
                        px: { xs: 2, sm: 4 },
                    }}>
                        {/* Explanation Text */}
                        <Box sx={{ mb: 2.5 }}>
                            <Typography variant="body1" sx={{ lineHeight: 1.8 }}>
                                {t(currentStep.content, { defaultValue: currentStep.content })}
                            </Typography>

                            {/* Annotations */}
                            {currentStep.annotations && currentStep.annotations.length > 0 && (
                                <Box sx={{ mt: 2, display: 'flex', flexWrap: 'wrap', gap: 1 }}>
                                    {currentStep.annotations.map((annotation, idx) => (
                                        <Paper
                                            key={idx}
                                            variant="outlined"
                                            sx={{
                                                p: 1.5,
                                                bgcolor: 'action.hover',
                                                borderRadius: radius.row,
                                                flex: '1 1 45%',
                                            }}
                                        >
                                            <Typography variant="caption" color="primary" sx={{ fontWeight: 600, display: 'block', mb: 0.5 }}>
                                                {t(annotation.text, { defaultValue: annotation.text })}
                                            </Typography>
                                        </Paper>
                                    ))}
                                </Box>
                            )}
                        </Box>

                        {/* Static Graph Diagram */}
                        <Box sx={{
                            bgcolor: 'background.default',
                            p: space.panel,
                            display: 'flex',
                            flexDirection: 'column',
                            alignItems: 'center',
                            minHeight: 280,
                            maxHeight: 400,
                            overflow: 'auto',
                            borderRadius: radius.row,
                            border: '1px solid',
                            borderColor: 'divider',
                            position: 'relative',
                        }}>
                            <Box sx={{ width: '100%', maxWidth: 700 }}>
                                <StaticGraphViewer
                                    scenario={currentStep.diagram}
                                    interactive={true}
                                />
                            </Box>
                            {/* Hover hint */}
                            <Box sx={{
                                position: 'absolute',
                                bottom: 8,
                                right: 8,
                                bgcolor: overlay.badge,
                                color: overlay.badgeInk,
                                px: 1.5,
                                py: 0.5,
                                borderRadius: radius.row,
                                fontSize: fontSizes.sm,
                                opacity: 0.8,
                            }}>
                                💡 {t('rule.tier.guide.hoverHint', { defaultValue: 'Hover over a node in the diagram to see its actions' })}
                            </Box>
                        </Box>
                    </Box>
                </Box>
            </DialogContent>
            <DialogActions sx={{ justifyContent: 'flex-end', gap: 1.5, px: { xs: 2, sm: 3 }, py: 2 }}>
                <Button
                    disabled={activeStep === 0}
                    onClick={handleBack}
                    variant="outlined"
                    size="small"
                    sx={{ minWidth: buttonMinWidth }}
                >
                    {t('rule.tier.guide.previous', { defaultValue: 'Previous' })}
                </Button>
                <Button
                    onClick={handleNext}
                    variant="contained"
                    size="small"
                    sx={{ minWidth: buttonMinWidth }}
                >
                    {activeStep === maxSteps - 1
                        ? t('rule.tier.guide.gotIt', { defaultValue: 'Got it!' })
                        : t('rule.tier.guide.next', { defaultValue: 'Next' })
                    }
                </Button>
            </DialogActions>
        </Dialog>
    );
};

export default TierGuideDialog;
