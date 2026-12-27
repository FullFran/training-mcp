// Entry-speed helpers. Everything here is progressive enhancement: the form
// posts and works with JavaScript disabled, this just removes taps.
(function () {
  'use strict';

  const base = document.body.dataset.base || '';
  const form = document.getElementById('entry');
  const exercise = document.getElementById('exercise');
  const weight = document.getElementById('weight');
  const reps = document.getElementById('reps');
  const repeat = document.getElementById('repeat');
  const previous = document.getElementById('previous');

  let info = {};
  const infoTag = document.getElementById('exercise-info');
  if (infoTag) {
    try { info = JSON.parse(infoTag.textContent) || {}; } catch (e) { info = {}; }
  }

  // The person's default weight unit: every weight the page shows is in it.
  const unitDefault = document.body.dataset.unit || 'kg';
  const entryUnit = () => {
    const u = form && form.querySelector('input[name="weight_unit"]');
    return u ? u.value : unitDefault;
  };

  // --- feedback ------------------------------------------------------------
  // One persistent live region says what happened: a set saved, a write that
  // did not arrive, the end of the rest.
  const toast = document.getElementById('toast');
  let toastTimer = null;
  function announce(message, kind) {
    if (!toast) return;
    toast.textContent = '';
    toast.classList.toggle('error', kind === 'error');
    clearTimeout(toastTimer);
    // Emptied first so the same message twice is announced twice.
    toastTimer = setTimeout(() => {
      toast.textContent = message;
      toastTimer = setTimeout(() => { toast.textContent = ''; }, kind === 'error' ? 8000 : 4000);
    }, 50);
  }

  const SET_FAILED = 'No se ha podido guardar la serie. Inténtalo de nuevo.';
  const CHANGE_FAILED = 'No se ha podido guardar el cambio. Inténtalo de nuevo.';
  const isSetLog = (config) => Boolean(config) && /\/sets$/.test(config.path);

  // A write that hangs on gym wifi must end in an error, not in silence.
  if (window.htmx) window.htmx.config.timeout = 15000;

  // --- one key per set -------------------------------------------------------
  // A response can be lost after the server stored the set, so each set is sent
  // with a key that every retry repeats; the server stores a key once. A row's
  // form logs one set; the entry sheet serves any, so its keys go by exercise.
  const setKeys = new WeakMap();
  function newKey() {
    if (window.crypto.randomUUID) return window.crypto.randomUUID();
    // randomUUID needs a secure context; getRandomValues does not.
    return Array.from(window.crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
  }
  function setKeyFor(setForm) {
    let keys = setKeys.get(setForm);
    if (!keys) setKeys.set(setForm, keys = new Map());
    const field = setForm.querySelector('input[name="exercise"]');
    const name = field ? field.value.trim().toLowerCase() : '';
    if (!keys.has(name)) keys.set(name, newKey());
    return keys.get(name);
  }
  document.body.addEventListener('htmx:configRequest', (event) => {
    const d = event.detail;
    if (d.verb === 'get' || !isSetLog(d)) return;
    const setForm = d.elt.closest('form');
    if (setForm) d.headers['Idempotency-Key'] = setKeyFor(setForm);
  });

  // Only one set is in flight at a time: a second response would swap into a
  // panel that is already gone, and a second tap would log the set twice.
  let saving = false;
  document.body.addEventListener('htmx:beforeRequest', (event) => {
    const config = event.detail.requestConfig;
    if (!config || config.verb === 'get') return;
    if (isSetLog(config)) {
      if (saving) {
        event.preventDefault();
        announce('Guardando la serie anterior. Espera un momento.');
        return;
      }
      saving = true;
      const xhr = event.detail.xhr;
      const sent = event.detail.elt.closest('form');
      xhr.addEventListener('loadend', () => {
        saving = false;
        // Confirmed saved: the next post from this form is another set.
        if (sent && xhr.status >= 200 && xhr.status < 300) setKeys.delete(sent);
      });
    }
    const form = event.detail.elt.closest('form');
    if (form) form.querySelectorAll('.retry-box').forEach((el) => el.remove());
  });

  // Nothing is swapped on a failure, so what was typed stays; the message and
  // its retry sit next to it.
  function failed(event) {
    const config = event.detail.requestConfig;
    if (!config || config.verb === 'get') return;
    const elt = event.detail.elt;
    const message = isSetLog(config) ? SET_FAILED : CHANGE_FAILED;
    announce(message, 'error');
    if (!elt || elt === document.body) {
      // The page's live region is inert behind the open sheet (a setup note
      // that did not save), so the sheet says it itself.
      const note = document.querySelector('#entry .note-edit');
      if (entrySheet && entrySheet.open && note) {
        const box = document.createElement('p');
        box.className = 'retry-box';
        box.setAttribute('role', 'alert');
        box.textContent = message;
        note.after(box);
      }
      return;
    }
    const form = elt.closest('form');
    const host = form || elt.parentElement;
    host.querySelectorAll('.retry-box').forEach((el) => el.remove());
    const box = document.createElement('div');
    box.className = 'retry-box';
    const text = document.createElement('span');
    text.textContent = message;
    // Inside a modal dialog the page's live region is inert.
    if (elt.closest('dialog')) text.setAttribute('role', 'alert');
    const retry = document.createElement('button');
    retry.type = 'button';
    retry.className = 'btn mini';
    retry.textContent = 'Reintentar';
    retry.addEventListener('click', () => {
      box.remove();
      if (form) form.requestSubmit();
      else elt.click();
    });
    box.append(text, retry);
    if (!form) elt.after(box);
    else if (form.id === 'entry') form.querySelector('button[type="submit"]').before(box);
    else form.appendChild(box);
    if (form && form.id === 'entry') openSheet();
    box.scrollIntoView({ block: 'nearest' });
  }
  ['htmx:sendError', 'htmx:responseError', 'htmx:timeout'].forEach((name) => {
    document.body.addEventListener(name, failed);
  });

  // Destructive actions ask in the app's own dialog, not the browser's.
  document.body.addEventListener('htmx:confirm', (event) => {
    const dialog = document.getElementById('confirm');
    const question = event.detail.question;
    if (!question || !window.appConfirm || !dialog) return;
    event.preventDefault();
    window.appConfirm(question, /^¿Quitar/.test(question) ? 'Sí, quitar' : 'Sí, borrar')
      .then((ok) => { if (ok) event.detail.issueRequest(true); });
  });

  // The entry sheet is a modal dialog: the browser keeps the page behind
  // inert, closes it on Escape and gives the focus back to the opener. The
  // dialog itself takes the focus, so the keyboard does not pop up.
  const entrySheet = document.getElementById('wk-sheet');
  function openSheet() {
    if (!entrySheet || entrySheet.open) return;
    entrySheet.showModal();
    entrySheet.focus();
  }
  function closeSheet() {
    if (entrySheet && entrySheet.open) entrySheet.close();
  }
  const sheetOpener = document.getElementById('wk-open');
  if (sheetOpener) sheetOpener.addEventListener('click', openSheet);
  // A retry found its set stored with other values: show the panel's message.
  document.body.addEventListener('set-already-saved', closeSheet);

  // Steppers of the set rows: plate jumps for weight, one for reps.
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('.row-step');
    if (!btn) return;
    const row = btn.closest('form');
    const input = row.querySelector('input[name="' + btn.dataset.field + '"]');
    const unit = row.querySelector('input[name="weight_unit"]');
    const step = btn.dataset.field === 'reps' ? 1 : (unit && unit.value === 'lb' ? 5 : 2.5);
    const next = (parseFloat(input.value) || 0) + parseFloat(btn.dataset.delta) * step;
    input.value = Math.max(parseFloat(input.min) || 1, Math.round(next * 100) / 100);
    input.dispatchEvent(new Event('input', { bubbles: true }));
    buzz(8);
  });

  const buzz = (ms) => { if (navigator.vibrate) navigator.vibrate(ms); };
  const num = (v) => Math.round(parseFloat(v) * 100) / 100;

  function setRPE(value) {
    const el = document.getElementById('rpe-' + value);
    if (el) el.checked = true;
  }

  function fill(data) {
    if (!data || !data.exercise) return;
    exercise.value = data.exercise;
    // Stored weights can carry float noise (65.77089365): two decimals at most.
    if (data.weight) weight.value = num(data.weight);
    if (data.reps) reps.value = data.reps;
    if (data.rpe) setRPE(data.rpe);
    showPrevious();
    syncQuick();
  }

  // Loads a planned exercise's prescription: the exercise, the middle of the
  // target rep range and the target RPE, plus a weight, which the plan
  // deliberately does not prescribe: today's latest set of it when there is
  // one, else last time's ("last time" skips today).
  function fillPlanned(item) {
    const name = item.dataset.exercise;
    const known = info[name] || {};
    fill({
      exercise: name,
      weight: item.dataset.todayWeight || (known.last ? known.weight : null),
      reps: item.dataset.reps !== '0' ? item.dataset.reps : null,
      rpe: item.dataset.rpe !== '0' ? item.dataset.rpe : null
    });
  }

  const plannedItem = (name) => Array.from(document.querySelectorAll('.planned li'))
    .find((li) => li.dataset.exercise === name) || null;

  // --- pinned workout card -------------------------------------------------
  // The bar above the chat shows what is loaded in the entry form and logs it
  // in one tap through that same form, so nothing about logging is duplicated.
  const card = document.getElementById('workout');
  const quick = document.getElementById('wk-log');
  const now = document.getElementById('wk-now');

  function checkedRPE() {
    const c = form && form.querySelector('input[name="rpe"]:checked');
    return c ? c.value : '';
  }

  function syncQuick() {
    if (!quick || !exercise) return;
    const name = (exercise.value || '').trim();
    quick.hidden = !name;
    if (!name) return;
    const rpe = checkedRPE();
    const what = weight.value + ' ' + entryUnit() + ' × ' + reps.value + (rpe ? ' @' + rpe : '');
    quick.textContent = '✓ ' + what;
    quick.setAttribute('aria-label', 'Registrar ' + name + ', ' + what);
    if (now) {
      now.textContent = '';
      const strong = document.createElement('strong');
      strong.textContent = name;
      now.appendChild(strong);
      const panel = document.getElementById('panel');
      if (panel && panel.dataset.next === name && panel.dataset.nextRx) {
        now.appendChild(document.createTextNode(' · ' + panel.dataset.nextRx));
      }
    }
  }

  // With nothing typed, the card offers what comes next in the plan, or else
  // the last set again.
  function prefill() {
    if (!exercise || (exercise.value || '').trim()) return;
    const panel = document.getElementById('panel');
    if (!panel) return;
    const item = panel.dataset.next && plannedItem(panel.dataset.next);
    if (item) { fillPlanned(item); return; }
    if (panel.dataset.lastExercise) {
      fill({
        exercise: panel.dataset.lastExercise,
        weight: panel.dataset.lastWeight,
        reps: panel.dataset.lastReps,
        rpe: panel.dataset.lastRpe
      });
    }
  }

  if (quick && form) {
    quick.addEventListener('click', () => {
      if (!form.checkValidity()) {
        openSheet();
        form.reportValidity();
        return;
      }
      form.requestSubmit();
    });
    form.addEventListener('input', syncQuick);
    form.addEventListener('change', syncQuick);
  }

  // Shows what was done last time for the exercise being entered, plus the
  // standing record. This is the number you are trying to beat.
  function showPrevious() {
    if (!previous) return;
    const entry = info[(exercise.value || '').trim().toLowerCase()];
    if (!entry) { previous.hidden = true; return; }
    const bits = [];
    if (entry.last) {
      bits.push(`Anterior: <strong>${num(entry.weight)} ${entry.unit} × ${entry.last.reps} @${entry.last.rpe_imputed ? '?' : num(entry.last.rpe)}</strong> (${entry.last.date})`);
    }
    if (entry.best) bits.push(`Récord 1RM est. <strong>${entry.best} ${entry.unit}</strong>`);
    if (entry.suggest && entry.delta) {
      const s = entry.suggest;
      const sign = entry.delta > 0 ? '+' : '';
      bits.push(`<button type="button" class="suggest" data-weight="${entry.suggested}" data-unit="${entry.unit}" title="${s.reason}">→ ${entry.suggested} ${entry.unit} (${sign}${entry.delta})</button>`);
    }
    if (entry.group) bits.push(entry.group);
    let html = bits.join(' · ');
    // The setup note goes on its own line: it is an instruction, not a stat.
    if (entry.note) html += `<span class="note-line">🛠 ${entry.note}</span>`;
    if (!html) { previous.hidden = true; return; }
    previous.innerHTML = html;
    previous.hidden = false;
    const noteInput = document.getElementById('note');
    if (noteInput) noteInput.value = entry.note || '';
  }

  // Accepting the suggested load is one tap; it is never applied on its own.
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('.suggest');
    if (!btn) return;
    weight.value = btn.dataset.weight;
    setUnit(form, btn.dataset.unit);
    syncQuick();
    buzz(8);
  });

  // Saving a setup note is deliberately its own action: it belongs to the
  // exercise for good, not to the set being logged.
  const saveNote = document.getElementById('save-note');
  if (saveNote) {
    saveNote.addEventListener('click', () => {
      const name = (exercise.value || '').trim();
      if (!name || !window.htmx) return;
      window.htmx.ajax('POST', base + '/note', {
        target: '#panel', swap: 'outerHTML',
        values: { exercise: name, note: document.getElementById('note').value }
      });
      buzz(8);
    });
  }

  // Within a superset you move straight to the next exercise of the round, so
  // the next one is pre-loaded and the rest timer is held back. Finishing the
  // round (wrapping back to its first pending exercise) pre-loads it and rests.
  function nextInSuperset(justLogged) {
    const items = Array.from(document.querySelectorAll('.planned li'));
    const current = items.find((li) => li.dataset.exercise === justLogged);
    if (!current || !current.dataset.superset) return null;
    const round = items.filter((li) => li.dataset.superset === current.dataset.superset);
    const from = round.indexOf(current);
    for (let i = 1; i <= round.length; i++) {
      const candidate = round[(from + i) % round.length];
      if (candidate !== current && !candidate.classList.contains('ok') && !candidate.classList.contains('skipped')) {
        return { item: candidate, newRound: from + i >= round.length };
      }
    }
    return null;
  }

  // Steppers. Weight moves in 2.5 kg jumps by default because that is the
  // smallest plate pair on most racks; reps move by 1.
  document.addEventListener('click', (event) => {
    const pad = event.target.closest('.pad');
    if (!pad) return;
    const stepper = pad.closest('.stepper');
    const input = document.getElementById(stepper.dataset.target);
    const step = parseFloat(stepper.dataset.step);
    const min = parseFloat(stepper.dataset.min);
    const delta = parseFloat(pad.dataset.delta) * step;
    const next = Math.round(((parseFloat(input.value) || 0) + delta) * 100) / 100;
    input.value = next < min ? min : next;
    syncQuick();
    buzz(8);
  });

  // Quick-pick chips restore the whole last set for that exercise, which is the
  // common case: same movement, same load, next set.
  document.addEventListener('click', (event) => {
    const chip = event.target.closest('.chip');
    if (!chip) return;
    fill({
      exercise: chip.dataset.exercise,
      weight: chip.dataset.weight,
      reps: chip.dataset.reps,
      rpe: chip.dataset.rpe
    });
    buzz(8);
  });

  // Anything not preloaded is fetched once and cached, so picking a rarely
  // used exercise from the catalogue still shows its history and setup note.
  const pending = {};
  function ensureInfo(name) {
    if (!name || name in info || name in pending) return;
    pending[name] = true;
    fetch(base + '/exercise-info?name=' + encodeURIComponent(name))
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (data) { info[name] = data; showPrevious(); }
      })
      .catch(() => {});
  }

  if (exercise) {
    exercise.addEventListener('input', () => {
      ensureInfo((exercise.value || '').trim().toLowerCase());
      showPrevious();
    });
  }

  // The "⋯" opens per-exercise adjustments. Kept behind a tap so the checklist
  // stays readable at a glance mid-set.
  document.addEventListener('click', (event) => {
    const more = event.target.closest('.more');
    if (!more) return;
    event.stopPropagation();
    const box = more.parentElement.querySelector('.item-actions');
    document.querySelectorAll('.item-actions').forEach((el) => { if (el !== box) el.hidden = true; });
    box.hidden = !box.hidden;
    buzz(8);
  });

  // Substitution asks for the replacement, then posts it like any other action.
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('.swap');
    if (!btn) return;
    event.stopPropagation();
    // The picker (picker.js) chooses the replacement; a prompt is the fallback.
    if (window.openExercisePicker) {
      window.openExercisePicker({ mode: 'swap', exercise: btn.dataset.exercise });
      return;
    }
    const replacement = window.prompt('¿Por qué ejercicio lo sustituyes?', '');
    if (!replacement || !replacement.trim()) return;
    if (!window.htmx) return;
    window.htmx.ajax('POST', base + '/plan/item', {
      target: '#panel',
      swap: 'outerHTML',
      values: { action: 'swap', exercise: btn.dataset.exercise, replacement: replacement.trim() }
    });
  });

  // Tapping a planned exercise loads its prescription: the exercise, the middle
  // of the target rep range and the target RPE, plus last time's weight, which
  // the plan deliberately does not prescribe.
  document.addEventListener('click', (event) => {
    const item = event.target.closest('.planned > li');
    if (!item) return;
    if (event.target.closest('.more, .item-actions, .ex-body')) return;
    fillPlanned(item);
    buzz(8);
    document.getElementById('entry').scrollIntoView({ behavior: 'smooth', block: 'start' });
  });

  // «+ Añadir serie» adds a row to a card's table, with the values of the row
  // before it (the previous set is the best guess for the next one).
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('.add-row');
    if (!btn) return;
    const table = btn.closest('.ex-body').querySelector('.set-table');
    const tpl = table.querySelector('template.row-tpl');
    if (!tpl) return;
    const li = tpl.content.firstElementChild.cloneNode(true);
    const n = table.querySelectorAll('.set-row.done, .set-row.pending, .set-row.added').length + 1;
    li.querySelector('.set-n').textContent = String(n);
    li.querySelectorAll('[aria-label]').forEach((el) => {
      el.setAttribute('aria-label', el.getAttribute('aria-label').replace(/\d+$/, String(n)));
    });
    const kind = li.querySelector('.type-toggle');
    if (kind) {
      kind.dataset.n = String(n);
      kind.setAttribute('aria-label', 'Serie ' + n + ': tocar para marcar calentamiento');
    }
    const before = Array.from(table.querySelectorAll('.set-row.pending, .set-row.added')).pop();
    if (before) {
      ['weight_kg', 'reps', 'rpe'].forEach((name) => {
        const from = before.querySelector('input[name="' + name + '"]');
        const to = li.querySelector('input[name="' + name + '"]');
        if (from && to && from.value) to.value = from.value;
      });
    }
    table.insertBefore(li, tpl);
    if (window.htmx) window.htmx.process(li);
    buzz(8);
  });

  // Tapping a row's number marks it as a warm-up (W) and back; a warm-up is
  // logged with category=warmup and never counts.
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('.type-toggle');
    if (!btn) return;
    const row = btn.closest('.set-row');
    const input = row && row.querySelector('input[name="category"]');
    if (!input) return;
    const warm = input.value !== 'warmup';
    input.value = warm ? 'warmup' : '';
    row.classList.toggle('warmup', warm);
    btn.querySelector('.set-n').textContent = warm ? 'W' : btn.dataset.n;
    btn.setAttribute('aria-pressed', String(warm));
    btn.setAttribute('aria-label', warm
      ? 'Calentamiento: tocar para serie normal'
      : 'Serie ' + btn.dataset.n + ': tocar para marcar calentamiento');
    buzz(8);
  });

  // --- inline edit -------------------------------------------------------
  // Turns a logged set into an editable row so a mistyped weight does not need
  // deleting and re-entering.
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('.edit');
    if (!btn) return;
    const li = btn.closest('li');
    if (li.querySelector('form')) return;
    const f = document.createElement('form');
    f.className = 'edit-form wide-edit';
    f.setAttribute('hx-post', `${base}/sets/${li.dataset.setId}/update`);
    f.setAttribute('hx-target', '#panel');
    f.setAttribute('hx-swap', 'outerHTML');
    const field = (label, input, cls) => `<label class="fld${cls || ''}"><span>${label}</span>${input}</label>`;
    f.innerHTML =
      field('Peso', `<input name="weight_kg" type="number" step="${unitDefault === 'lb' ? '0.1' : '0.5'}" min="${unitDefault === 'lb' ? '0.1' : '0.5'}" inputmode="decimal" value="${li.dataset.weight}">`) +
      `<input type="hidden" name="weight_unit" value="${unitDefault}">` +
      field('Reps', `<input name="reps" type="number" step="1" min="1" inputmode="numeric" value="${li.dataset.reps}">`) +
      field('RPE', `<input name="rpe" type="number" step="0.5" min="1" max="10" inputmode="decimal" value="${li.dataset.rpe}">`) +
      `<button type="button" class="unit-toggle" data-unit-toggle aria-label="Unidad del peso: ${unitDefault}. Tocar para cambiarla">${unitDefault}</button>` +
      field('Técnica', `<input name="technique" type="text" list="techniques" value="${li.dataset.technique || ''}">`, ' tech-field') +
      `<input type="hidden" name="category" value="working">` +
      `<label class="warmup-toggle"><input type="checkbox" name="category" value="warmup"${li.dataset.category === 'warmup' ? ' checked' : ''}> Calent.</label>` +
      `<button type="submit" class="ok">Guardar</button>` +
      `<button type="button" class="del" hx-post="${base}/sets/${li.dataset.setId}/delete" hx-target="#panel" hx-swap="outerHTML" hx-confirm="¿Borrar esta serie?" aria-label="Borrar serie">Borrar</button>`;
    li.appendChild(f);
    // A weight left as shown, in the unit shown, is not sent: the stored kg
    // stays exactly as it was (a value shown in lb is rounded to 0.1 lb).
    const shown = li.dataset.weight;
    f.addEventListener('submit', () => {
      const w = f.querySelector('input[name="weight_kg"]');
      const u = f.querySelector('input[name="weight_unit"]');
      const same = w.value === shown && u.value === unitDefault;
      w.disabled = same;
      u.disabled = same;
    });
    if (window.htmx) window.htmx.process(f);
    f.querySelector('input').focus();
  });

  // --- weight units --------------------------------------------------------
  // Each weight input has a kg/lb toggle that starts on the person's default.
  // A tap changes the unit of the number typed, never the number, so a past
  // set really lifted in lb is fixed by keeping its number and choosing lb.
  function setUnit(scope, unit) {
    if (!scope || (unit !== 'kg' && unit !== 'lb')) return;
    scope.querySelectorAll('input[name="weight_unit"]').forEach((u) => { u.value = unit; });
    scope.querySelectorAll('[data-unit-toggle]').forEach((b) => {
      b.textContent = unit;
      b.setAttribute('aria-label', 'Unidad del peso: ' + unit + '. Tocar para cambiarla');
      b.classList.toggle('other', unit !== unitDefault);
    });
    scope.querySelectorAll('[data-unit-label]').forEach((l) => { l.textContent = unit; });
    scope.querySelectorAll('input[name="weight_kg"]').forEach((w) => {
      w.step = unit === 'lb' ? '0.1' : '0.25';
      w.min = unit === 'lb' ? '0.1' : '0.5';
    });
  }
  document.addEventListener('click', (event) => {
    const btn = event.target.closest('[data-unit-toggle]');
    if (!btn) return;
    const scope = btn.closest('form');
    const u = scope && scope.querySelector('input[name="weight_unit"]');
    if (!u) return;
    setUnit(scope, u.value === 'lb' ? 'kg' : 'lb');
    if (scope === form) syncQuick();
    buzz(8);
  });

  // --- rest timer --------------------------------------------------------
  // The target lives on the server, shared with the agent; localStorage only
  // remembers it for a page served without one.
  const restBar = document.getElementById('rest');
  const restTime = document.getElementById('rest-time');
  const restNext = document.getElementById('rest-next');
  const REST_KEY = 'rest-seconds';
  const served = parseInt(document.body.dataset.restTarget || '', 10);
  let restDefault = served > 0 ? served : parseInt(localStorage.getItem(REST_KEY) || '120', 10);
  localStorage.setItem(REST_KEY, String(restDefault));
  // Tú's stepper changes the target too; the next rest starts from it.
  document.addEventListener('rest:target', (event) => {
    restDefault = event.detail;
    localStorage.setItem(REST_KEY, String(restDefault));
  });
  let remaining = 0;
  let ticker = null;
  // Signed-in pages carry a CSRF token every write must echo.
  const csrfMeta = document.querySelector('meta[name="csrf-token"]');
  const csrf = csrfMeta ? csrfMeta.content : '';

  // What comes next, shown on the rest bar so one glance says what to load.
  function paintNext() {
    if (!restNext) return;
    const panel = document.getElementById('panel');
    const name = panel && panel.dataset.next;
    restNext.hidden = !name;
    if (!name) return;
    restNext.textContent = 'Siguiente: ';
    const strong = document.createElement('strong');
    strong.textContent = name;
    restNext.appendChild(strong);
    if (panel.dataset.nextRx) restNext.appendChild(document.createTextNode(' · ' + panel.dataset.nextRx));
  }

  function paint() {
    if (!restTime) return;
    const m = Math.floor(Math.abs(remaining) / 60);
    const s = Math.abs(remaining) % 60;
    restTime.textContent = (remaining < 0 ? '-' : '') + m + ':' + String(s).padStart(2, '0');
    restBar.classList.toggle('done', remaining <= 0);
    const label = restBar.querySelector('.rest-label');
    if (label) label.textContent = remaining <= 0 ? 'Descanso terminado' : 'Descanso';
  }

  function stopRest() {
    clearInterval(ticker);
    ticker = null;
    restBar.hidden = true;
  }

  // The set this rest follows and when it began, so stopping it can store
  // how long the person really rested.
  let restSet = 0;
  let restBegan = 0;

  // The person stopped the rest: keep how long it was, on the set it followed.
  // Best effort, like the target: offline, the timer still stops.
  function recordRest() {
    if (!restSet || !ticker) return;
    const seconds = Math.max(0, Math.round((Date.now() - restBegan) / 1000));
    fetch(base + '/rest/stop', {
      method: 'POST',
      headers: Object.assign(
        { 'Content-Type': 'application/x-www-form-urlencoded' },
        csrf ? { 'X-CSRF-Token': csrf } : {}
      ),
      body: 'set_id=' + restSet + '&seconds=' + seconds
    }).catch(() => {});
    restSet = 0;
  }

  // elapsed is how long ago the last set was logged, by the server's clock.
  function startRest(elapsed) {
    if (!restBar) return;
    restSet = lastSetId();
    restBegan = Date.now() - (elapsed || 0) * 1000;
    remaining = restDefault - (elapsed || 0);
    restBar.hidden = false;
    paintNext();
    paint();
    clearInterval(ticker);
    ticker = setInterval(() => {
      remaining -= 1;
      paint();
      if (remaining === 0) {
        buzz([120, 80, 120]);
        announce('Descanso terminado.');
      }
      if (remaining <= -30) stopRest();
    }, 1000);
  }

  if (restBar) {
    restBar.addEventListener('click', (event) => {
      const adj = event.target.closest('.rest-adj');
      if (adj) {
        const delta = parseInt(adj.dataset.delta, 10);
        // Adjusting mid-rest also becomes the new default for next time.
        restDefault = Math.min(900, Math.max(30, restDefault + delta));
        localStorage.setItem(REST_KEY, String(restDefault));
        document.dispatchEvent(new CustomEvent('rest:target', { detail: restDefault }));
        // Best effort: offline, the phone keeps its own copy until next time.
        fetch(base + '/rest', {
          method: 'POST',
          headers: Object.assign(
            { 'Content-Type': 'application/x-www-form-urlencoded' },
            csrf ? { 'X-CSRF-Token': csrf } : {}
          ),
          body: 'seconds=' + restDefault
        }).catch(() => {});
        const running = remaining > 0;
        remaining = Math.max(0, remaining + delta);
        paint();
        if (running && remaining === 0) announce('Descanso terminado.');
        buzz(8);
        return;
      }
      const running = remaining > 0;
      recordRest();
      stopRest();
      // Ending it early is announced like a natural end (which already was).
      if (running) announce('Descanso terminado.');
    });
  }

  // "Repeat last" mirrors the final set of the current session.
  function syncRepeat() {
    const panel = document.getElementById('panel');
    if (!panel || !repeat) return;
    const has = Boolean(panel.dataset.lastExercise);
    repeat.hidden = !has;
    repeat.onclick = has
      ? () => fill({
          exercise: panel.dataset.lastExercise,
          weight: panel.dataset.lastWeight,
          reps: panel.dataset.lastReps,
          rpe: panel.dataset.lastRpe
        })
      : null;
  }

  // The rest only restarts when a newer set appears; editing the plan or
  // deleting a set must not reset a rest already running.
  const lastSetId = () => parseInt((document.getElementById('panel') || {dataset: {}}).dataset.lastSetId || '0', 10);
  let seenSet = lastSetId();

  document.body.addEventListener('htmx:afterSwap', (event) => {
    if (event.target.id !== 'panel') return;
    // A panel refreshed by anything else shows what is stored, so a failed
    // attempt of the entry sheet is over: what it sends next is a new set.
    if (!saving && form) {
      setKeys.delete(form);
      form.querySelectorAll('.retry-box').forEach((el) => el.remove());
    }
    syncRepeat();
    paintNext();
    prefill();
    syncQuick();
    const failed = document.querySelector('#panel .alert');
    if (failed) { buzz(18); return; }
    const newest = lastSetId();
    const logged = newest > seenSet;
    seenSet = newest;
    if (!logged) return;
    const panel = document.getElementById('panel');
    announce('Serie guardada: ' + panel.dataset.lastExercise + ', ' + panel.dataset.lastWeight + ' ' + unitDefault + ' × ' + panel.dataset.lastReps + '.');
    if (card && card.classList.contains('idle')) {
      card.classList.remove('idle');
      if (sheetOpener) sheetOpener.textContent = 'Ajustar';
    }
    // Logged from the sheet: close it so the chat and the timer show.
    closeSheet();
    // The chat shows the set as a card; the data is the server's, not the model's.
    document.dispatchEvent(new CustomEvent('workout:set-logged', { detail: {
      exercise: panel.dataset.lastExercise, weight: panel.dataset.lastWeight, unit: unitDefault,
      reps: panel.dataset.lastReps, rpe: panel.dataset.lastRpe
    } }));
    // The set the server stored last is the one just logged, from a card's row
    // or from the entry form.
    const justLogged = (panel.dataset.lastExercise || exercise.value || '').trim().toLowerCase();
    const next = nextInSuperset(justLogged);
    let focus = justLogged;
    if (next) {
      // Load the next movement of the superset; rest only once the round is done.
      fillPlanned(next.item);
      focus = next.item.dataset.exercise;
    } else {
      // An exercise whose sets are all done hands over to the next one planned.
      const doneItem = plannedItem(justLogged);
      const upcoming = panel.dataset.next && plannedItem(panel.dataset.next);
      if (doneItem && doneItem.classList.contains('ok') && upcoming && upcoming !== doneItem) {
        fillPlanned(upcoming);
        focus = upcoming.dataset.exercise;
      }
    }
    // The training screen opens the card of the exercise that comes next.
    document.dispatchEvent(new CustomEvent('workout:focus', { detail: focus }));
    if (!next || next.newRound) {
      startRest(parseInt(document.getElementById('panel').dataset.restElapsed || '0', 10));
    }
    buzz(18);
  });

  // Finishing the workout ends any rest still counting.
  document.addEventListener('workout:finish', () => { if (restBar) stopRest(); });

  // A reload mid-rest picks the timer up where it was.
  (function resumeRest() {
    const panel = document.getElementById('panel');
    if (!panel) return;
    const state = panel.dataset.restState;
    const elapsed = parseInt(panel.dataset.restElapsed || '0', 10);
    if ((state === 'resting' || state === 'ready') && elapsed < restDefault + 30) startRest(elapsed);
  })();

  if (form) {
    // Keep focus out of the exercise field after submitting so the keyboard
    // does not reopen between sets.
    form.addEventListener('submit', () => {
      if (document.activeElement && document.activeElement.blur) document.activeElement.blur();
    });
  }

  syncRepeat();
  showPrevious();
  prefill();
  syncQuick();

  if ('serviceWorker' in navigator) {
    window.addEventListener('load', () => {
      navigator.serviceWorker.register(base + '/sw.js', { scope: base + '/' }).catch(() => {});
    });
  }
})();
