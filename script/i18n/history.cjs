const {execFileSync} = require('node:child_process');

// Search only the checked-out ancestry and only deleted production call sites.
function history() {
    return execFileSync('git', ['log', '--first-parent', '--format=commit %h', '--no-renames',
        '--unified=0', '--no-ext-diff', '--no-textconv', '--diff-filter=MD', '-G', '\\bt\\(',
        'HEAD', '--', 'frontend/src', 'frontend/packages/*/src', ':(exclude)**/locales/**',
        ':(exclude)**/*.test.*', ':(exclude)**/*.spec.*'], {
        cwd: require('node:path').resolve(__dirname, '..', '..'), encoding: 'utf8', maxBuffer: 128 * 1024 * 1024,
    });
}

function retirements(files, unused, patch) {
    // A remaining fragment anywhere (including tests, config and helper functions)
    // can be the suffix of a computed key. Keep those out of this stricter tier.
    const source = Object.entries(files).filter(([file]) => !file.includes('/locales/'))
        .map(([,text]) => text).join('\n');
    const candidates = new Map();
    for (const row of unused) {
        const leaf = row.key.split('.').at(-1);
        if (!source.includes(leaf)) candidates.set(row.key, row);
    }
    const found = [];
    let commit, file;
    for (const line of patch.split('\n')) {
        if (line.startsWith('commit ')) {
            commit = line.slice(7);
            file = undefined;
        } else if (line.startsWith('--- a/')) {
            file = line.slice(6);
            if (!/\.tsx?$/.test(file) || /\.(test|spec|stories)\.|\/(mocks|__tests__|locales)\//.test(file)) file = undefined;
        } else if (file && line.startsWith('-') && !/^-\s*(\/\/|\*)/.test(line)) {
            const ns = file.startsWith('frontend/packages/projects/src/') && !file.includes('/transcript/')
                ? 'projects' : 'translation';
            for (const match of line.matchAll(/\bt\(\s*(['"`])([\w.-]+)\1\s*[,)]/g)) {
                const key = ns + ':' + match[2];
                if (!candidates.has(key)) continue;
                found.push({...candidates.get(key), commit, removedFrom:file});
                candidates.delete(key);
            }
        }
    }
    return found;
}
module.exports = {history, retirements};
