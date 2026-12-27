# Dialogs and motion

Keyboard and screen reader users stay inside an open dialog, and people who ask for less motion get none.

## Behaviors
- `dialog-focus`: opening moves focus inside, the dialog is modal, Escape closes it, focus returns to the opener.
- `reduced-motion`: no running animation and no transition over 0.01s after a navigation and after logging a set.

## Entry points
- `Terminar` on the workout screen; `Registrar una serie` on the idle screen.

## Driving it
live-safe: no. `motion` writes a set. Scripts: `journeys/dialogs.js`, `journeys/motion.js`.
- **Open**: focus the opener, press Enter, the dialog is visible and holds focus.
- **Close**: press Escape, the dialog is hidden and the opener is focused.
- **Motion**: with reduced motion emulated, load the workout, tap `Registrar serie N`.

## Gotchas
- `focus did not return` also fails when Escape does not close the dialog.
- `motion` passes on an app with no animation at all; use `INJECT_JS` (see `../SKILL.md`) to see it fail.
