#!/usr/bin/env node
'use strict';
// A dialog takes focus when it opens, is modal, closes with Escape and gives
// focus back to its opener.
const { main, settle, finishOpener, entryOpener, openDialog, trainRoute, idleTrainRoute } = require('../lib/verify');

main('dialogs', async (j) => {
  const page = await j.open();
  for (const [name, opener, route] of [['finish-dialog', finishOpener, trainRoute], ['entry-sheet', entryOpener, idleTrainRoute]]) {
    try {
      await j.goto(page, route);
      const trigger = await opener(page).elementHandle({ timeout: 5000 });
      await trigger.focus();
      await page.keyboard.press('Enter');
      const dialog = openDialog(page);
      await dialog.waitFor();
      await settle(page);
      await j.shot(page, name);
      const state = await dialog.evaluate((d) => ({
        focusInside: d.contains(document.activeElement),
        modal: d.getAttribute('aria-modal') === 'true' || d.matches(':modal'),
      }));
      j.check(state.focusInside, name, 'focus did not move into the dialog');
      j.check(state.modal, name, 'the dialog is not modal (no aria-modal and not a modal <dialog>)');
      const handle = await dialog.elementHandle();
      await page.keyboard.press('Escape');
      const closed = await page.waitForFunction((d) => !d.isConnected || !d.checkVisibility({ visibilityProperty: true }), handle, { timeout: 2000 }).then(() => true, () => false);
      j.check(closed, name, 'Escape did not close the dialog');
      // Without a close there is nothing to give focus back.
      j.check(closed && await trigger.evaluate((t) => document.activeElement === t), name, 'focus did not return to the opener');
    } catch (e) {
      j.check(false, name, 'could not drive: ' + e.message.split('\n')[0]);
    }
  }
});
