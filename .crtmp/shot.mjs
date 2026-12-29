import { createRequire } from 'module';
const { chromium } = createRequire('file://' + process.cwd() + '/')('playwright');
const OUT = process.argv[2];
const b = await chromium.launch({ executablePath: process.env.HOME + '/.cache/ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-linux64/chrome-headless-shell', args: ['--no-sandbox','--disable-dev-shm-usage'] });
const pages = { 'claude-code': '/agent/claude_code', team: '/agent/team', 'team-keys': '/agent/team/keys' };
for (const [vp, size] of Object.entries({ desktop: { width: 1440, height: 900 }, phone: { width: 390, height: 844 } })) {
  const ctx = await b.newContext({ viewport: size, locale: 'en-US', isMobile: vp === 'phone', hasTouch: vp==='phone' });
  await ctx.addInitScript((isPhone) => { localStorage.setItem('user_auth_token','mock-token-for-screenshots'); localStorage.setItem('tingly-theme-mode','light'); if (isPhone) localStorage.setItem('ui.shell','mobile'); localStorage.setItem('team-keys-overview-expanded','true');
    for (const k of ['layout.agentVisibilityTip.dismissed','layout.workspaceTip.dismissed','layout.powerUpsTip.dismissed','layout.teamPowerTip.dismissed']) localStorage.setItem(k,'1'); }, vp==='phone');
  const page = await ctx.newPage();
  page.on('pageerror', e => console.log('ERR', e.message));
  for (const [n, p] of Object.entries(pages)) {
    await page.goto('http://localhost:3317' + p, { waitUntil: 'load' });
    await page.waitForTimeout(12000);
    await page.screenshot({ path: `${OUT}/${vp}-${n}.png` });
    console.log(vp, n, 'ok');
  }
  await ctx.close();
}
await b.close();
