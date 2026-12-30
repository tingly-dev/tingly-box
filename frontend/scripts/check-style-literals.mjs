#!/usr/bin/env node
// Style-literal guard (`.design/visual-system.md` §2.4 rule 7).
//
// Colours, text sizes and corner radii come from the theme: palette / tokens,
// typography variants or `fontSizes`, and `radius`. This check counts the
// literals that bypass it in every source file outside the theme.
//
// Colours, radii, font weights, shadows and transition timings are strict: none are allowed outside the
// theme (or `src/mocks/`, or a canvas package's `colors.ts`), there is no
// baseline for them. Icon sizes are strict too (see `iconSize`), and so are spacing literals off the ladder (see `countSpace`). Text sizes are compared with a frozen baseline, which
// holds the one deliberate exception.
//
//   node scripts/check-style-literals.mjs           # check (runs in `pnpm lint`)
//   node scripts/check-style-literals.mjs --update  # re-freeze after removing literals
//
// A colour that really is fixed (a brand colour, a chart series, a scrim over
// an image) goes in a named module under `src/theme/`, not at the call site.

import { readFileSync, writeFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

const ROOT = fileURLToPath(new URL('..', import.meta.url));
const BASELINE = join(ROOT, 'scripts', 'style-literals-baseline.json');
const SCAN = ['src', 'packages'];
const SKIP_DIR = new Set(['node_modules', 'dist', 'client', 'mocks', 'locales', 'assets']);
// The theme is where these values are supposed to live. The two canvas
// packages cannot import the app theme, so each keeps its fixed pixel colours
// in one `colors.ts` of its own.
const ALLOWED = [
  `packages${sep}ui${sep}src${sep}theme${sep}`,
  `src${sep}theme${sep}`,
  `packages${sep}ui${sep}src${sep}components${sep}feedback${sep}Tag.tsx`, // the one place a MUI Chip is rendered
  `packages${sep}vision${sep}src${sep}colors.ts`,
  `packages${sep}mannequin${sep}src${sep}colors.ts`,
];

// Rules with no baseline: any hit fails.
const STRICT = new Set(['colour', 'radius', 'weight', 'iconSize', 'transition', 'space', 'shadow', 'zIndex', 'chart', 'chip', 'breakpoint', 'cornerRadius', 'namedColour']);

const RULES = {
  // '#2563eb', 'rgba(0, 0, 0, 0.1)' — use the palette or theme tokens. A hex
  // that continues into a word ('#add-team', a hash route) is not a colour.
  colour: /#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})(?![\w-])|\brgba?\(/g,
  // fontSize: '0.85rem' / '13px' — use a typography variant or `fontSizes`.
  // (Bare numbers are icon sizes and stay allowed.)
  textSize: /fontSize:\s*['"`][\d.]+(?:rem|px|em)['"`]/g,
  // fontWeight beyond the three weights (400 / 500 / 600).
  weight: /fontWeight:\s*(?:['"`](?:bold|[7-9]00|650)['"`]|[7-9]00|650)/g,
  // '@media (min-width: 1280px)', '(max-width: 760px)', innerWidth >= 900 —
  // use `media` / `container` / `breakpoint` from `@tingly/ui/theme/responsive`.
  breakpoint: /\((?:min|max)-width\s*:\s*\d|innerWidth\s*[<>]=?\s*\d/g,
  // borderRadius: 2 / '8px' / '8px !important' / '0 4px 4px 0' — use `radius.*` /
  // `radiusPx.*` ('50%' for dots and 0 are fine).
  radius: /borderRadius:\s*(?:[1-9][\d.]*|0\.\d+|['"`]\d+px\b|['"`][\d.]+(?:px)?\s+[\d.]+(?:px)?)/g,
  // borderTopLeftRadius: 4 (and the other three corners) — MUI does not scale
  // per-corner radii, so the value is raw px: use `radiusPx.*`, or prefer
  // `borderRadius: radius.*` / a `radiusPx` template for a multi-value string.
  cornerRadius: /border(?:Top|Bottom)(?:Left|Right)Radius:\s*(?:[1-9][\d.]*|0\.\d+|['"`]\d+px)/g,
  // color: 'white' / fill="red" — a named CSS colour is a colour too: use
  // `*.contrastText`, a palette key or a named token (`overlay.badgeInk`).
  namedColour: /\b(?:color|bgcolor|backgroundColor|border\w*Color|outlineColor|caretColor|textDecorationColor|background)\s*:\s*(?:[^,;{}'"`]*\?\s*)?['"`](?:white|black|red|green|blue|orange|yellow|purple|pink|gr[ae]y)['"`]|\b(?:fill|stroke|stopColor|floodColor)=["'](?!none|currentColor|url|transparent|inherit)[a-zA-Z]+["']/g,
  // fontWeight: 400 / 500 / 600 — use `fontWeights.regular|medium|semibold`
  // (`theme/text.ts`) or a `textRole.*`. Frozen baseline: only goes down.
  fontWeightLit: /fontWeight:\s*['"`]?(?:400|500|600)\b/g,
  // lineHeight: 1.4 — comes with a `textRole.*` / typography variant. Frozen baseline.
  lineHeightLit: /lineHeight:\s*['"`]?[1-9]\.\d+/g,
  // letterSpacing: '0.04em' — `textRole.eyebrow` / `badge` carry tracking. Frozen baseline.
  letterSpacingLit: /letterSpacing:\s*['"`]?-?(?!0(?!\.)['"`]?\s*[,}])[\d.]/g,
  // space: counted by `countSpace` (an AST walk) — steps live in `theme/space.ts`.
  // boxShadow: 3 / theme.shadows[2] — MUI's numeric scale; use `elevation.*`
  // (`@tingly/ui/theme/elevation`, ladder in `.design/card-tokens.md`). 0 is fine.
  shadow: /boxShadow:\s*[1-9]\d*\b(?!\s*px)|\btheme\.shadows\[|\bshadows\[\d/g,
  // zIndex: 1000 / 'modal' / theme.zIndex.modal + 1 — use `Z_INDEX` from
  // `@tingly/ui/theme/zIndex` (ladder in `.design/overlay-tokens.md`). 0–10 stay: local stacking.
  zIndex: /\bzIndex:\s*(?:[1-9]\d{2,}|[2-9]\d|1[1-9])\b|\bzIndex:\s*['"`](?:modal|tooltip|snackbar|drawer|appBar|fab)['"`]|\.zIndex\.(?:modal|tooltip|snackbar|drawer|appBar|fab|mobileStepper|speedDial)\b/g,
  // <Chip …> from MUI — chips, badges and tags are `<Tag>` (`@tingly/ui/components/Tag`,
  // tokens in `theme/chip.ts`, `.design/chip-tokens.md`): one height / padding / radius / tone set.
  chip: /<Chip\b/g,
  // iconSize: counted by `countIconSizes` (an AST walk), not a regex.
  // transition: 'opacity 0.2s' / theme.transitions.create / <Collapse timeout={300}>
  // — use `transition()` / `motion.duration` from `@tingly/ui/theme/motion`.
  // Infinite keyframe loops (`animation:`) are not transitions and stay.
  // recharts geometry: literal margin / tick style / dash / ResponsiveContainer
  // height. Use `chartMargin` / `chartTick` / `chartLine` / `chartHeight` from
  // `@tingly/ui/theme/chart` (`.design/chart-tokens.md`). Only files that import recharts.
  chart: /\bmargin=\{\{|\btick=\{\{|\bstrokeDasharray="|<ResponsiveContainer[^>]*\bheight=\{\d/g,
  transition: /\btransition:\s*['"`][^'"`]*\d(?:ms|s)\b|\btransitions\.create\(|\btimeout=\{[1-9]/g,
};

// `<Icon sx={{ fontSize: 16 }} />`, `<Icon fontSize={20} />`, `'& svg': { fontSize: 14 }`,
// a shared `const iconSx = { fontSize: 16 }` (in `.ts` too), a responsive
// `fontSize: { xs: 16, sm: 20 }` or a Tabler `size={20}`: any number on an
// icon is a hard-coded size; use `iconSize` (xs 14 … hero 48, `theme/iconSize.ts`).
// There is no exception list: a one-off giant decoration would be an SVG asset.
const isIconTag = (name, imported) =>
  imported.has(name) || (/Icon$/.test(name) && !['IconButton', 'ListItemIcon'].includes(name)) || /(^|\.)icon$/i.test(name);
function countIconSizes(path, src) {
  const sf = ts.createSourceFile(path, src, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const imported = new Set();
  const tabler = new Set();
  for (const st of sf.statements) {
    if (!ts.isImportDeclaration(st) || !st.importClause) continue;
    if (!/icons|tabler/.test(st.moduleSpecifier.text) || /BrandIcons|ProviderIcon/.test(st.moduleSpecifier.text)) continue;
    const nb = st.importClause.namedBindings;
    const add = (id) => { imported.add(id); if (/tabler/.test(st.moduleSpecifier.text)) tabler.add(id); };
    if (nb && ts.isNamedImports(nb)) nb.elements.forEach((e) => add(e.name.text));
    if (st.importClause.name) add(st.importClause.name.text);
  }
  let n = 0;
  const num = (e) => ts.isNumericLiteral(e) || (ts.isStringLiteral(e) && /^\d+(\.\d+)?px$/.test(e.text));
  // A number, a responsive object / array of numbers, or a ternary with one.
  const bare = (e) => {
    if (ts.isParenthesizedExpression(e)) return bare(e.expression);
    if (num(e)) return +parseFloat(e.text) > 0;
    if (ts.isObjectLiteralExpression(e)) return e.properties.some((p) => ts.isPropertyAssignment(p) && bare(p.initializer));
    if (ts.isArrayLiteralExpression(e)) return e.elements.some(bare);
    if (ts.isConditionalExpression(e)) return bare(e.whenTrue) || bare(e.whenFalse);
    return false;
  };
  const keyOf = (name) => (ts.isIdentifier(name) || ts.isStringLiteral(name) ? name.text : '');
  const obj = (o, icon) => {
    for (const p of o.properties) {
      if (!ts.isPropertyAssignment(p)) continue;
      const key = keyOf(p.name);
      if (key === 'fontSize' && icon && bare(p.initializer)) n++;
      else if (ts.isObjectLiteralExpression(p.initializer)) obj(p.initializer, icon || /svg|icon/i.test(key));
      else if (ts.isArrayLiteralExpression(p.initializer)) p.initializer.elements.forEach((x) => ts.isObjectLiteralExpression(x) && obj(x, icon || /svg|icon/i.test(key)));
    }
  };
  const visit = (node) => {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      const tag = node.tagName.getText();
      const icon = isIconTag(tag, imported);
      for (const a of node.attributes.properties) {
        if (!ts.isJsxAttribute(a) || !a.initializer || !ts.isJsxExpression(a.initializer) || !a.initializer.expression) continue;
        const e = a.initializer.expression;
        const name = a.name.getText();
        if (name === 'sx') {
          if (ts.isObjectLiteralExpression(e)) obj(e, icon);
          else if (ts.isArrayLiteralExpression(e)) e.elements.forEach((x) => ts.isObjectLiteralExpression(x) && obj(x, icon));
        } else if (icon && name === 'fontSize' && bare(e)) n++;
        else if (tabler.has(tag) && name === 'size' && bare(e)) n++;
      }
    }
    if (ts.isPropertyAssignment(node) && keyOf(node.name) && /svg|icon/i.test(keyOf(node.name))) {
      if (ts.isObjectLiteralExpression(node.initializer)) obj(node.initializer, true);
      else if (ts.isArrayLiteralExpression(node.initializer)) node.initializer.elements.forEach((x) => ts.isObjectLiteralExpression(x) && obj(x, true));
    }
    // const dialogIconSx = { fontSize: 16 } — a shared sx object named for an icon.
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && /(?:svg|icon)(?:s|sx|style|styles)?$/i.test(node.name.text) && node.initializer) {
      const init = ts.isAsExpression(node.initializer) ? node.initializer.expression : node.initializer;
      if (ts.isObjectLiteralExpression(init)) obj(init, true);
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return n;
}

// Motion beyond the regex: `timeout={{ enter: 300 }}` / `transitionDuration={300}`,
// and `transition: someConst` / `timeout={someConst}` where the const in this file
// holds a duration literal. Only what can be resolved statically is counted.
function countMotion(path, src) {
  const sf = ts.createSourceFile(path, src, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const consts = new Map();
  // A name declared more than once (a local shadowing a module const) is not resolved.
  const declared = new Map();
  const count = (nd) => { if (ts.isVariableDeclaration(nd) && ts.isIdentifier(nd.name)) declared.set(nd.name.text, (declared.get(nd.name.text) ?? 0) + 1); ts.forEachChild(nd, count); };
  count(sf);
  for (const st of sf.statements) {
    if (!ts.isVariableStatement(st) || !(st.declarationList.flags & ts.NodeFlags.Const)) continue;
    for (const d of st.declarationList.declarations) {
      if (ts.isIdentifier(d.name) && d.initializer && declared.get(d.name.text) === 1) consts.set(d.name.text, d.initializer);
    }
  }
  const TIME = /\d(?:ms|s)\b/;
  const lit = (e, seen = 0) => {
    if (seen > 3) return null;
    if (ts.isParenthesizedExpression(e) || ts.isAsExpression(e)) return lit(e.expression, seen + 1);
    if (ts.isIdentifier(e) && consts.has(e.text)) return lit(consts.get(e.text), seen + 1);
    return e;
  };
  const durationNum = (e) => {
    const v = lit(e);
    if (!v) return false;
    if (ts.isNumericLiteral(v)) return +v.text > 0;
    if (ts.isObjectLiteralExpression(v)) return v.properties.some((p) => ts.isPropertyAssignment(p) && durationNum(p.initializer));
    return false;
  };
  const timeStr = (e) => {
    const v = lit(e);
    return !!v && (ts.isStringLiteral(v) || ts.isNoSubstitutionTemplateLiteral(v)) && TIME.test(v.text);
  };
  let n = 0;
  const visit = (node) => {
    if (ts.isJsxAttribute(node) && node.initializer && ts.isJsxExpression(node.initializer) && node.initializer.expression) {
      const name = node.name.getText();
      const e = node.initializer.expression;
      if ((name === 'timeout' || name === 'transitionDuration') && (ts.isObjectLiteralExpression(e) || ts.isIdentifier(e) || (name === 'transitionDuration' && ts.isNumericLiteral(e))) && durationNum(e)) n++;
    } else if (ts.isPropertyAssignment(node)) {
      const key = ts.isIdentifier(node.name) || ts.isStringLiteral(node.name) ? node.name.text : '';
      const e = node.initializer;
      if (key === 'transition' && ts.isIdentifier(e) && timeStr(e)) n++;
      else if (key === 'transitionDuration' && (durationNum(e) || timeStr(e))) n++;
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return n;
}

// Spacing: a number on a spacing property (`p`, `mt`, `gap`, `padding`, …, or
// `spacing={…}` on a Stack) must be a step of the ladder in `theme/space.ts`,
// Responsive objects and arrays
// are checked value by value. A step is a multiple of 0.5 up to 16 (the 4px grid) or a half step
// (0.25 / 0.75 / 1.25 — 2, 6, 10px). Strings ('12px') are raw CSS (styled(), style=) and are not checked.
const isStep = (n) => [0.25, 0.75, 1.25].includes(Math.abs(n)) || (Math.abs(n) <= 16 && Number.isInteger(Math.abs(n) * 2));
const SPACE_KEY = /^(?:[mp][trblxy]?|gap|rowGap|columnGap|padding\w*|margin\w*)$/;
function countSpace(path, src) {
  const sf = ts.createSourceFile(path, src, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  let n = 0;
  const bad = (e) => {
    if (ts.isParenthesizedExpression(e)) return bad(e.expression);
    if (ts.isNumericLiteral(e)) return !/e/i.test(e.getText()) && !isStep(+e.text);
    if (ts.isPrefixUnaryExpression(e) && ts.isNumericLiteral(e.operand)) return !isStep(+e.operand.text);
    if (ts.isObjectLiteralExpression(e)) return e.properties.some((p) => ts.isPropertyAssignment(p) && bad(p.initializer));
    if (ts.isArrayLiteralExpression(e)) return e.elements.some(bad);
    if (ts.isConditionalExpression(e)) return bad(e.whenTrue) || bad(e.whenFalse);
    return false;
  };
  const visit = (node) => {
    if (ts.isPropertyAssignment(node)) {
      const key = ts.isIdentifier(node.name) || ts.isStringLiteral(node.name) ? node.name.text : '';
      if (SPACE_KEY.test(key) && bad(node.initializer)) { n++; if (process.env.SPACE_LINES) console.log(path.replace(ROOT, '') + ':' + (sf.getLineAndCharacterOfPosition(node.getStart()).line + 1) + ': ' + node.getText().slice(0, 70)); }
    } else if (ts.isJsxAttribute(node) && node.initializer && ts.isJsxExpression(node.initializer) && node.initializer.expression) {
      const name = node.name.getText();
      if ((name === 'spacing' || (SPACE_KEY.test(name) && !/^(padding|margin)/.test(name))) && bad(node.initializer.expression)) { n++; if (process.env.SPACE_LINES) console.log(path.replace(ROOT, '') + ': ' + node.getText().slice(0, 70)); }
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  return n;
}

const stripComments = (src) =>
  src
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/(^|[^:'"`\\])\/\/.*$/gm, '$1');

function* files(dir) {
  for (const name of readdirSync(dir)) {
    if (SKIP_DIR.has(name)) continue;
    const path = join(dir, name);
    if (statSync(path).isDirectory()) yield* files(path);
    else if (/\.(ts|tsx)$/.test(name) && !/\.(test|spec)\.tsx?$/.test(name) && !name.endsWith('.d.ts')) yield path;
  }
}

const count = () => {
  const out = {};
  for (const top of SCAN) {
    for (const path of files(join(ROOT, top))) {
      const rel = relative(ROOT, path);
      if (ALLOWED.some((a) => rel.startsWith(a))) continue;
      const src = stripComments(readFileSync(path, 'utf8'));
      const hits = {};
      for (const [rule, re] of Object.entries(RULES)) {
        if (rule === 'chart' && !/from ['"]recharts['"]/.test(src)) continue;
        const n = src.match(re)?.length ?? 0;
        if (n) hits[rule] = n;
      }
      const icons = countIconSizes(path, src);
      if (icons) hits.iconSize = icons;
      const motion = countMotion(path, src);
      if (motion) hits.transition = (hits.transition ?? 0) + motion;
      const spaces = countSpace(path, src);
      if (spaces) hits.space = spaces;
      if (Object.keys(hits).length) out[rel.split(sep).join('/')] = hits;
    }
  }
  return Object.fromEntries(Object.entries(out).sort(([a], [b]) => a.localeCompare(b)));
};

const now = count();

if (process.argv.includes('--update')) {
  const frozen = {};
  for (const [file, hits] of Object.entries(now)) {
    const kept = Object.fromEntries(Object.entries(hits).filter(([rule]) => !STRICT.has(rule)));
    if (Object.keys(kept).length) frozen[file] = kept;
  }
  writeFileSync(BASELINE, `${JSON.stringify(frozen, null, 2)}\n`);
  console.log(`style literals: baseline written (${Object.keys(frozen).length} files)`);
  process.exit(0);
}

const base = JSON.parse(readFileSync(BASELINE, 'utf8'));
const grown = [];
let shrunk = 0;
for (const [file, hits] of Object.entries(now)) {
  for (const [rule, n] of Object.entries(hits)) {
    const was = STRICT.has(rule) ? 0 : base[file]?.[rule] ?? 0;
    if (n > was) grown.push(`  ${file}: ${rule} ${was} → ${n}`);
  }
}
for (const [file, hits] of Object.entries(base)) {
  for (const [rule, n] of Object.entries(hits)) if ((now[file]?.[rule] ?? 0) < n) shrunk++;
}

if (grown.length) {
  console.error('style literals: new colour / size / weight / radius / breakpoint literals outside the theme');
  console.error(grown.join('\n'));
  console.error('Use the palette, theme tokens, typography variants, fontSizes or radius instead (a chip / badge is `<Tag>`); spacing steps are in theme/space.ts.');
  console.error('Colours, radii, corner radii, weights and breakpoints have no baseline: add a named token under src/theme/ instead.');
  console.error('fontWeightLit → fontWeights.* / textRole.*; lineHeightLit and letterSpacingLit → textRole.* / a typography variant; cornerRadius → radiusPx.* (a single corner is raw CSS px, not a theme multiplier); namedColour → *.contrastText / a palette key / a named token.');
  console.error('Rule list and exemptions: .design/token-lint.md');
  process.exit(1);
}
// The literals still under baseline are not errors, but they are reported as
// warnings (like oxlint's) so the remaining migration work stays visible.
const left = [];
const perRule = {};
for (const [file, hits] of Object.entries(now)) {
  for (const [rule, n] of Object.entries(hits)) {
    if (STRICT.has(rule)) continue;
    left.push(`warning style-literals(${rule}): ${file} — ${n} left`);
    perRule[rule] = (perRule[rule] ?? 0) + n;
  }
}
if (left.length) {
  console.warn(left.join('\n'));
  console.warn(`style literals: ${Object.entries(perRule).map(([r, n]) => `${n} ${r}`).join(', ')} left under baseline (migrate, then run with --update)`);
}
if (shrunk) console.log(`style literals: ok (${shrunk} entries below baseline — run with --update to lock them in)`);
else console.log('style literals: ok');
