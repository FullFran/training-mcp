#!/usr/bin/env node
'use strict';
// No horizontal page scroll and no unusably narrow field at 320px, 390px and
// 390px with the root font size doubled.
const { main, settle } = require('../lib/verify');

const measure = (width) => {
  const wide = [];
  const roots = [document.documentElement, document.body, ...document.querySelectorAll('main, [role=main], [role=dialog]')];
  for (const e of roots) {
    if (!e.checkVisibility({ visibilityProperty: true })) continue;
    const isPage = e === document.documentElement || e === document.body;
    const limit = isPage ? width : e.clientWidth;
    if (e.scrollWidth > limit + 1) wide.push({ element: e.tagName.toLowerCase() + (e.getAttribute('aria-label') ? ` "${e.getAttribute('aria-label')}"` : ''), scrollWidth: e.scrollWidth, width: limit });
  }
  const narrow = [];
  for (const e of document.querySelectorAll('input:not([type=hidden]):not([type=checkbox]):not([type=radio]), select, textarea')) {
    if (!e.checkVisibility({ visibilityProperty: true })) continue;
    const r = e.getBoundingClientRect();
    if (r.height > 0 && r.right > 0 && r.left < width && r.width < 44) {
      narrow.push({ name: e.getAttribute('aria-label') || e.labels?.[0]?.innerText || e.name || e.type, width: Math.round(r.width * 10) / 10 });
    }
  }
  return { wide, narrow };
};

main('reflow', async (j) => {
  for (const [variant, width, zoom] of [['320', 320, false], ['390', 390, false], ['390-text200', 390, true]]) {
    const page = await j.open({ viewport: { width, height: 844 } });
    await j.visit(page, async (where) => {
      if (zoom) {
        await page.addStyleTag({ content: 'html { font-size: 200% !important; }' });
        await settle(page);
      }
      const { wide, narrow } = await page.evaluate(measure, width);
      const at = `${variant} ${where}`;
      j.check(wide.length === 0, at, 'scrolls horizontally: ' + wide.map((w) => `${w.element} ${w.scrollWidth}>${w.width}`).join(', '), wide);
      j.check(narrow.length === 0, at, 'fields under 44px wide: ' + narrow.map((n) => `"${n.name}" ${n.width}px`).join(', '), narrow);
      if (wide.length || narrow.length) await j.shot(page, at);
    });
    await page.context().close();
  }
});
