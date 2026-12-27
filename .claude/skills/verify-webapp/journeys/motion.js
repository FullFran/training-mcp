#!/usr/bin/env node
'use strict';
// With reduced motion, nothing animates or transitions for more than 0.01s.
const { main, settle, NAMES, trainRoute } = require('../lib/verify');

const moving = () => {
  const out = [];
  const seconds = (list) => Math.max(0, ...list.split(',').map((v) => (v.trim().endsWith('ms') ? parseFloat(v) / 1000 : parseFloat(v)) || 0));
  for (const e of document.querySelectorAll('*')) {
    if (!e.checkVisibility({ visibilityProperty: true })) continue;
    for (const pseudo of [null, '::before', '::after']) {
      const s = getComputedStyle(e, pseudo);
      if (pseudo && s.content === 'none') continue;
      const animation = s.animationName !== 'none' && s.animationPlayState.includes('running') && seconds(s.animationDuration) > 0.01;
      const transition = s.transitionProperty !== 'none' && seconds(s.transitionDuration) > 0.01;
      if (animation || transition) {
        out.push({ element: (e.getAttribute('aria-label') || e.innerText || e.tagName).trim().replace(/\s+/g, ' ').slice(0, 40), tag: e.tagName.toLowerCase() + (pseudo || ''),
          animation: animation ? `${s.animationName} ${s.animationDuration}` : '', transition: transition ? `${s.transitionProperty} ${s.transitionDuration}` : '' });
      }
    }
  }
  // Script-driven animations have no computed style.
  for (const a of document.getAnimations()) {
    const t = a.effect?.getTiming();
    if (a.playState === 'running' && typeof t?.duration === 'number' && t.duration > 10) out.push({ element: 'script animation', tag: a.effect.target?.tagName, animation: String(t.duration) + 'ms', transition: '' });
  }
  return out;
};

async function check(j, page, where) {
  const found = await page.evaluate(moving);
  j.check(found.length === 0, where, `${found.length} moving elements: ` + found.slice(0, 3).map((m) => `${m.tag} "${m.element}" ${m.animation || m.transition}`).join(', '), found.slice(0, 40));
  await j.shot(page, where);
}

main('motion', async (j) => {
  const page = await j.open({ reducedMotion: 'reduce' });
  // Not goto(): settle() finishes animations, and this journey must see them.
  await page.goto(j.urls.seeded + trainRoute.path, { waitUntil: 'load' });
  await page.waitForLoadState('networkidle', { timeout: 1500 }).catch(() => {});
  await check(j, page, 'after-navigation');
  const button = page.getByRole('button', { name: NAMES.logSet }).filter({ visible: true }).first();
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST'),
    button.click(),
  ]);
  j.check(response.ok(), 'log', `the write answered ${response.status()}`);
  await page.waitForLoadState('networkidle', { timeout: 1500 }).catch(() => {});
  await check(j, page, 'after-set-log');
  await settle(page);
});
