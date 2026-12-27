// The app's own yes/no question (the confirm-dialog template). appConfirm
// resolves true only when the person presses the affirmative button; Escape
// and Cancelar resolve false.
(function () {
  'use strict';

  window.appConfirm = function (question, affirmative) {
    const dialog = document.getElementById('confirm');
    if (!dialog) return Promise.resolve(false);
    document.getElementById('confirm-text').textContent = question;
    dialog.querySelector('[value="ok"]').textContent = affirmative || 'Sí, borrar';
    dialog.returnValue = '';
    return new Promise((resolve) => {
      dialog.onclose = () => resolve(dialog.returnValue === 'ok');
      dialog.showModal();
    });
  };
})();
