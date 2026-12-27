const postcss = require('postcss');

module.exports = function chrome82Compat() {
  return {
    postcssPlugin: 'docnumhub-chrome82-compat',
    Once(root) {
      const focusReplacements = [];
      root.walkRules((rule) => {
        let nextSel = rule.selector || '';
        // Tailwind preflight 的 :where(...) 仅用于降低优先级，展开为普通选择器保持 Chrome 82 兼容
        let guard = 0;
        while (nextSel.includes(':where(') && guard < 20) {
          guard++;
          const start = nextSel.indexOf(':where(');
          let depth = 0;
          let end = -1;
          for (let i = start + 7; i < nextSel.length; i++) {
            if (nextSel[i] === '(') depth++;
            else if (nextSel[i] === ')') {
              if (depth === 0) { end = i; break; }
              depth--;
            }
          }
          if (end < 0) throw rule.error('无法展开的 :where 选择器: ' + nextSel);
          nextSel = nextSel.slice(0, start) + nextSel.slice(start + 7, end) + nextSel.slice(end + 1);
        }
        if (nextSel !== rule.selector) rule.selector = nextSel;
        const sel = nextSel;
        if (sel.includes(':has(') || sel.includes(':is(') || sel.includes(':where(')) {
          throw rule.error('Chrome 82 不支持的选择器: ' + sel);
        }
        if (sel.includes(':focus-visible')) {
          const clone = rule.clone({ selector: sel.split(':focus-visible').join(':focus') });
          focusReplacements.push([rule, clone]);
        }
      });
      for (const [rule, clone] of focusReplacements) {
        rule.parent.insertBefore(rule, clone);
        rule.remove();
      }

      root.walkDecls((decl) => {
        if (decl.prop === 'inset') {
          const parts = postcss.list.space(decl.value);
          const top = parts[0] || 'auto';
          const right = parts[1] !== undefined ? parts[1] : top;
          const bottom = parts[2] !== undefined ? parts[2] : top;
          const left = parts[3] !== undefined ? parts[3] : right;
          const important = decl.important;
          decl.parent.insertBefore(decl, [
            postcss.decl({ prop: 'top', value: top, important }),
            postcss.decl({ prop: 'right', value: right, important }),
            postcss.decl({ prop: 'bottom', value: bottom, important }),
            postcss.decl({ prop: 'left', value: left, important }),
          ]);
          decl.remove();
        }
        if (decl.prop === 'inset-inline' || decl.prop === 'inset-inline-start' || decl.prop === 'inset-inline-end' || decl.prop === 'inset-block') {
          throw decl.error('Chrome 82 禁用的逻辑定位属性: ' + decl.prop);
        }
        if (decl.prop === 'backdrop-filter') {
          const parentRule = decl.parent;
          const hasPrefix = parentRule.nodes.some((n) => n.type === 'decl' && n.prop === '-webkit-backdrop-filter' && n.value === decl.value);
          if (!hasPrefix) {
            parentRule.insertBefore(decl, postcss.decl({ prop: '-webkit-backdrop-filter', value: decl.value, important: decl.important }));
          }
        }
      });
    },
  };
};
module.exports.postcss = true;
