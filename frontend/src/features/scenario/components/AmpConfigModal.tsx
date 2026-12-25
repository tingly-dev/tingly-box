import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Link, Stack, Typography } from '@mui/material';
import React from 'react';
import { Trans, useTranslation } from 'react-i18next';
import { useScenarioPageModal } from '@/features/scenario/ScenarioPageContext';
import { CopyUrlKeyButtons } from './config/CopyUrlKeyButtons';
import { InstructionSteps } from './config/InstructionSteps';
import { looksUnreachableFromCloud } from './config/publicUrl';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

interface AmpConfigModalProps {
    open: boolean;
    onClose: () => void;
    baseUrl: string;
    copyToClipboard: (text: string, label: string) => Promise<void>;
}

const AMP_MODEL_ROUTING_DOCS = 'https://ampcode.com/docs/customize/model-routing';

const tags = { strong: <strong />, code: <code /> };

// Amp runs the model on its own servers ("thread actors"); the amp CLI on the
// user's machine never calls a model endpoint, so Tingly Box cannot route Amp
// locally. The only way in is Amp's Model Routing → Custom URL, which Amp's
// servers call — the URL must be public HTTPS, like Cursor. See .design/amp.md.
const AmpConfigModal: React.FC<AmpConfigModalProps> = ({ open, onClose, baseUrl, copyToClipboard }) => {
    const { t } = useTranslation();
    const { token } = useScenarioPageModal();
    const url = `${baseUrl}/tingly/amp`;
    const unreachable = looksUnreachableFromCloud(baseUrl);
    return (
        <Dialog
            open={open}
            onClose={onClose}
            maxWidth="sm"
            fullWidth
            slotProps={{ paper: { sx: { borderRadius: radius.card } } }}
        >
            <DialogTitle sx={{ pb: 1 }}>
                <Typography variant="h6" sx={{ fontWeight: 600 }}>{t('ampConfig.title')}</Typography>
                <Typography variant="body2" sx={{ color: 'text.secondary' }}>{t('ampConfig.subtitle')}</Typography>
            </DialogTitle>
            <DialogContent sx={{ pt: 1 }}>
                <Stack spacing={2}>
                    <Alert severity={unreachable ? 'warning' : 'info'} variant="outlined">
                        <Trans i18nKey="ampConfig.cloudNote" components={tags} />{' '}
                        <Trans i18nKey={unreachable ? 'ampConfig.unreachable' : 'ampConfig.reachable'} components={tags} />
                    </Alert>
                    <InstructionSteps
                        steps={[
                            <><strong>1.</strong> <Trans i18nKey="ampConfig.step1" components={tags} /></>,
                            <><strong>2.</strong> <Trans i18nKey="ampConfig.step2" components={tags} /></>,
                            <><strong>3.</strong> {t('ampConfig.step3')}</>,
                        ]}
                        values={
                            <>
                                <Typography variant="subtitle2" sx={{ fontFamily: fontMono }}>
                                    {t('ampConfig.baseUrl')}: <strong>{url}</strong>
                                </Typography>
                                <Typography variant="subtitle2" sx={{ fontFamily: fontMono }}>
                                    {t('ampConfig.format')}: <strong>{t('ampConfig.formatValue')}</strong>
                                </Typography>
                                <Typography variant="subtitle2" sx={{ fontFamily: fontMono }}>
                                    {t('ampConfig.apiKey')}: <strong>{token.slice(0, 16)}...</strong>
                                </Typography>
                            </>
                        }
                        trailingStep={<><strong>4.</strong> <Trans i18nKey="ampConfig.step4" components={tags} /></>}
                    />
                    <CopyUrlKeyButtons url={url} token={token} copyToClipboard={copyToClipboard} />
                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>{t('ampConfig.modelsNote')}</Typography>
                    <Typography variant="caption" sx={{ color: 'text.secondary' }}>{t('ampConfig.migrateNote')}</Typography>
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2, pt: 1, justifyContent: 'space-between' }}>
                <Link href={AMP_MODEL_ROUTING_DOCS} target="_blank" rel="noopener noreferrer" variant="body2">
                    {t('ampConfig.viewDocs')}
                </Link>
                <Button onClick={onClose} variant="contained">{t('ampConfig.done')}</Button>
            </DialogActions>
        </Dialog>
    );
};

export default AmpConfigModal;
