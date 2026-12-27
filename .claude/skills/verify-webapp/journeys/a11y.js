#!/usr/bin/env node
'use strict';
// axe-core, WCAG 2.x A and AA rules, on every route and opened state.
const { main } = require('../lib/verify');
const { default: AxeBuilder } = require('@axe-core/playwright');

main('a11y', async (j) => {
  const page = await j.open();
  await j.visit(page, async (where) => {
    const result = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
    j.check(result.violations.length === 0, where, result.violations.map((v) => `${v.id}(${v.nodes.length})`).join(' '),
      result.violations.map((v) => ({ id: v.id, impact: v.impact, help: v.help, nodes: v.nodes.slice(0, 8).map((n) => ({ target: n.target.join(' '), html: n.html.slice(0, 160) })) })));
    if (result.violations.length) await j.shot(page, where);
  });
});
