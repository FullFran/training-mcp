# Phone layout

Everything can be tapped with a thumb and read without sideways scrolling.

## Behaviors
- `touch-target`: visible controls are at least 44x44 CSS px at 390px (checkboxes and radios by their label; links inside a sentence exempt).
- `reflow`: no page, main or dialog scrolls horizontally at 320px, 390px, and 390px with the root font doubled.
- `field-width`: every visible field is at least 44px wide in those three layouts.

## Entry points
- Every route and opened state listed in `README.md`.

## Driving it
live-safe: no. Opened states submit a form on the throwaway instance.
Scripts: `journeys/targets.js`, `journeys/reflow.js`.
- **Entry sheet**: on the empty account, `/?modo=entrenar`, tap `Registrar una serie`, the exercise field is visible.
- **Finish dialog**: on the seeded account, tap `Terminar`, a dialog is visible.

## Gotchas
- With a session running the entry sheet has no visible opener, so it is only reached from the idle screen.
- Doubling the root font changes nothing for text sized in px.
- Offender names are an approximation of the accessible name (aria-label, label, text, placeholder).
- A scroller that is not the page, `main` or a dialog (a chip strip) may scroll sideways.
