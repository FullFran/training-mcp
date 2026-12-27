# Accessible pages

Every screen can be read with a screen reader and seen by someone with low vision.

## Behaviors
- `a11y-axe`: no axe violation for WCAG 2.0, 2.1 AA and 2.2 AA tags.
- `page-structure`: `lang="es"`, one visible h1, a title no other page has, one main landmark, a labelled nav, zoom allowed.
- `contrast-text`: 4.5:1, or 3:1 for large text, in dark and light.
- `contrast-boundary`: fields and bordered buttons are delimited at 3:1 by border or fill.

## Entry points
- Every route and opened state listed in `README.md`.

## Driving it
live-safe: no. The journeys visit pages against a throwaway instance and open states that submit a form.
Scripts: `journeys/a11y.js`, `journeys/structure.js`, `journeys/contrast.js`.
Preconditions: none beyond Launch.
- **Visit**: each route is loaded and measured in place.
- **Failed submit**: `/sessions/past` with today's date shows an alert, then is measured.

## Gotchas
- Text over a background image or gradient is not measured; the count is in `notes`.
- A boundary drawn with `box-shadow` or `outline` is not seen by `contrast`.
- axe only reports what it can compute; a pass is not a manual screen reader test.
- The home modes share one document, so their titles must change when the mode does.
