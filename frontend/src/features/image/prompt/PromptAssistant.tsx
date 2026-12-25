import { createContext, lazy, Suspense, useContext, useState } from 'react';
import { Box, CircularProgress, Dialog, IconButton, Stack, Tab, Tabs, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Close } from '@/components/icons';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';

const IdeaPage = lazy(() => import('@/features/image/IdeaToPromptPage'));
const PicturePage = lazy(() => import('@/features/image/ImageToPromptPage'));

type Mode = 'idea' | 'picture';
interface Editing {
    description: string;
    picture?: { src: string; name: string };
    append: (text: string) => void;
    replace: (text: string) => void;
    close: () => void;
}
const Editor = createContext<(Editing & { switchMode: (mode: Mode) => void }) | null>(null);
export const usePromptEditor = () => useContext(Editor);

// The same two tools are available standalone (deep links) and over a drawing.
// Only an embedded assistant can change a drawing, and only by explicit action.
export function AssistantTabs({ mode }: { mode: Mode }) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const editor = usePromptEditor();
    return (
        <Tabs value={mode} aria-label={t('imageProfile.assistant')} onChange={(_, next: Mode) => {
            if (editor) editor.switchMode(next);
            else navigate(next === 'idea' ? '/image/idea-to-prompt' : '/image/to-prompt');
        }}>
            <Tab value="idea" label={t('ideaPrompt.title')} />
            <Tab value="picture" label={t('imagePrompt.title')} />
        </Tabs>
    );
}

export function PromptAssistant(props: Editing) {
    const { t } = useTranslation();
    const phone = usePhoneShell();
    const [mode, switchMode] = useState<Mode>(props.picture ? 'picture' : 'idea');
    const [visitedBoth, setVisitedBoth] = useState(false);
    return (
        <Dialog open fullWidth fullScreen={phone} maxWidth="lg" onClose={props.close} aria-label={t('imageProfile.assistant')}>
            <Stack direction="row" sx={{ px: 2, py: 1, alignItems: 'center', justifyContent: 'space-between' }}>
                <Typography variant="subtitle1">{t('imageProfile.assistant')}</Typography>
                <IconButton onClick={props.close} aria-label={t('common.close')}><Close /></IconButton>
            </Stack>
            <Editor.Provider value={{ ...props, switchMode: next => { setVisitedBoth(true); switchMode(next); } }}>
                <Box sx={{ overflow: 'auto', px: 2, pb: 2, height: '75vh' }}>
                    <Suspense fallback={<CircularProgress />}>
                        {(mode === 'idea' || visitedBoth) && <Box hidden={mode !== 'idea'} sx={{ height: '100%' }}><IdeaPage /></Box>}
                        {(mode === 'picture' || visitedBoth) && <Box hidden={mode !== 'picture'} sx={{ height: '100%' }}><PicturePage /></Box>}
                    </Suspense>
                </Box>
            </Editor.Provider>
        </Dialog>
    );
}
