#!/usr/bin/env node
'use strict';
// Complete the next set, restart the server, read it back in the session
// history; then try it offline and require a visible "not saved" message.
const { main, settle, NAMES, trainRoute } = require('../lib/verify');

// Values no seeded set has, so finding them proves this run stored them.
const STORED = { weight: '83.5', reps: '5', rpe: '9', shows: /83[.,]5(?!\d)\D{0,12}5(?!\d)/ };
const OFFLINE = { weight: '91.5', reps: '4', rpe: '9', shows: /91[.,]5(?!\d)/ };

async function historyText(j, page) {
  const route = { label: 'session history', account: 'seeded', path: `/s/${j.seed.todaySession}` };
  if (!await j.goto(page, route)) throw new Error('session history did not load');
  return page.locator('body').innerText();
}

// fillNextSet types the values beside the next set's button and returns it.
async function fillNextSet(page, values) {
  const button = page.getByRole('button', { name: NAMES.logSet }).filter({ visible: true }).first();
  await button.waitFor();
  const row = button.locator('xpath=ancestor::*[.//input[@type="number"]][1]');
  for (const [field, value] of [[NAMES.weight, values.weight], [NAMES.reps, values.reps], [NAMES.rpe, values.rpe]]) {
    await row.getByRole('spinbutton', { name: field }).fill(value);
  }
  return button;
}

main('log-set', async (j) => {
  let page = await j.open();
  j.check(!STORED.shows.test(await historyText(j, page)), 'before', 'the marker set already exists');

  await j.goto(page, trainRoute);
  const button = await fillNextSet(page, STORED);
  await j.shot(page, '1-filled');
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST'),
    button.click(),
  ]);
  await settle(page);
  await j.shot(page, '2-logged');
  j.check(response.ok(), 'log', `the write answered ${response.status()}`);
  await page.context().close();

  j.restart();
  page = await j.open();
  j.check(STORED.shows.test(await historyText(j, page)), 'after restart', 'the logged set 83.5 x 5 is not in the session history');
  await j.shot(page, '3-history-after-restart');

  await j.goto(page, trainRoute);
  const offline = await fillNextSet(page, OFFLINE);
  await page.context().setOffline(true);
  await offline.click();
  const message = page.getByRole('alert').or(page.getByRole('status')).filter({ hasText: NAMES.notSaved, visible: true }).first();
  const shown = await message.waitFor({ timeout: 5000 }).then(() => true, () => false);
  await j.shot(page, '4-offline');
  j.check(shown, 'offline', 'no visible status or alert says the set was not saved');
  await page.context().setOffline(false);
  j.check(!OFFLINE.shows.test(await historyText(j, page)), 'offline', 'the offline set reached the server: the test was not offline');
});
