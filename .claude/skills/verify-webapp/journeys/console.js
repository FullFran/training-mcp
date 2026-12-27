#!/usr/bin/env node
'use strict';
// Every route and opened state runs clean: no console error, no uncaught
// error, and no same-origin page or asset that fails to load.
const { main, settle } = require('../lib/verify');

main('console', async (j) => {
  const page = await j.open();
  const own = (url) => Object.values(j.urls).some((base) => typeof base === 'string' && url.startsWith(base));
  let problems = [];
  page.on('console', (m) => {
    // The network listeners below report failed loads, with their address.
    if (m.type() === 'error' && !/^Failed to load resource/.test(m.text())) problems.push('console: ' + m.text());
  });
  page.on('pageerror', (e) => problems.push('uncaught: ' + e.message));
  page.on('requestfailed', (r) => {
    const why = r.failure()?.errorText || '';
    // Leaving a page cancels what it was still loading.
    if (own(r.url()) && why !== 'net::ERR_ABORTED') problems.push(`failed: ${r.method()} ${path(r.url())} ${why}`);
  });
  page.on('response', (r) => {
    // A refused form answers 4xx with its page on purpose; a server error
    // never is.
    const get = r.request().method() === 'GET';
    if (own(r.url()) && (r.status() >= 500 || (get && r.status() >= 400))) problems.push(`${r.status()}: ${r.request().method()} ${path(r.url())}`);
  });
  const path = (url) => { const u = new URL(url); return u.pathname + u.search; };

  await j.visit(page, async (where) => {
    await settle(page);
    const found = [...new Set(problems)];
    problems = [];
    j.check(found.length === 0, where, `${found.length} problems: ` + found.slice(0, 3).join(' | '), found);
    if (found.length) await j.shot(page, where);
  });
  j.check(problems.length === 0, 'after the last page', problems.slice(0, 3).join(' | '), problems);
});
