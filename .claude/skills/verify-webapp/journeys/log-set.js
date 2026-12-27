#!/usr/bin/env node
'use strict';
// Complete the next set, restart the server, read it back in the session
// history; then try it offline and require a visible "not saved" message;
// then lose the response of a stored set and require the retry to add nothing.
const { main, settle, NAMES, trainRoute } = require('../lib/verify');

const RETRY = /^Reintentar$/;
// Two more marker sets, for the lost responses.
const LOST = { weight: '97.5', reps: '3', rpe: '9', shows: /97[.,]5(?!\d)/ };
const SHEET = { exercise: 'remo', weight: '62.5', reps: '7', shows: /62[.,]5(?!\d)/ };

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

// The number of sets of a session, as its history page counts them.
async function setCount(page) {
  const found = (await page.locator('body').textContent()).match(/sus (\d+) series?/);
  if (!found) throw new Error('the history page does not count its sets');
  return Number(found[1]);
}

// loseResponse lets the next set post reach the server and drops what it
// answers, as a connection cut after the write. It returns the server's status.
async function loseResponse(page) {
  let status = null;
  await page.route(/\/sets$/, async (route) => {
    if (status !== null) return route.continue();
    const response = await route.fetch();
    status = response.status();
    await route.abort('failed');
  });
  return () => status;
}

// retry taps "Reintentar" and waits for the server's answer.
async function retry(j, page, where) {
  const button = page.getByRole('button', { name: RETRY }).filter({ visible: true }).first();
  const offered = await button.waitFor().then(() => true, () => false);
  if (!j.check(offered, where, 'no retry is offered after the lost response')) return false;
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST'),
    button.click(),
  ]);
  await settle(page);
  return j.check(response.ok(), where, `the retry answered ${response.status()}`);
}

async function lostResponseOnRow(j, page) {
  const where = 'lost response';
  await historyText(j, page);
  const before = await setCount(page);
  await j.goto(page, trainRoute);
  const button = await fillNextSet(page, LOST);
  const status = await loseResponse(page);
  await button.click();
  if (!await retry(j, page, where)) return;
  await j.shot(page, '5-retried');
  j.check(status() === 200, where, `the dropped post was not handled: ${status()}`);
  j.check(LOST.shows.test(await page.locator('body').innerText()), where, 'the retried set is not shown on the workout');
  const history = await historyText(j, page);
  await j.shot(page, '6-history-after-retry');
  j.check(LOST.shows.test(history), where, 'the retried set is not in the session history');
  const added = await setCount(page) - before;
  j.check(added === 1, where, `the set was stored ${added} times`);
  await page.unroute(/\/sets$/);
}

// The same through the entry sheet. A running session hides the sheet's opener,
// so it is clicked without being shown. (The empty account cannot be used: the
// harness gives it no user row, which a stored key refers to.)
async function lostResponseOnSheet(j, page) {
  const where = 'lost response in the sheet';
  await historyText(j, page);
  const before = await setCount(page);
  await j.goto(page, trainRoute);
  await page.getByRole('button', { name: NAMES.entryOpener, includeHidden: true }).first().dispatchEvent('click');
  const sheet = page.getByRole('dialog').filter({ visible: true }).first();
  await sheet.getByRole('combobox', { name: /^Ejercicio/ }).or(sheet.getByRole('textbox', { name: /^Ejercicio/ })).fill(SHEET.exercise);
  await sheet.getByRole('spinbutton', { name: NAMES.weight }).fill(SHEET.weight);
  await sheet.getByRole('spinbutton', { name: NAMES.reps }).fill(SHEET.reps);
  const status = await loseResponse(page);
  await sheet.getByRole('button', { name: /^Añadir serie$/ }).click();
  if (!await retry(j, page, where)) return;
  await j.shot(page, '7-sheet-retried');
  j.check(status() === 200, where, `the dropped post was not handled: ${status()}`);
  j.check(await sheet.isHidden(), where, 'the sheet is still open after the retry saved the set');
  j.check(SHEET.shows.test(await historyText(j, page)), where, 'the retried set is not in the session history');
  const added = await setCount(page) - before;
  j.check(added === 1, where, `the set was stored ${added} times`);
  await page.unroute(/\/sets$/);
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

  await lostResponseOnRow(j, page);
  await lostResponseOnSheet(j, page);
});
