// The markdown engines and the highlighter are lazy chunks (components/Markdown,
// transcript/Markdown). Loading them before a file's tests render keeps the
// components synchronous, as they are on a page that preloads them. In
// beforeAll, not at import: by then the test file's vi.mock calls are in
// place, so the lazy modules load against its mocks (clipboard, i18n).
import { beforeAll } from 'vitest';

beforeAll(async () => {
    const preload = async (load: () => Promise<{ preloadMarkdown: () => Promise<unknown> }>) => {
        try {
            await (await load()).preloadMarkdown();
        } catch {
            // The file mocks the module away; nothing of it to load.
        }
    };
    await Promise.all([preload(() => import('../components/Markdown')), preload(() => import('@tingly/transcript/Markdown'))]);
});
