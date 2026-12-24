import {cleanup, fireEvent, render, screen, within} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import type {AttachmentsComponent} from './context';
import Transcript from './Transcript';
import type {TranscriptAttachment, TranscriptEntry} from './model';
import {blockAttachments, buildTranscript} from './model';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string; count?: number}) => opts.defaultValue.replace('{{count}}', String(opts.count))})}));
afterEach(cleanup);

// The host's tiles, as a list of names with their stored paths.
const Files: AttachmentsComponent = ({items}) => (
    <ul data-testid="files">{items.map((f) => <li key={f.path} data-path={f.path}>{f.name}</li>)}</ul>
);
const upload = (name: string): TranscriptAttachment => ({name, path: `uploads/0123456789ab-${name}`, type: 'image/png', size: 120});
const read = (id: string, name: string, images = [upload(name)]): TranscriptEntry[] => [
    {kind: 'tool_use', content: 'Read', request_id: id, payload: {file_path: `/w/${name}`}, timestamp: ''},
    {kind: 'tool_result', content: '[image]', request_id: id, payload: {is_error: false, attachments: images}, timestamp: ''},
];
const bash = (id: string): TranscriptEntry[] => [
    {kind: 'tool_use', content: 'Bash', request_id: id, payload: {command: 'ls'}, timestamp: ''},
    {kind: 'tool_result', content: 'a.go', request_id: id, timestamp: ''},
];
const show = (entries: TranscriptEntry[]) => render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()} attachments={Files}/>);

describe('images a tool showed the agent', () => {
    it('shows the image under its call, without opening it', () => {
        show(read('c1', 'shot.png'));
        const tiles = screen.getByTestId('files');
        expect(within(tiles).getByText('shot.png')).toHaveAttribute('data-path', 'uploads/0123456789ab-shot.png');
    });

    it('draws nothing for a call whose result had no image', () => {
        show(bash('c1'));
        expect(screen.queryByTestId('files')).toBeNull();
    });

    it('keeps a folded run\'s images in view, each once, and moves them under their call when the run opens', () => {
        show([...bash('b1'), ...read('c1', 'one.png'), ...read('c3', 'one.png'), ...bash('b2'), ...read('c2', 'two.png')]);
        const folded = screen.getAllByTestId('files');
        expect(folded).toHaveLength(1);
        expect(within(folded[0]).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['one.png', 'two.png']);
        fireEvent.click(screen.getByText(/Read 3 files/));
        expect(screen.getAllByTestId('files').map((u) => u.textContent)).toEqual(['one.png', 'one.png', 'two.png']);
    });

    it('lets the conversation\'s preview step through them with the sent files', () => {
        const blocks = buildTranscript([
            {role: 'assistant', content: '', timestamp: '', attachments: [upload('sent.png')]},
            ...read('c1', 'shot.png'),
        ]);
        expect(blockAttachments(blocks).map((f) => f.name)).toEqual(['sent.png', 'shot.png']);
    });
});
