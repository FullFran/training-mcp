#!/usr/bin/env node
'use strict';
// Every visible interactive element is at least 44x44 CSS px at 390px wide.
const { main } = require('../lib/verify');

const offenders = () => {
  const selector = 'a[href], button, input:not([type=hidden]), select, textarea, summary, ' +
    '[role=button], [role=link], [role=checkbox], [role=radio], [role=switch], [role=tab], [role=menuitem]';
  const shown = (e) => {
    const r = e.getBoundingClientRect();
    return e.checkVisibility({ visibilityProperty: true }) && !e.closest('[inert]') &&
      r.width > 0 && r.height > 0 && r.right > 0 && r.left < innerWidth;
  };
  const name = (e) => (e.getAttribute('aria-label') ||
    (e.getAttribute('aria-labelledby') || '').split(/\s+/).map((id) => document.getElementById(id)?.textContent || '').join(' ').trim() ||
    e.labels?.[0]?.innerText || e.innerText || e.getAttribute('placeholder') || e.getAttribute('title') || e.name || e.type || e.tagName)
    .trim().replace(/\s+/g, ' ').slice(0, 60);
  // A link inside a sentence is exempt: it is inline and its block has other text.
  const inSentence = (e) => e.tagName === 'A' && getComputedStyle(e).display === 'inline' &&
    [...e.parentElement.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim().length > 1);
  const out = [];
  let total = 0;
  for (const e of document.querySelectorAll(selector)) {
    const toggle = e.tagName === 'INPUT' && (e.type === 'checkbox' || e.type === 'radio');
    const target = (toggle && e.labels?.[0]) || e;
    if (!shown(target) || inSentence(e)) continue;
    total++;
    const r = target.getBoundingClientRect();
    const w = Math.round(r.width * 10) / 10, h = Math.round(r.height * 10) / 10;
    if (w < 44 || h < 44) out.push({ name: name(e), tag: e.tagName.toLowerCase(), w, h });
  }
  return { total, out };
};

main('targets', async (j) => {
  const page = await j.open();
  await j.visit(page, async (where) => {
    const { total, out } = await page.evaluate(offenders);
    j.check(out.length === 0, where, `${out.length} of ${total} targets under 44x44: ` + out.slice(0, 3).map((o) => `"${o.name}" ${o.w}x${o.h}`).join(', '), out);
    if (out.length) await j.shot(page, where);
  });
});
