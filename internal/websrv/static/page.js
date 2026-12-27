// Pages below the four tabs: the pill back to a running workout keeps its
// clock, and is hidden once the person has finished on this device.
(function () {
  'use strict';

  const pill = document.getElementById('workout-pill');
  if (!pill) return;
  // Same key as modes.js.
  const hideFinished = () => {
    pill.hidden = localStorage.getItem('workout-finished') === pill.dataset.sessionId;
  };
  hideFinished();
  window.addEventListener('pageshow', hideFinished);

  const clock = pill.querySelector('[data-clock]');
  if (!clock) return;
  const startedAt = Date.now() - parseInt(pill.dataset.workoutElapsed, 10) * 1000;
  const tick = () => {
    const s = Math.max(0, Math.floor((Date.now() - startedAt) / 1000));
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    clock.textContent = (h ? h + ':' + String(m).padStart(2, '0') : m) + ':' + String(s % 60).padStart(2, '0');
  };
  tick();
  setInterval(tick, 1000);
})();
