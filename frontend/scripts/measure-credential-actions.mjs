// Measures what each action on the Credentials page costs: the API requests it
// sends, and whether the page refreshes as a whole (the content unmounts, the
// page spinner shows, the scroll position resets) or only the affected row
// changes. Runs against a mock-mode build, like measure-data-loading.mjs:
//
//   pnpm exec vite build --mode mock --outDir /path/to/dist-mock
//   pnpm exec vite preview --mode mock --outDir /path/to/dist-mock --port 45811
//   CHROME=<chrome-headless-shell> node scripts/measure-credential-actions.mjs http://localhost:45811 [action...]
//
// Requests are counted by wrapping window.fetch (MSW answers through a service
// worker, which page.route never sees); the Projects nav's own background
// reads (/api/v1/projects*) are left out. POST /api/v1/oauth/refresh has no mock,
// so the wrapper answers it.
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://localhost:45811';
const only = process.argv.slice(3);

const initScript = () => {
    window.__reqs = [];
    const original = window.fetch.bind(window);
    window.fetch = async (input, init) => {
        const url = new URL(typeof input === 'string' ? input : input.url, location.href);
        const method = (init?.method || (typeof input === 'object' && input.method) || 'GET').toUpperCase();
        if (/^\/(api|tingly)\//.test(url.pathname) && !url.pathname.startsWith('/api/v1/projects')) window.__reqs.push(`${method} ${url.pathname}`);
        if (url.pathname === '/api/v1/oauth/refresh') {
            const body = JSON.parse(init?.body || '{}');
            return new Response(JSON.stringify({
                success: true,
                message: 'Token refreshed',
                data: { provider_uuid: body.provider_uuid, access_token: 'new', refresh_token: 'new-refresh', token_type: 'Bearer', provider_type: 'claude_code', expires_at: new Date(Date.now() + 3600_000).toISOString() },
            }), { headers: { 'content-type': 'application/json' } });
        }
        return original(input, init);
    };
    // Watch for the page-wide spinner (PageLayout's PageLoading).
    window.__spinner = false;
    new MutationObserver(() => {
        if (document.querySelector('[aria-label="Loading page"]')) window.__spinner = true;
    }).observe(document, { childList: true, subtree: true });
};

const scroller = () => {
    const all = [...document.querySelectorAll('*')].filter((el) => {
        const s = getComputedStyle(el);
        return /(auto|scroll)/.test(s.overflowY) && el.scrollHeight > el.clientHeight + 50;
    });
    return all.sort((a, b) => (b.scrollHeight - b.clientHeight) - (a.scrollHeight - a.clientHeight))[0] ?? document.scrollingElement;
};

const firstRow = (page, section) => page.locator('table').nth(section === 'oauth' ? 0 : 1).locator('tbody tr').first();
const rowName = async (row) => (await row.locator('td').nth(1).innerText()).split('\n')[0].trim();
const confirmButton = (page, name) => page.getByRole('dialog').getByRole('button', { name }).last();

const actions = {
    toggle: async (page) => {
        const row = firstRow(page, 'apikey');
        await row.getByRole('switch').first().click();
    },
    proxy: async (page) => {
        const row = firstRow(page, 'apikey');
        await row.getByRole('switch').nth(1).click();
        const dialog = page.getByRole('dialog');
        if (await dialog.isVisible().catch(() => false)) {
            await dialog.getByRole('textbox').fill('http://127.0.0.1:7890');
            await confirmButton(page, /enable|turn on|use/i).click();
        }
    },
    edit: async (page) => {
        const row = firstRow(page, 'apikey');
        const name = await rowName(row);
        await page.getByRole('button', { name: `Edit ${name}` }).first().click();
        const dialog = page.getByRole('dialog');
        await dialog.waitFor();
        await dialog.getByRole('button', { name: /save|update/i }).last().click();
    },
    delete: async (page) => {
        const row = firstRow(page, 'apikey');
        const name = await rowName(row);
        await page.getByRole('button', { name: `More actions for ${name}` }).first().click();
        await page.getByRole('menuitem', { name: /delete/i }).click();
        await page.getByRole('button', { name: /^delete$/i }).last().click();
    },
    'refresh-token': async (page) => {
        const row = firstRow(page, 'oauth');
        const name = await rowName(row);
        await page.getByRole('button', { name: `More actions for ${name}` }).first().click();
        await page.getByRole('menuitem', { name: /refresh token/i }).click();
        await page.getByRole('button', { name: /^refresh$/i }).last().click();
    },
    add: async (page) => {
        await page.getByRole('button', { name: 'Connect AI' }).first().click();
        await page.getByRole('button', { name: /^Ollama:/ }).click();
        const dialog = page.getByRole('dialog').last();
        await dialog.getByPlaceholder('Your API key').fill('sk-measure');
        await dialog.getByRole('button', { name: /^connect$/i }).click();
    },
    'quota-refresh': async (page) => {
        const row = firstRow(page, 'apikey');
        const name = await rowName(row);
        await page.getByRole('button', { name: `More actions for ${name}` }).first().click();
        await page.getByRole('menuitem', { name: /refresh quota/i }).click();
    },
    'sort': async (page) => {
        await page.getByRole('button', { name: /sort by/i }).click();
        await page.getByRole('menuitem', { name: /provider/i }).click();
    },
};

const browser = await chromium.launch({ executablePath: process.env.CHROME, args: ['--no-sandbox'] });
const rows = [];
for (const [name, run] of Object.entries(actions)) {
    if (only.length && !only.includes(name)) continue;
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 700 }, locale: 'en-US' });
    await ctx.addInitScript(() => { localStorage.setItem('tingly-theme-mode', 'light'); localStorage.setItem('i18nextLng', 'en'); });
    await ctx.addInitScript(initScript);
    const page = await ctx.newPage();
    await page.goto(`${base}/credentials`, { waitUntil: 'networkidle' });
    await page.locator('table').first().waitFor({ timeout: 20_000 });
    await page.waitForTimeout(2500);
    // Mark the content, then act.
    await page.evaluate((scrollerSrc) => {
        const find = new Function(`return (${scrollerSrc})()`);
        const el = find();
        el.style.scrollBehavior = 'auto';
        window.__marked = document.querySelectorAll('table')[1] ?? document.querySelector('table');
        window.__reqs.length = 0;
        window.__spinner = false;
    }, scroller.toString());
    // Bring the row the action works on to the middle of the viewport first, so
    // the click itself doesn't scroll; any later change of scrollTop is the page's.
    await firstRow(page, name === 'refresh-token' ? 'oauth' : 'apikey').evaluate((tr) => tr.scrollIntoView({ block: 'center' }));
    await page.evaluate((scrollerSrc) => { window.__scrollBefore = new Function(`return (${scrollerSrc})()`)().scrollTop; }, scroller.toString());
    let error = '';
    try { await run(page); } catch (e) { error = String(e).split('\n')[0]; }
    await page.waitForTimeout(2500);
    const result = await page.evaluate((scrollerSrc) => {
        const el = new Function(`return (${scrollerSrc})()`)();
        return {
            requests: [...window.__reqs],
            remounted: !document.contains(window.__marked),
            spinner: window.__spinner,
            scroll: `${window.__scrollBefore}→${el.scrollTop}`,
        };
    }, scroller.toString());
    rows.push({ action: name, ...result, error });
    await ctx.close();
}
await browser.close();

for (const r of rows) {
    const counts = {};
    for (const k of r.requests) counts[k] = (counts[k] ?? 0) + 1;
    console.log(`\n## ${r.action}${r.error ? `  (ERROR: ${r.error})` : ''}`);
    console.log(`requests=${r.requests.length} remounted=${r.remounted} spinner=${r.spinner} scroll=${r.scroll}`);
    for (const [k, n] of Object.entries(counts)) console.log(`  ${n}× ${k}`);
}
