#!/usr/bin/env node
'use strict';
// WCAG contrast from computed styles, dark and light: text 4.5:1 (3:1 large),
// boundaries of fields and bordered buttons 3:1.
const { main } = require('../lib/verify');

const measure = () => {
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = 1;
  const g = canvas.getContext('2d', { willReadFrequently: true });
  // Any CSS colour syntax to [r, g, b, a] as the browser paints it.
  const rgba = (css) => {
    g.clearRect(0, 0, 1, 1);
    g.fillStyle = css;
    g.fillRect(0, 0, 1, 1);
    const d = g.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  const over = (top, under) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])).concat(1);
  const lum = (c) => [0, 1, 2].map((i) => c[i] / 255)
    .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
    .reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i], 0);
  const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
  const scheme = matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  const canvasColour = getComputedStyle(document.documentElement).colorScheme.includes('dark') && scheme === 'dark' ? [18, 18, 18, 1] : [255, 255, 255, 1];
  // background composes the ancestors' colours; null when an image is involved.
  const background = (element) => {
    const layers = [];
    for (let e = element; e; e = e.parentElement) {
      const s = getComputedStyle(e);
      if (s.backgroundImage !== 'none') return null;
      const c = rgba(s.backgroundColor);
      if (c[3] > 0) layers.push(c);
      if (c[3] === 1) break;
    }
    return layers.reverse().reduce((under, c) => over(c, under), canvasColour);
  };
  const opacity = (element) => { let o = 1; for (let e = element; e; e = e.parentElement) o *= Number(getComputedStyle(e).opacity); return o; };
  const shown = (e) => {
    const r = e.getBoundingClientRect();
    return e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) &&
      r.width > 1 && r.height > 1 && r.right > 0 && r.left < innerWidth;
  };
  const inactive = (e) => e.closest(':disabled, [aria-disabled=true], [inert]');
  const low = [];
  let checked = 0, skipped = 0;

  const texts = new Set();
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (n.textContent.trim() && !n.parentElement.closest('option, script, style')) texts.add(n.parentElement);
  }
  for (const e of document.querySelectorAll('input, textarea, select')) if (e.value && !['hidden', 'checkbox', 'radio'].includes(e.type)) texts.add(e);
  for (const e of texts) {
    if (!shown(e) || inactive(e)) continue;
    const bg = background(e);
    if (!bg) { skipped++; continue; }
    const s = getComputedStyle(e);
    const fg = rgba(s.color);
    fg[3] *= opacity(e);
    const size = parseFloat(s.fontSize);
    const need = size >= 24 || (size >= 18.66 && Number(s.fontWeight) >= 700) ? 3 : 4.5;
    const got = ratio(over(fg, bg), bg);
    checked++;
    if (got < need) low.push({ kind: 'text', what: (e.value || e.textContent).trim().replace(/\s+/g, ' ').slice(0, 40), ratio: Math.round(got * 100) / 100, need });
  }

  for (const e of document.querySelectorAll('input:not([type=hidden]):not([type=checkbox]):not([type=radio]), select, textarea, button, [role=button]')) {
    if (!shown(e) || inactive(e)) continue;
    const field = e.matches('input, select, textarea');
    const s = getComputedStyle(e);
    const borders = ['Top', 'Right', 'Bottom', 'Left']
      .filter((side) => parseFloat(s[`border${side}Width`]) > 0 && s[`border${side}Style`] !== 'none')
      .map((side) => rgba(s[`border${side}Color`]))
      .filter((c) => c[3] > 0);
    // A button with no border is identified by its text, checked above.
    if (!field && !borders.length) continue;
    const around = background(e.parentElement);
    const own = background(e);
    if (!around) { skipped++; continue; }
    // WCAG 1.4.11: the boundary is visible through its border or through its fill.
    const got = Math.max(own ? ratio(own, around) : 1, ...borders.map((c) => ratio(over(c, around), around)));
    checked++;
    if (got < 3) low.push({ kind: 'boundary', what: e.getAttribute('aria-label') || e.labels?.[0]?.innerText || e.innerText?.trim().slice(0, 40) || e.name || e.type, ratio: Math.round(got * 100) / 100, need: 3 });
  }
  return { checked, skipped, low };
};

main('contrast', async (j) => {
  for (const scheme of ['dark', 'light']) {
    const page = await j.open({ colorScheme: scheme });
    let skipped = 0;
    await j.visit(page, async (where) => {
      const r = await page.evaluate(measure);
      skipped += r.skipped;
      const at = `${scheme} ${where}`;
      for (const kind of ['text', 'boundary']) {
        const low = r.low.filter((l) => l.kind === kind);
        j.check(low.length === 0, at, `${low.length} low-contrast ${kind}: ` + low.slice(0, 3).map((l) => `"${l.what}" ${l.ratio}:1`).join(', '), low);
      }
      if (r.low.length) await j.shot(page, at);
    });
    if (skipped) j.note(`${scheme}: ${skipped} elements over a background image or gradient were not measured`);
    await page.context().close();
  }
});
