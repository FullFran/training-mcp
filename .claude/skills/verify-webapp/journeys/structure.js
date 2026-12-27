#!/usr/bin/env node
'use strict';
// Document language, one h1, a unique title, main and labelled nav landmarks,
// and no zoom blocking.
const { main } = require('../lib/verify');

const inspect = () => {
  const shown = (e) => e.checkVisibility({ visibilityProperty: true }) && e.getBoundingClientRect().width > 0;
  const viewport = document.querySelector('meta[name=viewport]')?.content || '';
  const max = /maximum-scale\s*=\s*([\d.]+)/.exec(viewport);
  return {
    lang: document.documentElement.lang,
    title: document.title,
    h1: [...document.querySelectorAll('h1, [role=heading][aria-level="1"]')].filter(shown).map((e) => e.innerText.trim()),
    mains: [...document.querySelectorAll('main, [role=main]')].filter(shown).length,
    navs: [...document.querySelectorAll('nav, [role=navigation]')].filter(shown)
      .filter((e) => e.getAttribute('aria-label') || e.getAttribute('aria-labelledby')).length,
    zoomBlocked: /user-scalable\s*=\s*(no|0)/i.test(viewport) || Boolean(max && Number(max[1]) < 2),
    viewport,
  };
};

main('structure', async (j) => {
  const page = await j.open();
  const titles = new Map();
  await j.visit(page, async (where) => {
    const s = await page.evaluate(inspect);
    j.check(s.lang === 'es', where, `lang is "${s.lang}"`);
    j.check(s.h1.length === 1, where, `${s.h1.length} visible h1`, s.h1);
    j.check(s.mains === 1, where, `${s.mains} visible main landmarks`);
    j.check(s.navs >= 1, where, 'no visible labelled nav');
    j.check(!s.zoomBlocked, where, 'viewport blocks zoom: ' + s.viewport);
    j.check(s.title.trim() !== '', where, 'empty title');
    // The empty account shows the same pages, so only seeded titles must differ.
    if (!where.startsWith('empty:')) titles.set(where, s.title);
  }, { states: false });
  for (const [where, title] of titles) {
    const same = [...titles].filter(([w, t]) => t === title && w !== where).map(([w]) => w);
    j.check(same.length === 0, where, `title "${title}" is shared with ${same.length} other pages`, same);
  }
});
