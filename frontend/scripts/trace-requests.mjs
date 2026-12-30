// Prints who sent each matching API request on a page (the JS stack CDP
// records as its initiator), to find duplicate and N+1 reads. Run against a
// real server with an unminified UI (`pnpm build:dev`), isolated HOME:
//
//   CHROME=… TOKEN=tb-user-… MATCH='/api/v1/projects' node scripts/trace-requests.mjs http://localhost:27461 /projects/folder?path=… [/next/path…]
//
// Later paths are opened by client-side navigation, as a sidebar click does.
import { chromium } from 'playwright';

const [base, first, ...next] = process.argv.slice(2);
const match = new RegExp(process.env.MATCH ?? '/api/');
const browser = await chromium.launch({ executablePath: process.env.CHROME, args: ['--no-sandbox'] });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
await ctx.addInitScript((token) => {
    localStorage.setItem('user_auth_token', token);
    localStorage.setItem('i18nextLng', 'en');
}, process.env.TOKEN);
const page = await ctx.newPage();
const cdp = await ctx.newCDPSession(page);
await cdp.send('Network.enable');
// Async stacks: fetch is sent after an await in projectsFetch.
await cdp.send('Debugger.enable');
await cdp.send('Debugger.setAsyncCallStackDepth', { maxDepth: 32 });
const frames = (st) => {
    const out = [];
    for (let s = st; s; s = s.parent) {
        for (const f of s.callFrames) {
            if (/node_modules|react-dom|scheduler/.test(f.url) || /^(projectsFetch|fetch|coalesced\w*|apiFetch|unwrap)$/.test(f.functionName)) continue;
            out.push(`${f.functionName || '(anon)'}@${f.url.split('/').pop()}:${f.lineNumber + 1}`);
        }
    }
    return out.slice(0, Number(process.env.DEPTH ?? 6)).join(' < ');
};
let phase = first;
const t0 = Date.now();
cdp.on('Network.requestWillBeSent', (e) => {
    const u = new URL(e.request.url);
    if (!match.test(u.pathname + u.search)) return;
    console.log(`[${phase.slice(0, 30)}] +${Date.now() - t0}ms ${e.request.method} ${u.pathname}${u.search.slice(0, 50)}\n    ${frames(e.initiator.stack)}`);
});
await page.goto(base + first, { waitUntil: 'domcontentloaded' });
await page.waitForTimeout(Number(process.env.WAIT ?? 6000));
for (const p of next) {
    phase = p;
    await page.evaluate((x) => { history.pushState({}, '', x); dispatchEvent(new PopStateEvent('popstate')); }, p);
    await page.waitForTimeout(Number(process.env.WAIT ?? 6000));
}
await browser.close();
