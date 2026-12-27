import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

const distDir = path.resolve('dist');
const srcDir = path.resolve('src');
const cssRules = [
  ['oklch(', /oklch\s*\(/i],
  ['color-mix(', /color-mix\s*\(/i],
  ['@layer', /@layer\b/i],
  ['@container', /@container\b/i],
  ['aspect-ratio', /aspect-ratio\s*:/i],
  ['unexpanded inset', /(^|[;{}\s])inset\s*:/i],
  ['logical inset', /inset-inline\s*:|inset-block\s*:/i],
  [':has(', /:has\(/],
  [':is(', /:is\(/],
  [':where(', /:where\(/],
  [':focus-visible', /:focus-visible/],
  ['dynamic viewport unit', /(dvh|svh|lvh)\b/i],
];

const forbiddenProps = new Set([
  'structuredClone', 'randomUUID', 'showPopover', 'togglePopover', 'hasOwn',
  'findLast', 'findLastIndex', 'toSorted', 'toReversed', 'toSpliced', 'replaceAll', 'at',
  'requestIdleCallback', 'showDirectoryPicker', 'showOpenFilePicker',
]);
const forbiddenGlobals = new Set(['structuredClone', 'PromiseWithResolvers']);
const errors = [];

function walkFiles(dir, exts) {
  const out = [];
  if (!fs.existsSync(dir)) return out;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walkFiles(full, exts));
    else if (!exts || exts.some((ext) => full.endsWith(ext))) out.push(full);
  }
  return out;
}

function checkJsAst(file, code, scriptKind, checkApis) {
  const source = ts.createSourceFile(file, code, ts.ScriptTarget.ESNext, true, scriptKind);
  const visit = (node) => {
    const kind = node.operatorToken?.kind;
    if (kind === ts.SyntaxKind.BarBarEqualsToken || kind === ts.SyntaxKind.AmpersandAmpersandEqualsToken || kind === ts.SyntaxKind.QuestionQuestionEqualsToken) {
      errors.push(`${file}: 存在逻辑赋值运算符 ||=/&&=/??=（offset ${node.getStart(source)}）`);
    }
    if (checkApis && ts.isPropertyAccessExpression(node)) {
      const prop = node.name.text;
      if (forbiddenProps.has(prop)) errors.push(`${file}: 禁用未垫片高版本 API .${prop}（Chrome 82 无内置支持）`);
      if (prop === 'any' && node.expression.getText(source) === 'Promise') {
        errors.push(`${file}: Promise.any 为 ES2021 新增，请改用 Promise.all 或确认已由 core-js 显式引入`);
      }
    }
    if (checkApis && ts.isIdentifier(node) && forbiddenGlobals.has(node.text)) {
      errors.push(`${file}: 禁用高版本全局 API ${node.text}`);
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
}

// 1. 手写源码业务 API 门禁
for (const f of walkFiles(srcDir, ['.ts', '.tsx'])) {
  checkJsAst(f, fs.readFileSync(f, 'utf8'), f.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS, true);
}

// 2. 构建产物 CSS 与降级后 JS 语法门禁
const files = walkFiles(distDir);
for (const file of files) {
  const text = fs.readFileSync(file, 'utf8');
  if (file.endsWith('.css')) {
    for (const [label, re] of cssRules) {
      if (re.test(text)) errors.push(`${path.basename(file)}: 禁用 CSS 特性 ${label}`);
    }
    const body = text.replace(/\/\*[\s\S]*?\*\//g, '');
    if (/backdrop-filter\s*:/.test(body) && !/-webkit-backdrop-filter\s*:/.test(body)) {
      errors.push(`${path.basename(file)}: backdrop-filter 缺少 -webkit-backdrop-filter`);
    }
    for (const rule of body.match(/[^{}]+\{[^{}]*\}/g) || []) {
      if (/display\s*:\s*flex\b/.test(rule) && /(?:^|;)\s*(?:row-|column-)?gap\s*:/.test(rule)) {
        errors.push(`${path.basename(file)}: Flex 容器包含 gap（Chrome 84 才支持）: ${rule.slice(0, 100)}`);
      }
    }
  }
  if (file.endsWith('.js')) {
    checkJsAst(path.basename(file), text, ts.ScriptKind.JS, false);
  }
}

const browserslist = (await import('browserslist')).default;
const targets = browserslist('Chrome >= 82');
const nums = targets.map((v) => parseInt(v.split(' ')[1], 10));
const minTarget = Math.min(...nums);
// Google 官方跳过 Chrome 82 稳定版（M81 后直接发布 M83）；查询 Chrome >= 82 时 browserslist 最低解析到 chrome 83。
if (!(minTarget >= 82 && minTarget <= 83)) {
  errors.push('browserslist 未正确覆盖 Chrome 82/83 基线，最低目标版本为: ' + minTarget);
}

if (errors.length) {
  console.error(errors.join('\n'));
  process.exit(1);
}
console.log(`Chrome >= 82（Blink/V8 M82 能力基线）静态门禁通过：扫描 ${walkFiles(srcDir).length} 个源码文件与 ${files.length} 个产物文件；` +
  `browserslist 最低目标 chrome ${minTarget}（Chrome 82 无官方稳定版，83 为 M81 后首个正式版）`);
