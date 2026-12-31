import { createRoot } from 'react-dom/client';
import { CssBaseline, ThemeProvider, Box } from '@mui/material';
import createAppTheme from '@tingly/ui/theme';
import i18n from './i18n';
import { Transcript, buildTranscript, type TranscriptEntry } from '@tingly/transcript';

void i18n.changeLanguage(new URLSearchParams(location.search).get('lang') ?? 'en');
const at = (m: number) => new Date(Date.UTC(2026, 11, 31, 8, m)).toISOString();
const entries = [
    { role: 'user', content: 'Make the title shorter and bold.', timestamp: at(0) },
    { kind: 'tool_use', content: 'Read', request_id: 't1', payload: { file_path: 'canvas.json' }, timestamp: at(1) },
    { kind: 'tool_result', content: '{…}', request_id: 't1', timestamp: at(1) },
    { role: 'user', content: 'Also round the buttons.', pending: false, delivery: 'read', timestamp: at(2) },
    { kind: 'tool_use', content: 'Edit', request_id: 't2', payload: { file_path: 'Main.dc.html' }, timestamp: at(2) },
    { kind: 'tool_result', content: 'ok', request_id: 't2', timestamp: at(3) },
    { role: 'assistant', content: 'The title is shorter and bold; buttons now have 8px corners.', timestamp: at(3) },
    { kind: 'command', content: 'clear', payload: { name: 'clear', state: 'ok' }, timestamp: at(5) },
    { role: 'user', content: 'Check the mobile layout.', timestamp: at(6) },
    { role: 'user', content: 'And the dark theme.', delivery: 'queued', timestamp: at(7) },
    { role: 'user', content: 'Then export a PNG.', delivery: 'failed', timestamp: at(7) },
] as TranscriptEntry[];

createRoot(document.getElementById('root')!).render(
    <ThemeProvider theme={createAppTheme('light')}>
        <CssBaseline />
        <Box sx={{ width: 560, p: 3, bgcolor: 'background.paper' }}>
            <Transcript blocks={buildTranscript(entries)} working={false} onRespond={async () => true} />
        </Box>
    </ThemeProvider>,
);
