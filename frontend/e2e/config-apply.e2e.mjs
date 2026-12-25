// End-to-end check of Claude Code / Codex config apply: the real tingly-box
// binary (with the embedded Web UI) in an isolated HOME, a headless browser
// that reaches it through a forwarded port, and the CLI's `agent apply`.
// It covers what unit tests and the Go harness cannot: the page's requests,
// their order, and what lands in the files.
//
// Run: script/ci/checks/e2e-config-apply.sh (builds the UI and the binary).
// Directly: TB_BIN=/path/to/tingly-box node --test e2e/config-apply.e2e.mjs
// from frontend/; CHROMIUM_PATH picks a browser other than Playwright's own.
import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync, existsSync } from 'node:fs';
import { createRequire } from 'node:module';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { after, before, test as nodeTest } from 'node:test';

const { chromium } = createRequire(import.meta.url)('playwright');

const TB_BIN = process.env.TB_BIN;
if (!TB_BIN) throw new Error('TB_BIN must point at a tingly-box binary built with the Web UI');

const home = mkdtempSync(path.join(os.tmpdir(), 'tb-e2e-apply-'));
const configDir = path.join(home, '.tingly-box');
const settingsPath = path.join(home, '.claude', 'settings.json');
let server, proxy, browser, page, token, port, pagePort;

const freePort = () => new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.once('error', reject);
    srv.listen(0, '127.0.0.1', () => {
        const { port: p } = srv.address();
        srv.close(() => resolve(p));
    });
});

// waitFor polls fn until it returns a truthy value.
const waitFor = async (what, fn, timeoutMs = 20000) => {
    const deadline = Date.now() + timeoutMs;
    let last;
    while (Date.now() < deadline) {
        try {
            last = await fn();
            if (last) return last;
        } catch (err) {
            last = err;
        }
        await new Promise(r => setTimeout(r, 200));
    }
    throw new Error(`timed out waiting for ${what}: ${last instanceof Error ? last.message : JSON.stringify(last)}`);
};

const api = async (method, route, body) => {
    const res = await fetch(`http://127.0.0.1:${port}${route}`, {
        method,
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    return res.json();
};

// test keeps a screenshot of the page when a step fails, in E2E_ARTIFACTS
// (default: the scratch HOME, kept when a test failed).
const artifacts = process.env.E2E_ARTIFACTS || path.join(home, 'artifacts');
let failed = false;
const test = (name, fn) => nodeTest(name, { timeout: 120000 }, async t => {
    try {
        await fn(t);
    } catch (err) {
        failed = true;
        mkdirSync(artifacts, { recursive: true });
        await page?.screenshot({ path: path.join(artifacts, `${name.replace(/[^A-Za-z0-9]+/g, '-').slice(0, 80)}.png`) }).catch(() => {});
        throw err;
    }
});

const settings = () => JSON.parse(readFileSync(settingsPath, 'utf8'));
const env = () => settings().env ?? {};
const slots = e => ['ANTHROPIC_DEFAULT_HAIKU_MODEL', 'ANTHROPIC_DEFAULT_SONNET_MODEL', 'ANTHROPIC_DEFAULT_OPUS_MODEL', 'ANTHROPIC_DEFAULT_FABLE_MODEL', 'CLAUDE_CODE_SUBAGENT_MODEL'].map(k => e[k]);
const statusOf = async tool => (await api('GET', `/api/v1/config/${tool}/status`)).state;

const cli = (...args) => {
    const out = spawnSync(TB_BIN, ['--config-dir', configDir, ...args], { env: { ...process.env, HOME: home }, encoding: 'utf8', timeout: 60000 });
    assert.equal(out.status, 0, `tingly-box ${args.join(' ')}:\n${out.stdout}\n${out.stderr}`);
};

const files = (...rel) => Object.fromEntries(rel.map(p => [p, existsSync(path.join(home, p)) ? readFileSync(path.join(home, p), 'utf8') : '']));

// The page's address: a forwarded port in front of the server, as when the UI
// is reached through an SSH tunnel or a container port mapping.
const pageURL = route => `http://127.0.0.1:${pagePort}${route}`;

const openClaudeDialog = async () => {
    await page.goto(pageURL('/agent/claude_code'), { waitUntil: 'networkidle' });
    const preview = page.waitForResponse(r => r.url().includes('/api/v1/config/claude/preview'));
    await page.getByRole('button', { name: 'Apply Config' }).first().click();
    await preview;
    const dialog = page.getByRole('dialog').filter({ hasText: 'Claude Code Configuration Guide' });
    await dialog.getByText('CLAUDE_AUTOCOMPACT_PCT_OVERRIDE', { exact: true }).waitFor();
    return dialog;
};

const applyFromDialog = async dialog => {
    const applied = page.waitForResponse(r => r.url().includes('/api/v1/config/apply/claude') && r.request().method() === 'POST');
    await dialog.getByRole('button', { name: 'Apply Config' }).click();
    assert.equal((await (await applied).json()).success, true);
    await dialog.waitFor({ state: 'hidden' });
};

// fieldInput is the dialog's input for one env key.
const fieldInput = (dialog, key) =>
    dialog.locator(`xpath=//span[normalize-space()="${key}"]/ancestor::div[.//input][1]//input`).first();

before(async () => {
    // A user's own settings that an apply must leave alone (#3036).
    mkdirSync(path.dirname(settingsPath), { recursive: true });
    writeFileSync(settingsPath, JSON.stringify({ model: 'opus', env: { MY_TOOL_TOKEN: 'keep-me' } }));

    port = await freePort();
    server = spawn(TB_BIN, ['--config-dir', configDir, 'start', '--no-daemon', '--ui', '--browser=false', '--port', String(port)], {
        env: { ...process.env, HOME: home },
        stdio: ['ignore', 'pipe', 'pipe'],
    });
    let log = '';
    server.stdout.on('data', d => { log += d; });
    server.stderr.on('data', d => { log += d; });
    await waitFor(`the server on :${port} (log: ${log.slice(-500)})`, async () => (await fetch(`http://127.0.0.1:${port}/`)).ok, 60000);
    token = await waitFor('the user token', () => JSON.parse(readFileSync(path.join(configDir, 'config.json'), 'utf8')).user_token);

    pagePort = await freePort();
    proxy = net.createServer(client => {
        const upstream = net.connect(port, '127.0.0.1');
        client.pipe(upstream).pipe(client);
        client.on('error', () => upstream.destroy());
        upstream.on('error', () => client.destroy());
    });
    await new Promise(resolve => proxy.listen(pagePort, '127.0.0.1', resolve));

    browser = await chromium.launch(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {});
    page = await browser.newPage({ viewport: { width: 1440, height: 1000 }, locale: 'en-US' });
    // The first populated routing page can open the guide over Apply.
    // Dismiss it wherever it first appears, including after a slow login.
    const guide = page.getByRole('dialog').filter({ hasText: 'Direct Routing Guide' });
    await page.addLocatorHandler(guide, async () => {
        await guide.getByRole('button', { name: 'Close' }).click();
    });
    // Login validates the token and then performs a full-page redirect. Its
    // bundle can still be initializing when the login page first goes idle.
    await page.goto(pageURL(`/login/${token}`), { waitUntil: 'domcontentloaded' });
    await waitFor('the authenticated page after login', () => page.evaluate(() =>
        !location.pathname.startsWith('/login') && !!localStorage.getItem('user_auth_token'),
    ));
    await page.waitForLoadState('networkidle');
});

after(async () => {
    await browser?.close();
    proxy?.close();
    if (server && server.exitCode === null) {
        server.kill('SIGTERM');
        await Promise.race([new Promise(r => server.once('exit', r)), new Promise(r => setTimeout(r, 5000))]);
        if (server.exitCode === null) server.kill('SIGKILL');
    }
    if (failed || process.env.E2E_KEEP_HOME) {
        console.log(`# kept ${home} (screenshots of failed steps in ${artifacts})`);
    } else {
        rmSync(home, { recursive: true, force: true });
    }
});

test('Apply from the dialog, reached through a forwarded port, writes the server\'s own address and keeps the user\'s settings', async () => {
    const dialog = await openClaudeDialog();
    await applyFromDialog(dialog);

    const e = env();
    assert.equal(e.ANTHROPIC_BASE_URL, `http://localhost:${port}/tingly/claude_code`);
    assert.ok(e.ANTHROPIC_AUTH_TOKEN, 'the gateway token is written');
    assert.equal(e.MY_TOOL_TOKEN, 'keep-me');
    assert.equal(settings().model, 'opus');
    assert.deepEqual(slots(e), Array(5).fill('cc'));
    assert.equal(e.CLAUDE_CODE_AUTO_COMPACT_WINDOW, '200000');
    assert.equal(await statusOf('claude'), 'applied');
});

test('the Manual tab points at the page\'s address', async () => {
    const dialog = await openClaudeDialog();
    await dialog.getByRole('tab', { name: 'Manual' }).click();
    await dialog.getByText(`http://127.0.0.1:${pagePort}/tingly/claude_code`).first().waitFor();
    await dialog.getByRole('button', { name: 'Close' }).click();
});

test('a value edited in the dialog is written and shown again on reopen', async () => {
    let dialog = await openClaudeDialog();
    await fieldInput(dialog, 'CLAUDE_AUTOCOMPACT_PCT_OVERRIDE').fill('70');
    await applyFromDialog(dialog);
    assert.equal(env().CLAUDE_AUTOCOMPACT_PCT_OVERRIDE, '70');

    dialog = await openClaudeDialog();
    assert.equal(await fieldInput(dialog, 'CLAUDE_AUTOCOMPACT_PCT_OVERRIDE').inputValue(), '70');
    await dialog.getByRole('button', { name: 'Close' }).click();
});

test('a rule renamed on its card is what the next Apply writes', async () => {
    await page.goto(pageURL('/agent/claude_code'), { waitUntil: 'networkidle' });
    await page.getByRole('button', { name: /Edit model name/ }).first().click();
    const input = page.getByPlaceholder('Model name...');
    await input.fill('team-route');
    const saved = page.waitForResponse(r => /\/api\/v1\/rule\//.test(r.url()) && r.request().method() === 'POST');
    await input.press('Enter');
    await saved;
    await waitFor('the status to see the rename', async () => (await statusOf('claude')) === 'outdated');

    await applyFromDialog(await openClaudeDialog());
    const e = env();
    assert.deepEqual(slots(e), Array(5).fill('team-route'));
    assert.equal(e.CLAUDE_AUTOCOMPACT_PCT_OVERRIDE, '70', 'the user\'s value survives');
    assert.equal(await statusOf('claude'), 'applied');
});

test('1M on the rule card re-applies once the rule is saved: [1m] slots and the 1M window', async () => {
    await page.goto(pageURL('/agent/claude_code'), { waitUntil: 'networkidle' });
    const order = [];
    page.on('response', r => {
        if (r.request().method() !== 'POST') return;
        if (/\/api\/v1\/rule\//.test(r.url())) order.push('rule saved');
        if (r.url().includes('/api/v1/config/apply/claude')) order.push('applied');
    });
    const applied = page.waitForResponse(r => r.url().includes('/api/v1/config/apply/claude'));
    await page.getByRole('button', { name: '1M context: Off' }).click();
    await page.getByRole('menuitem', { name: /^On/ }).click();
    await applied;

    assert.deepEqual(order, ['rule saved', 'applied']);
    const e = env();
    assert.deepEqual(slots(e), Array(5).fill('team-route[1m]'));
    assert.equal(e.CLAUDE_CODE_AUTO_COMPACT_WINDOW, '1000000');
    assert.equal(e.CLAUDE_AUTOCOMPACT_PCT_OVERRIDE, '70');
    assert.equal(e.MY_TOOL_TOKEN, 'keep-me');
    assert.equal(await statusOf('claude'), 'applied');
});

test('the dialog opens on the rules\' 1M slots and window', async () => {
    const dialog = await openClaudeDialog();
    assert.equal(await fieldInput(dialog, 'CLAUDE_CODE_AUTO_COMPACT_WINDOW').inputValue(), '1000000');
    await dialog.getByRole('button', { name: 'Close' }).click();
});

test('1M off on the rule card goes back to the plain slots and window', async () => {
    await page.goto(pageURL('/agent/claude_code'), { waitUntil: 'networkidle' });
    const applied = page.waitForResponse(r => r.url().includes('/api/v1/config/apply/claude'));
    await page.getByRole('button', { name: '1M context: On' }).click();
    await page.getByRole('menuitem', { name: /^Off/ }).click();
    await applied;

    const e = env();
    assert.deepEqual(slots(e), Array(5).fill('team-route'));
    assert.equal(e.CLAUDE_CODE_AUTO_COMPACT_WINDOW, '200000');
    assert.equal(await statusOf('claude'), 'applied');
});

test('the CLI\'s agent apply claude-code writes what the Web UI wrote', async () => {
    const before = readFileSync(settingsPath, 'utf8');
    cli('agent', 'apply', 'claude-code', '-y');
    assert.equal(readFileSync(settingsPath, 'utf8'), before);
});

test('Codex: Apply from its dialog, then the CLI writes the same files', async () => {
    await page.goto(pageURL('/agent/codex'), { waitUntil: 'networkidle' });
    const applied = page.waitForResponse(r => r.url().includes('/api/v1/config/apply/codex'));
    await page.getByRole('button', { name: 'Apply Config' }).first().click();
    await page.getByRole('dialog').getByRole('button', { name: 'Apply Config' }).click();
    assert.equal((await (await applied).json()).success, true);

    const codexFiles = ['.codex/config.toml', '.codex/tingly-model-catalog.json', '.codex/auth.json'];
    const web = files(...codexFiles);
    assert.match(web['.codex/config.toml'], new RegExp(`base_url = 'http://localhost:${port}/tingly/codex'`));
    assert.equal(await statusOf('codex'), 'applied');

    cli('agent', 'apply', 'codex', '-y');
    assert.deepEqual(files(...codexFiles), web);
});
