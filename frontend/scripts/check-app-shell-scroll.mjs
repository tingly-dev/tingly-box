#!/usr/bin/env node
// Scroll guard for the Projects screens: the app shell must be exactly the
// visible viewport, and only the regions designed to scroll (the conversation,
// the session list, the side rail, a page body) may scroll. The document
// itself must never get a scrollbar.
//
// It checks two engines' worth of behaviour:
//   1. the current browser, and
//   2. a WebView without `dvh` — reproduced faithfully by deleting the
//      `@supports (height: 100dvh)` rules, which leaves the `height: 100vh`
//      fallback. A shell declared with `100dvh` alone collapses to
//      `height: auto` there and grows with its transcript, scrolling the page.
//
//   pnpm dev:mock --port 4417 --strictPort &
//   BASE_URL=http://localhost:4417 node scripts/check-app-shell-scroll.mjs [1440x900,1280x720,390x844]
//   CHROME_PATH=/path/to/chrome  # optional; defaults to Playwright's own browser
//   SHOTS=/some/dir              # optional; saves a screenshot per screen

import { createRequire } from 'node:module';
import { mkdirSync } from 'node:fs';

const { chromium } = createRequire(import.meta.url)('playwright');
const base = process.env.BASE_URL || 'http://localhost:4417';
const sizes = (process.argv[2] || '1440x900,1280x720,390x844').split(',').map((s) => s.split('x').map(Number));
const shots = process.env.SHOTS;
if (shots) mkdirSync(shots, { recursive: true });

const SCREENS = [
    ['workspace', '/workspace'],
    ['projects', '/projects'],
    ['project', '/projects/p-latency'],
    ['project-thread', '/projects/p-latency?thread=t-cache'],
    ['folder', '/projects/folder'],
    ['im', '/projects/im'],
];

// Runs in the page; true when the document is the viewport and cannot scroll.
const measure = () => {
    const se = document.scrollingElement;
    const problems = [];
    if (se.scrollHeight > window.innerHeight + 1) problems.push(`page scrolls down (${se.scrollHeight} > ${window.innerHeight})`);
    if (se.scrollWidth > window.innerWidth + 1) problems.push(`page scrolls sideways (${se.scrollWidth} > ${window.innerWidth})`);
    window.scrollTo(0, 500);
    if (window.scrollY !== 0) problems.push(`window.scrollY moved to ${window.scrollY}`);
    window.scrollTo(0, 0);
    return problems;
};

// A WebView without `dvh` drops @supports (height: 100dvh); what remains is the
// plain `height: 100vh` declaration. Delete those rules to be that WebView.
const dropDvh = () => {
    let dropped = 0;
    for (const sheet of document.styleSheets) {
        let rules;
        try { rules = sheet.cssRules; } catch { continue; }
        for (let i = rules.length - 1; i >= 0; i--) {
            const rule = rules[i];
            if (rule.conditionText && rule.conditionText.includes('dvh')) { sheet.deleteRule(i); dropped++; }
        }
    }
    return dropped;
};

// The content itself must still scroll: with the shell fixed, some visible
// region inside it (the conversation, the thread transcript, the page body)
// has to provide the vertical scroll.
const hasInnerScroll = () => {
    for (const el of document.querySelectorAll('main *')) {
        const cs = getComputedStyle(el);
        if (cs.overflowY !== 'auto' && cs.overflowY !== 'scroll') continue;
        const rect = el.getBoundingClientRect();
        if (rect.width <= 1 || rect.height <= 1 || cs.visibility === 'hidden') continue;
        if (el.scrollHeight > el.clientHeight + 1) return true;
    }
    return false;
};

const settled = async (page) => {
    for (let i = 0; i < 40 && (await page.locator('[role=progressbar]').count()) > 0; i++) await page.waitForTimeout(300);
    await page.waitForTimeout(1000);
};

const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH || undefined, args: ['--no-sandbox', '--disable-dev-shm-usage'] });
let failures = 0;
for (const [width, height] of sizes) {
    // A phone-sized viewport exercises the phone shell too (desktop shell is
    // still valid at that size, so both are checked).
    for (const shell of width <= 500 ? ['desktop', 'mobile'] : ['desktop']) {
        const ctx = await browser.newContext({ viewport: { width, height }, isMobile: shell === 'mobile', hasTouch: shell === 'mobile' });
        await ctx.addInitScript((sh) => {
            localStorage.setItem('user_auth_token', 'mock-token-for-screenshots');
            localStorage.setItem('i18nextLng', 'en');
            localStorage.setItem('ui.shell', sh);
            localStorage.setItem('layout.activeActivity', 'projects');
            localStorage.setItem('tingly-project.workspace.imHintDone', '1');
            for (const k of ['agentVisibilityTip', 'workspaceTip', 'powerUpsTip', 'teamPowerTip']) localStorage.setItem(`layout.${k}.dismissed`, '1');
        }, shell);
        const page = await ctx.newPage();
        for (const [name, path] of SCREENS) {
            const key = `${width}x${height} ${shell} ${name}`;
            try {
                await page.goto(`${base}${path}${path.includes('?') ? '&' : '?'}mockOnboarding=off`, { waitUntil: 'networkidle', timeout: 30000 });
                await settled(page);

                const normal = await page.evaluate(measure);
                if (name === 'project' && !(await page.evaluate(hasInnerScroll))) normal.push('the conversation did not scroll inside the shell');

                if (shots) await page.screenshot({ path: `${shots}/${width}x${height}-${shell}-${name}.png` });

                await page.evaluate(dropDvh);
                await page.waitForTimeout(200);
                const noDvh = await page.evaluate(measure);

                for (const p of [...new Set([...normal.map((x) => `[now] ${x}`), ...noDvh.map((x) => `[no-dvh] ${x}`)])]) {
                    console.log(`FAIL ${key}: ${p}`);
                    failures++;
                }
            } catch (e) {
                console.log(`FAIL ${key}: ${String(e).split('\n')[0]}`);
                failures++;
            }
        }
        await ctx.close();
    }
}
await browser.close();
console.log(failures ? `${failures} scroll problem(s)` : 'no page-level scrolling: the shell holds, inner regions scroll');
process.exit(failures ? 1 : 0);
