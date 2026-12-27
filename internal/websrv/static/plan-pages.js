// What the routine, review, memory, block and connector pages share: the app's
// own confirm dialog for destructive actions, errors next to their field, the
// saved message and the retry of an edit that did not reach the server.
(function () {
  'use strict';

  const FLASH = 'plan-flash';
  const $ = (id) => document.getElementById(id);
  let timer = 0;

  function say(message, isError) {
    const toast = $('toast');
    if (!toast) return;
    clearTimeout(timer);
    toast.classList.toggle('error', Boolean(isError));
    toast.textContent = message;
    timer = setTimeout(() => { toast.textContent = ''; toast.classList.remove('error'); }, 4000);
  }
  window.planSay = say;

  // --- confirm ---------------------------------------------------------------
  document.addEventListener('htmx:confirm', (event) => {
    const { question, elt, issueRequest } = event.detail;
    if (!question || !window.appConfirm) return;
    event.preventDefault();
    window.appConfirm(question, elt.dataset.confirmOk || 'Sí, borrar')
      .then((ok) => { if (ok) issueRequest(true); });
  });

  let confirmed = null;
  document.addEventListener('submit', (event) => {
    const form = event.target;
    if (!form.dataset.confirm || form === confirmed || !window.appConfirm) return;
    event.preventDefault();
    const submitter = event.submitter;
    window.appConfirm(form.dataset.confirm, form.dataset.confirmOk).then((ok) => {
      if (!ok) return;
      confirmed = form;
      form.requestSubmit(submitter);
      confirmed = null;
    });
  }, true);

  // --- field errors ------------------------------------------------------------
  let count = 0;
  let focusing = false;

  function problem(field) {
    const v = field.validity;
    if (v.valueMissing) return 'Rellena este campo.';
    if (v.rangeUnderflow || v.rangeOverflow) {
      if (field.min && field.max) return 'Escribe un número entre ' + field.min + ' y ' + field.max + '.';
      return field.min ? 'El mínimo es ' + field.min + '.' : 'El máximo es ' + field.max + '.';
    }
    if (v.patternMismatch && field.title) return field.title;
    if (v.typeMismatch && field.type === 'url') return 'Escribe una dirección completa, con https://.';
    return 'Revisa este valor.';
  }

  function clearError(field) {
    const id = field.dataset.errorId;
    if (!id) return;
    const node = $(id);
    if (node) node.remove();
    field.removeAttribute('aria-invalid');
    field.removeAttribute('aria-describedby');
    delete field.dataset.errorId;
  }

  document.addEventListener('invalid', (event) => {
    const field = event.target;
    event.preventDefault();
    clearError(field);
    const error = document.createElement('span');
    error.id = 'field-error-' + (++count);
    error.className = 'field-error';
    error.textContent = problem(field);
    field.after(error);
    field.dataset.errorId = error.id;
    field.setAttribute('aria-invalid', 'true');
    field.setAttribute('aria-describedby', error.id);
    // Only the first of the form's fields takes the focus.
    if (!focusing) {
      focusing = true;
      field.focus();
      setTimeout(() => { focusing = false; }, 0);
    }
  }, true);
  document.addEventListener('input', (event) => {
    if (event.target.validity && event.target.validity.valid) clearError(event.target);
  });

  // --- saved ---------------------------------------------------------------
  // A full-page form answers with a redirect: the message waits for that page.
  document.addEventListener('submit', (event) => {
    const form = event.target;
    if (event.defaultPrevented || !form.dataset.saved || form.hasAttribute('hx-post')) return;
    sessionStorage.setItem(FLASH, form.dataset.saved);
  });
  const flash = sessionStorage.getItem(FLASH);
  if (flash) {
    sessionStorage.removeItem(FLASH);
    if (!document.querySelector('.alert:not([hidden])')) say(flash);
  }

  // --- edits in place (htmx) -----------------------------------------------
  // The page is swapped whole: what was open stays open and keeps the focus.
  let open = [];
  let focused = null;
  let saved = ''; // said once the swapped page is in place

  const keyOf = (el) => {
    const owner = el && el.closest('details[data-key]');
    if (!owner) return null;
    return { key: owner.dataset.key, label: el.getAttribute('aria-label'), name: el.getAttribute('name') };
  };

  document.addEventListener('htmx:beforeSwap', (event) => {
    const { requestConfig, shouldSwap } = event.detail;
    saved = (shouldSwap && requestConfig && requestConfig.elt.dataset.saved) || '';
    open = Array.from(document.querySelectorAll('details[data-key]'), (d) => [d.dataset.key, d.open]);
    focused = keyOf(document.activeElement);
  });
  document.addEventListener('htmx:afterSettle', () => {
    // A refused change comes back as the page with its error on top.
    if (saved && !document.querySelector('#plans > .alert')) say(saved);
    saved = '';
    const state = new Map(open);
    document.querySelectorAll('details[data-key]').forEach((d) => {
      if (state.has(d.dataset.key)) d.open = state.get(d.dataset.key);
    });
    if (!focused) return;
    const owner = Array.from(document.querySelectorAll('details[data-key]')).find((d) => d.dataset.key === focused.key);
    if (!owner) return;
    const match = Array.from(owner.querySelectorAll('button, input, textarea, summary'))
      .find((el) => el.getAttribute('aria-label') === focused.label && el.getAttribute('name') === focused.name);
    if (match) match.focus({ preventScroll: true });
    focused = null;
  });

  function failed(event) {
    const elt = event.detail.elt;
    const message = elt.dataset.error || 'No se han podido guardar los cambios. Inténtalo de nuevo.';
    const form = elt.closest('form') || elt.parentElement;
    const old = form.parentElement.querySelector(':scope > .retry-box');
    if (old) old.remove();
    const box = document.createElement('div');
    box.className = 'retry-box';
    box.setAttribute('role', 'alert');
    const text = document.createElement('span');
    text.textContent = message;
    const retry = document.createElement('button');
    retry.type = 'button';
    retry.className = 'btn';
    retry.textContent = 'Reintentar';
    retry.addEventListener('click', () => {
      box.remove();
      if (elt.tagName === 'FORM') elt.requestSubmit();
      else elt.click();
    });
    box.append(text, retry);
    form.after(box);
    box.scrollIntoView({ block: 'nearest' });
  }
  ['htmx:sendError', 'htmx:responseError', 'htmx:timeout'].forEach((name) => document.addEventListener(name, failed));
})();
