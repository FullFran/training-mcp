// Chat-first home: the menu, the entry sheet's backdrop and the cards. Cards in the chat come from the server: a logged set, the plan of
// the day, proposals waiting for an answer. Nothing here needs the model.
(function () {
  'use strict';

  const base = document.body.dataset.base || '';
  const $ = (id) => document.getElementById(id);
  const log = $('coach-log');
  const cards = $('chat-cards');
  if (!log || !cards) return;

  const csrfMeta = document.querySelector('meta[name="csrf-token"]');
  const csrf = csrfMeta ? csrfMeta.content : '';
  const home = base + '/';
  const scroll = () => { log.scrollTop = log.scrollHeight; };

  // --- refresh from the server --------------------------------------------
  // After a change made in a panel, the workout panel, the server's cards and
  // the review count are taken from a fresh home page; the conversation stays.
  // verdictText says on a chat card what the person's answer did.
  function verdictText(accepted, answer) {
    if (answer === 'allow_always') return 'Aceptada, y aceptadas siempre en esta sesión.';
    if (answer === 'reject_always') return 'Rechazada, y rechazadas siempre en esta sesión.';
    return accepted ? 'Aceptada.' : 'Rechazada.';
  }

  function apply(html) {
    const doc = new DOMParser().parseFromString(html, 'text/html');
    const fresh = doc.getElementById('panel');
    if (!fresh) { window.location.reload(); return; } // signed out, or an error page
    const panel = $('panel');
    if (panel) {
      const node = document.importNode(fresh, true);
      panel.replaceWith(node);
      if (window.htmx) window.htmx.process(node);
      // app.js keeps the timer, the next exercise and the quick log in step.
      node.dispatchEvent(new CustomEvent('htmx:afterSwap', { bubbles: true }));
    }
    const freshCards = doc.getElementById('chat-cards');
    if (freshCards) {
      cards.replaceChildren(...Array.from(freshCards.childNodes).map((n) => document.importNode(n, true)));
    }
    syncReview(doc);
    const workout = $('workout');
    const freshWorkout = doc.getElementById('workout');
    if (workout && freshWorkout) workout.classList.toggle('idle', freshWorkout.classList.contains('idle'));
  }

  // The review count, in the drawer and as the badge in the top bar.
  function setReview(count) {
    const link = $('review-link');
    if (link) {
      link.textContent = '✅ Revisar' + (count ? ' (' + count + ')' : '');
      link.classList.toggle('attention', count > 0);
    }
    // Planificar's Revisión chip.
    document.querySelectorAll('[data-review-count]').forEach((badge) => {
      badge.hidden = !count;
      badge.textContent = String(count);
    });
  }
  function syncReview(doc) {
    const fresh = doc.querySelector('[data-review-count]');
    if (fresh) setReview(fresh.hidden ? 0 : parseInt(fresh.textContent.replace(/\D/g, ''), 10) || 0);
  }

  // Only the server's cards and the review count, after a set: the workout
  // panel itself was just swapped by htmx.
  function refreshCards() {
    return fetch(home, { credentials: 'same-origin' })
      .then((res) => res.text())
      .then((html) => {
        const doc = new DOMParser().parseFromString(html, 'text/html');
        const freshCards = doc.getElementById('chat-cards');
        if (freshCards) {
          cards.replaceChildren(...Array.from(freshCards.childNodes).map((n) => document.importNode(n, true)));
        }
      })
      .catch(() => {});
  }

  function refresh() {
    return fetch(home, { credentials: 'same-origin' })
      .then((res) => res.text())
      .then(apply)
      .catch(() => {});
  }

  // --- drawer ---------------------------------------------------------------
  // The menu: conversations, the account and shortcuts. A modal dialog: the
  // browser moves focus into it, keeps the page behind inert, closes it on
  // Escape and gives focus back to its button.
  const drawer = $('drawer');
  const menu = $('menu-open');
  function setDrawer(open) {
    if (!drawer || drawer.open === open) return;
    if (open) drawer.showModal();
    else drawer.close();
    if (menu) menu.setAttribute('aria-expanded', String(open));
    if (open) document.dispatchEvent(new CustomEvent('drawer:open'));
  }
  // The coach closes the drawer after a conversation is picked.
  document.addEventListener('drawer:close', () => setDrawer(false));
  if (menu) menu.addEventListener('click', () => setDrawer(true));
  if (drawer) {
    drawer.addEventListener('close', () => { if (menu) menu.setAttribute('aria-expanded', 'false'); });
    // A tap on the backdrop, beside the panel, or on its close button.
    drawer.addEventListener('click', (event) => {
      const backdrop = event.target === drawer && event.clientX > drawer.getBoundingClientRect().right;
      if (backdrop || event.target.closest('[data-close-drawer]')) setDrawer(false);
    });
    // Its links leave the page: going back must not find it still open.
    window.addEventListener('pagehide', () => setDrawer(false));
  }

  // --- workout sheet ----------------------------------------------------------
  // The entry sheet closes on its button and on a tap on the backdrop above it.
  const entrySheet = $('wk-sheet');
  document.addEventListener('click', (event) => {
    if (!entrySheet || !entrySheet.open) return;
    const backdrop = event.target === entrySheet && event.clientY < entrySheet.getBoundingClientRect().top;
    if (backdrop || event.target.closest('[data-close-sheet]')) entrySheet.close();
  });

  // Going back to this page may restore it as it was left: what another page
  // changed (a routine, a proposal, a set) is read again from the server.
  window.addEventListener('pageshow', (event) => {
    if (event.persisted) refresh();
  });

  // --- cards ----------------------------------------------------------------
  function card(className, heading, detail) {
    const article = document.createElement('article');
    article.className = 'chat-card ' + className;
    const strong = document.createElement('strong');
    strong.textContent = heading;
    article.appendChild(strong);
    if (detail) {
      const span = document.createElement('span');
      span.className = 'muted';
      span.textContent = ' ' + detail;
      article.appendChild(span);
    }
    return article;
  }

  // A set logged from the workout card, with the values the server stored. The
  // server starts the coach's reaction as soon as it stores the set, so that
  // reaction can reach the chat before this card: the card goes before it.
  let setSentAt = 0;
  document.body.addEventListener('htmx:beforeRequest', (event) => {
    if (event.target && event.target.id === 'entry') setSentAt = Date.now();
  });
  document.addEventListener('workout:set-logged', (event) => {
    const d = event.detail || {};
    if (!d.exercise) return;
    const el = card('set-card', '✓ ' + d.exercise,
      d.weight + ' ' + (d.unit || 'kg') + ' × ' + d.reps + (d.rpe ? ' @' + d.rpe : ''));
    const reaction = Array.from(log.querySelectorAll('.coach-turn[data-origin="reaction"]'))
      .find((t) => Number(t.dataset.at) >= setSentAt);
    if (setSentAt && reaction) log.insertBefore(el, reaction);
    else log.appendChild(el);
    scroll();
    refreshCards();
  });

  // The coach proposed a change: bring its card in without leaving the chat.
  // Its card goes at the end of the conversation, where the coach mentioned it.
  document.addEventListener('coach:proposal', () => {
    fetch(home, { credentials: 'same-origin' })
      .then((res) => res.text())
      .then((html) => {
        const doc = new DOMParser().parseFromString(html, 'text/html');
        doc.querySelectorAll('.proposal-card[data-proposal]').forEach((fresh) => {
          if (document.querySelector('[data-proposal="' + fresh.dataset.proposal + '"]')) return;
          log.appendChild(document.importNode(fresh, true));
        });
        syncReview(doc);
        scroll();
      })
      .catch(() => {});
  });

  // Accept and reject post to the review endpoints with the session's token,
  // then the card says what happened. A refused answer shows the reason.
  // Choosing a plan, from the chat or from Entrenar's start, refreshes in place
  // and lands on the training screen.
  document.addEventListener('submit', (event) => {
    const form = event.target;
    if (!form.closest('#coach-log, #train')) return;
    const proposal = form.closest('.proposal-card');
    const pick = form.classList.contains('plan-pick');
    if (!proposal && !pick) return;
    event.preventDefault();
    const headers = { 'Content-Type': 'application/x-www-form-urlencoded' };
    if (csrf) headers['X-CSRF-Token'] = csrf;
    if (proposal) headers['HX-Request'] = 'true';
    // The answer is the pressed button's value, so the body is read before the
    // buttons are disabled (a disabled submitter is left out of the form data).
    const body = new URLSearchParams(new FormData(form, event.submitter)).toString();
    form.querySelectorAll('button').forEach((b) => { b.disabled = true; });
    fetch(form.action, {
      method: 'POST', credentials: 'same-origin', headers,
      body,
    })
      .then((res) => res.text())
      .then((html) => {
        if (pick) { // the plan redirects to a fresh training screen
          apply(html);
          document.dispatchEvent(new CustomEvent('mode:go', { detail: 'train' }));
          return;
        }
        const doc = new DOMParser().parseFromString(html, 'text/html');
        const alert = doc.querySelector('.alert');
        const verdict = document.createElement('p');
        verdict.className = alert ? 'coach-note coach-error' : 'coach-note';
        verdict.textContent = alert ? alert.textContent
          : verdictText(form.action.endsWith('/accept'), event.submitter && event.submitter.value);
        proposal.querySelector('.card-actions').replaceWith(verdict);
        proposal.removeAttribute('data-proposal');
        setReview(doc.querySelectorAll('article.proposal').length);
      })
      .catch(() => {
        form.querySelectorAll('button').forEach((b) => { b.disabled = false; });
      });
  });

  // The chat was out of sight (the home, or Entrenar under the overlay).
  document.addEventListener('coach:shown', scroll);

  scroll();
})();
