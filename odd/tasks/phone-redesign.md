# Phone web app redesign

Redesign the look, UX and accessibility of the phone web app (`internal/websrv`) after the design
language of Álvaro's Hagalink apps (hg5, as in the support portal), and add a verification skill
that drives the real app and fails on accessibility and layout regressions.

## Specs

- S1. "La app movil quiero hacer un rediseño completo y cambiar totalmente el diseño y la accesibilidad para que sea como las apps web de alvaro mi socio de hagalink."
- S2. "busca ejemplos y audita todo"
- S3. "usa las skills de verificacion que tienes para crear verificaciones nuevas"
- S4. "busca como hacer aplicaciones de este tipo y cambiamos totalmente para mejorar la UX"

Design reference (from Álvaro's code, read on 2026-12-27): near-black layered surfaces
(#0A0A0C, #121216, #1A1A20, #22222A) split by 1px borders, no shadows; one violet accent
(#8B5CF6, filled #7C3AED, hover #6D28D9, text #A78BFA); text #F5F5F6, muted #A3A3AD, input border
#6B6B86; up #4ADE80, down #FF6B81, warn #FBBF24; Schibsted Grotesk; 4px spacing scale; radii
24/16/12/8; 44px touch floor; 2px violet focus ring with 2px offset; motion 150/240ms, off under
reduced motion; rows with dividers instead of nested cards; floating bottom bar; sticky bottom
actions with safe-area padding; toasts with undo; every state designed.

Audit blockers to fix (2026-12-27): entry sheet weight/reps inputs render 6px wide
(`static/app.css:110-117`); failed or offline set logging is silent; light theme hides text on
the session page.

## Tasks

- [x] T1 (e7cdcb1e) (S3) verification skill `.claude/skills/verify-webapp`: launch with seed data, journeys for axe, target size, reflow at 320px, contrast, log-a-set. Route: delegated (parallel with T2).
- [x] T2 (a6b4bc8d and the next commit) (S1, S4) design tokens, base components and the training screen, with the three blockers. Route: delegated (parallel with T1).
- [x] T3 (S1) owner reviews the direction on screenshots before the remaining pages.
- [x] T4 (S1, S4) shell and navigation: one header, bottom bar on every page, no iframe sheet.
- [x] T5 (S1, S4) remaining pages: plan, progress, you, plans, review, memory, blocks, meals, catalogue, landmarks, import, past, session, measure, connectors.
- [x] T6 (S4) a retried set post never stores a duplicate (client key, server dedupe). Route: delegated (parallel with T4).

## Log

- L1 (2026-12-27, user): "La app movil quiero hacer un rediseño completo y cambiar totalmente el diseño y la accesibilidad para que sea como las apps web de alvaro mi socio de hagalink. busca ejemplos y audita todo, usa las skills de verificacion que tienes para crear verificaciones nuevas y busca como hacer aplicaciones de este tipo y cambiamos totalmente para mejorar la UX"
- L2 (2026-12-27): three read-only reports done: Álvaro's design language, audit of the current app (harness and screenshots in /tmp/webaudit.lJwc6w), phone web practice. Assumption by the agent, not confirmed by the owner: "la app móvil" is `internal/websrv`; dark only, as hg5 has no light theme.
- L3 (2026-12-27): T1 and T2 done. verify-webapp on the four main tabs and the live workout: all eight journeys pass. Remaining failures, all on pages of T4/T5: targets 5, reflow 15, structure 42, contrast 4. Open: a retry after a timeout can duplicate a set (no idempotency key); owner has not yet confirmed the direction (T3).
- L4 (2026-12-27, user): "hazlo tu como tu prefieras! hazlo y mergea a main". Direction accepted as built; T3 closed. Added T6: a retried set post must not store a duplicate.
- L5 (2026-12-27): T4 and T6 done in one commit (both touch server.go). Sets are deduplicated through the existing idempotency_keys table (Idempotency-Key header). verify-webapp: structure 0, reflow 7, targets 5, contrast 4, others 0. Open for T5: leaving the home tab now unloads the coach chat (unsent composer text is lost; resuming an in-progress reply unchecked); Comidas list still shows ISO dates; console errors are not checked by any journey.
- L6 (2026-12-27): T5 done. Whole suite green (`go test ./...`). verify-webapp, all nine journeys pass on every page: a11y 82, targets 82, reflow 369, structure 280, contrast 246, log-set 28, dialogs 10, motion 3, console 83 checks, 0 failures. Known limits: nothing run on a real phone or screen reader; login and CSRF are not driven; a coach reply that fails while the user is on another page shows as waiting for up to about 5 minutes (needs a server "running" flag); retrying a failed set from the other control (row vs sheet) or after a reload uses a new key; landmarks still save per muscle; with a workout running, the bottom bar, the workout pill and a sticky action stack at the bottom.
