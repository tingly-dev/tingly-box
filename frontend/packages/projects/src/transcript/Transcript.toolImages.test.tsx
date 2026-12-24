import {cleanup, fireEvent, render, screen, within} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import type {AttachmentsComponent} from './context';
import Transcript from './Transcript';
import type {ToolImage, TranscriptEntry} from './model';
import {buildTranscript, toolImageFiles} from './model';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string; count?: number}) => opts.defaultValue.replace('{{count}}', String(opts.count))})}));
afterEach(cleanup);

// The host's tiles, as a list: which kind it was asked for, and each file's name and stored path.
const Files: AttachmentsComponent = ({items, tool}) => (
    <ul data-testid={tool ? 'tool-images' : 'files'}>{items.map((f) => <li key={f.path} data-path={f.path}>{f.name}</li>)}</ul>
);
const HASH = 'a'.repeat(64);
const read = (id: string, path: string, images: ToolImage[] = [{name: `${HASH}.png`, type: 'image/png', size: 120, width: 40, height: 30}]): TranscriptEntry[] => [
    {kind: 'tool_use', content: 'Read', request_id: id, payload: {file_path: path}, timestamp: ''},
    {kind: 'tool_result', content: '[image]', request_id: id, payload: {is_error: false, images}, timestamp: ''},
];
const bash = (id: string): TranscriptEntry[] => [
    {kind: 'tool_use', content: 'Bash', request_id: id, payload: {command: 'ls'}, timestamp: ''},
    {kind: 'tool_result', content: 'a.go', request_id: id, timestamp: ''},
];
const show = (entries: TranscriptEntry[]) => render(<Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()} attachments={Files}/>);

describe('images a tool showed the agent', () => {
    it('names a read image by the file it read, and keeps the stored name as its path', () => {
        expect(toolImageFiles({input: {file_path: '/w/shots/home page.png'}, images: [{name: `${HASH}.png`, type: 'image/png', size: 1}]}))
            .toEqual([{name: 'home page.png', path: `${HASH}.png`, type: 'image/png', size: 1}]);
        // Several images, or a call with no image path (a screenshot tool), are numbered.
        expect(toolImageFiles({input: {url: 'http://x'}, images: [{name: `${HASH}.jpg`, type: 'image/jpeg', size: 1}, {name: `${'b'.repeat(64)}.png`, type: 'image/png', size: 1}]}).map((f) => f.name))
            .toEqual(['image-1.jpg', 'image-2.png']);
        expect(toolImageFiles({input: {}, images: undefined})).toEqual([]);
    });

    it('shows the image under its call, without opening it', () => {
        show(read('c1', '/w/shot.png'));
        const tiles = screen.getByTestId('tool-images');
        expect(within(tiles).getByText('shot.png')).toHaveAttribute('data-path', `${HASH}.png`);
        expect(screen.queryByTestId('files')).toBeNull();
    });

    it('draws nothing for a call whose result had no image', () => {
        show(bash('c1'));
        expect(screen.queryByTestId('tool-images')).toBeNull();
    });

    it('keeps a folded run\'s images in view, and moves them under their call when the run opens', () => {
        show([...bash('b1'), ...read('c1', '/w/one.png'), ...bash('b2'), ...read('c2', '/w/two.png', [{name: `${'c'.repeat(64)}.png`, type: 'image/png', size: 1}])]);
        const folded = screen.getAllByTestId('tool-images');
        expect(folded).toHaveLength(1);
        expect(within(folded[0]).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['one.png', 'two.png']);
        fireEvent.click(screen.getByText(/Read 2 files/));
        expect(screen.getAllByTestId('tool-images').map((u) => u.textContent)).toEqual(['one.png', 'two.png']);
    });
});
