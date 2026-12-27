'use strict';
// Shared driving code for the journeys. Handles are roles, accessible names,
// element semantics and computed styles; never class names or layout hooks.
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const { chromium } = require('playwright-core');

const SKILL = path.resolve(__dirname, '..');
const CHROME = process.env.CHROME_PATH ||
  path.join(os.homedir(), '.cache/ms-playwright/chromium-1255/chrome-linux64/chrome');

const sh = (script, ...args) => execFileSync(path.join(SKILL, script), args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'inherit'] }).trim();

// Journey owns one instance, one browser and the evidence of one journey.
class Journey {
  constructor(name) {
    this.name = name;
    this.failures = [];
    this.notes = [];
    this.checks = 0;
    const root = process.env.EVIDENCE || path.join(SKILL, 'evidence', 'manual-' + Date.now());
    this.dir = path.join(root, name);
    fs.mkdirSync(this.dir, { recursive: true });
  }

  start() {
    this.run = sh('launch.sh').split('\n').pop();
    this.load();
  }

  load() {
    this.urls = JSON.parse(fs.readFileSync(path.join(this.run, 'ready.json'), 'utf8'));
    this.seed = JSON.parse(fs.readFileSync(path.join(this.run, 'seed.json'), 'utf8'));
  }

  restart() {
    sh('stop.sh', this.run);
    sh('launch.sh', this.run);
    this.load();
  }

  async open(options = {}) {
    this.browser = this.browser || await chromium.launch({ executablePath: CHROME });
    const context = await this.browser.newContext({
      viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true,
      colorScheme: 'dark', serviceWorkers: 'block', locale: 'es-ES', ...options,
    });
    context.setDefaultTimeout(5000);
    // INJECT_JS=<file> runs a script in every page: used to build a broken (or
    // repaired) variant in the browser and see that a journey notices.
    if (process.env.INJECT_JS) await context.addInitScript({ path: path.resolve(process.env.INJECT_JS) });
    const page = await context.newPage();
    return page;
  }

  check(ok, where, message, detail) {
    this.checks++;
    if (!ok) this.failures.push({ where, message, ...(detail === undefined ? {} : { detail }) });
    return ok;
  }

  note(text) { this.notes.push(text); }

  async shot(page, name) {
    await page.screenshot({ path: path.join(this.dir, name.replace(/[^a-z0-9-]+/gi, '_') + '.png'), fullPage: true }).catch(() => {});
  }

  // routes of the seeded account; empty lists the ones that need no stored item.
  routes() {
    const s = this.seed.todaySession;
    const bodyId = findId(this.seed.body);
    const plain = ['/', '/?modo=entrenar', '/?modo=planificar', '/?modo=progreso', '/?modo=tu',
      '/plans', '/review', '/memory', '/blocks', '/meals', '/catalogue', '/landmarks', '/import',
      '/units/fix', '/sessions/past', '/coach/connectors'];
    const seeded = [...plain, `/s/${s}`, `/s/${s}?editar=1`, `/body/${bodyId}`, `/meals/${this.seed.meal}`,
      '/progress/exercise?name=press+banca'];
    return [
      ...seeded.map((p) => ({ label: p, account: 'seeded', path: p })),
      ...plain.map((p) => ({ label: 'empty:' + p, account: 'empty', path: p })),
    ];
  }

  // goto returns false, and records a failure, when the route does not render.
  // A route answering an HTML fragment is not a page: it returns 'fragment'.
  async goto(page, route) {
    const response = await page.goto(this.urls[route.account] + route.path, { waitUntil: 'load' });
    if (!this.check(response && response.status() < 400, route.label, 'route answered ' + (response && response.status()))) return false;
    const body = await response.text().catch(() => '');
    await settle(page);
    return /^\s*<!doctype/i.test(body) ? true : 'fragment';
  }

  // visit runs fn on every route and then on every opened state.
  async visit(page, fn, { states = true } = {}) {
    for (const route of this.routes()) {
      try {
        const got = await this.goto(page, route);
        if (got === 'fragment') { this.note(route.label + ' is an HTML fragment, not a page: skipped'); continue; }
        if (got) await fn(route.label, page);
      } catch (e) {
        this.check(false, route.label, 'could not check: ' + firstLine(e));
      }
    }
    if (!states) return;
    for (const [label, openState] of Object.entries(STATES)) {
      try {
        await openState(this, page);
        await fn('state:' + label, page);
      } catch (e) {
        this.check(false, 'state:' + label, 'could not open the state: ' + firstLine(e));
      }
    }
  }

  async finish() {
    if (this.browser) await this.browser.close().catch(() => {});
    if (this.run) sh('stop.sh', this.run, '--purge');
    fs.writeFileSync(path.join(this.dir, 'results.json'), JSON.stringify({
      journey: this.name, passed: this.failures.length === 0, checks: this.checks,
      failures: this.failures, notes: this.notes,
    }, null, 2));
    const verdict = this.failures.length ? 'FAIL' : 'PASS';
    console.log(`${this.name} ${verdict} checks=${this.checks} failures=${this.failures.length} results=${path.join(this.dir, 'results.json')}`);
    process.exitCode = this.failures.length ? 1 : 0;
  }
}

async function main(name, body) {
  const journey = new Journey(name);
  try {
    journey.start();
    await body(journey);
  } catch (e) {
    journey.check(false, 'harness', firstLine(e));
  } finally {
    await journey.finish();
  }
}

const firstLine = (e) => String(e && e.message || e).split('\n')[0];

function findId(value) {
  if (value && typeof value === 'object') {
    for (const [k, v] of Object.entries(value)) {
      if (/^(assessment_?id|id)$/i.test(k) && Number.isInteger(v) && v > 0) return v;
    }
    for (const v of Object.values(value)) {
      const id = findId(v);
      if (id) return id;
    }
  }
  return 0;
}

// settle waits for scripts, lazy htmx loads and fonts, not for a fixed time.
async function settle(page) {
  await page.waitForLoadState('networkidle', { timeout: 1500 }).catch(() => {});
  await page.waitForFunction(() => !document.querySelector('.htmx-request, .htmx-swapping, .htmx-settling'), null, { timeout: 3000 }).catch(() => {});
  await page.evaluate(() => document.fonts.ready.then(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))));
  // Finish running transitions so measurements are of the resting page.
  await page.evaluate(() => document.getAnimations().forEach((a) => { try { a.finish(); } catch (e) { /* endless */ } }));
}

// The user-visible names the journeys drive by. Update them here when the copy changes.
const NAMES = {
  finishOpener: /^Terminar$/,
  entryOpener: /^\s*(Registrar una serie|Ajustar)\s*$/,
  logSet: /^Registrar serie \d+$/,
  weight: /^Peso/,
  reps: /^Reps/,
  rpe: /^RPE/,
  notSaved: /no se (ha |pudo |ha podido )?(guard|registr)|sin conexi[oó]n|sin guardar|no (est[aá] )?guardad/i,
};

const finishOpener = (page) => page.getByRole('button', { name: NAMES.finishOpener }).first();
const entryOpener = (page) => page.locator('summary, button').filter({ hasText: NAMES.entryOpener }).filter({ visible: true }).first();
const openDialog = (page) => page.getByRole('dialog').filter({ visible: true }).first();
const trainRoute = { label: '/?modo=entrenar', account: 'seeded', path: '/?modo=entrenar' };

const idleTrainRoute = { label: 'empty:/?modo=entrenar', account: 'empty', path: '/?modo=entrenar' };

const STATES = {
  // The same page as /meals, with the form for a food typed by hand.
  async 'meal-by-hand'(j, page) {
    await j.goto(page, { label: '/meals?mano=1', account: 'seeded', path: '/meals?mano=1' });
    await page.getByLabel(/^Qué/).filter({ visible: true }).first().waitFor();
  },
  async 'finish-dialog'(j, page) {
    await j.goto(page, trainRoute);
    await finishOpener(page).click();
    await openDialog(page).waitFor();
    await settle(page);
  },
  // With a session running the sheet has no visible opener, so it is opened
  // on the empty account, where "Registrar una serie" is offered.
  async 'entry-sheet'(j, page) {
    await j.goto(page, idleTrainRoute);
    await entryOpener(page).click();
    await page.getByRole('textbox', { name: /^Ejercicio/ }).or(page.getByRole('combobox', { name: /^Ejercicio/ })).filter({ visible: true }).first().waitFor();
    await settle(page);
  },
  async 'past-session-error'(j, page) {
    await j.goto(page, { label: '/sessions/past', account: 'seeded', path: '/sessions/past' });
    await page.getByLabel(/Fecha/).fill(j.seed.today);
    // Skip the browser's own validation to reach the server's error page.
    await page.getByRole('button', { name: /Crear/ }).evaluate((b) => { b.form.noValidate = true; });
    await page.getByRole('button', { name: /Crear/ }).click();
    await page.getByRole('alert').filter({ visible: true }).first().waitFor();
    await settle(page);
  },
};

module.exports = { main, settle, NAMES, finishOpener, entryOpener, openDialog, trainRoute, idleTrainRoute, STATES };
