// The rest timer's pure model: what the view shows at a given moment, from the
// snapshot render_rest_timer returned and the time elapsed locally since it
// arrived. It never compares the device clock with the server clock (they can
// disagree by minutes); it adds a locally measured duration to the server's own
// elapsed seconds. The server stays the truth: a refresh replaces the snapshot.

export type RestState = "none" | "resting" | "ready" | "superset" | "idle" | "stopped";

// Rest as live_workout reports it (internal/training/live.go, Rest).
export interface Rest {
  target_seconds: number;
  state: RestState;
  since?: string;
  elapsed_seconds?: number;
  remaining_seconds?: number;
  over_by_seconds?: number;
  // How long the person rested, once they stopped the rest (state stopped).
  rested_seconds?: number;
}

// The last logged set; the view edits it and stops the rest after it by id.
export interface LastSet {
  id: number;
  exercise: string;
  weight_kg: number;
  reps: number;
}

// The set the view offers to log next (internal/mcpsrv, RestTimerNext).
export interface NextSet {
  exercise: string;
  weight_kg?: number;
  reps?: number;
  done_sets?: number;
  target_sets?: number;
}

// The structured result of render_rest_timer (internal/mcpsrv, RestTimerOut).
export interface RestTimerData {
  now: string;
  rest: Rest;
  idle_after_seconds: number;
  next_exercise?: string;
  next_superset?: boolean;
  last_set?: LastSet;
  next_set?: NextSet;
  exercises?: ExerciseToday[];
  weight_unit?: string;
  // How the tool asked the view to start (compact or full). Absent in results
  // from before modes: the full view.
  mode?: string;
}

// One exercise of today the next set can switch to (internal/mcpsrv,
// RestTimerExercise): its progress and its last weight and reps today.
export interface ExerciseToday {
  exercise: string;
  weight_kg?: number;
  reps?: number;
  done_sets?: number;
  target_sets?: number;
  planned?: boolean;
}

export interface TimerView {
  state: RestState;
  targetSeconds: number;
  elapsedSeconds: number;
  remainingSeconds: number;
  overBySeconds: number;
}

const STATES: readonly RestState[] = ["none", "resting", "ready", "superset", "idle", "stopped"];

// parseTimerData accepts a tool result's structuredContent and returns it typed,
// or undefined when it is not a render_rest_timer result. The view then keeps
// what it showed rather than inventing a state.
export function parseTimerData(value: unknown): RestTimerData | undefined {
  if (typeof value !== "object" || value === null) return undefined;
  const v = value as Record<string, unknown>;
  const rest = v.rest as Record<string, unknown> | undefined;
  if (typeof v.now !== "string" || typeof rest !== "object" || rest === null) return undefined;
  if (!STATES.includes(rest.state as RestState)) return undefined;
  if (!Number.isInteger(rest.target_seconds) || (rest.target_seconds as number) <= 0) return undefined;
  if (!Number.isInteger(v.idle_after_seconds) || (v.idle_after_seconds as number) <= 0) return undefined;
  return value as RestTimerData;
}

// project is the view localMs milliseconds after the snapshot arrived. A
// running rest moves from resting to ready at the target and to idle past the
// idle threshold, the same rules as training.RestState. none and superset do
// not run: nothing was logged, or the next exercise follows without rest. A
// stopped rest shows the seconds the person rested. extraSeconds is what +30 s
// added on this screen: it moves the target of this countdown only.
export function project(data: RestTimerData, localMs: number, extraSeconds = 0): TimerView {
  const target = data.rest.target_seconds + Math.max(0, extraSeconds);
  if (data.rest.state === "stopped") {
    const rested = data.rest.rested_seconds ?? 0;
    return { state: "stopped", targetSeconds: target, elapsedSeconds: rested, remainingSeconds: 0, overBySeconds: 0 };
  }
  const base: TimerView = {
    state: data.rest.state,
    targetSeconds: target,
    elapsedSeconds: data.rest.elapsed_seconds ?? 0,
    remainingSeconds: 0,
    overBySeconds: 0,
  };
  if (data.rest.state !== "resting" && data.rest.state !== "ready") return base;
  const elapsed = (data.rest.elapsed_seconds ?? 0) + Math.max(0, Math.floor(localMs / 1000));
  if (elapsed > data.idle_after_seconds) return { ...base, state: "idle", elapsedSeconds: elapsed };
  if (elapsed < target) {
    return { ...base, state: "resting", elapsedSeconds: elapsed, remainingSeconds: target - elapsed };
  }
  return { ...base, state: "ready", elapsedSeconds: elapsed, overBySeconds: elapsed - target };
}

// clock formats seconds as m:ss.
export function clock(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

// headline is the short status shown above the clock. It is constant within
// a state, so the aria-live region announces state changes, never every second.
export function headline(view: TimerView, data: RestTimerData): string {
  switch (view.state) {
    case "none":
      return "No set logged today yet";
    case "resting":
      return "Resting";
    case "ready":
      return "Rest done";
    case "superset":
      return data.next_exercise ? `Superset: go to ${data.next_exercise}` : "Superset: next exercise, no rest";
    case "idle":
      return "No rest running";
    case "stopped":
      return "Rest stopped";
  }
}

const KG_PER_LB = 0.45359237;

// toUnit is a weight stored in kg as the person reads it, to 0.1.
export function toUnit(kg: number, unit: string | undefined): number {
  const v = unit === "lb" ? kg / KG_PER_LB : kg;
  return Math.round(v * 10) / 10;
}

// toKg is a weight the person typed in their unit, in kg as every tool takes it.
export function toKg(value: number, unit: string | undefined): number {
  const v = unit === "lb" ? value * KG_PER_LB : value;
  return Math.round(v * 10_000) / 10_000;
}

// weightStep is one tap of the weight stepper: the smallest usual plate pair.
export function weightStep(unit: string | undefined): number {
  return unit === "lb" ? 5 : 2.5;
}

export type WriteOutcome = "accepted" | "pending" | "rejected" | "error";

// writeOutcome reads a write tool's result: every write is a proposal, applied
// at once (accepted), waiting for the person (pending) or refused (rejected).
export function writeOutcome(result: { isError?: boolean; structuredContent?: unknown; [key: string]: unknown }): WriteOutcome {
  if (result.isError) return "error";
  const status = (result.structuredContent as { status?: unknown } | undefined)?.status;
  return status === "accepted" || status === "pending" || status === "rejected" ? status : "error";
}

// RPE_CHOICES are the efforts the next-set card offers. Anything else is left
// to the chat, where the person can say 6.5 or 9.5.
export const RPE_CHOICES: readonly number[] = [7, 8, 9, 10];

export interface SetInput {
  weightKg: number;
  reps: number;
  warmup: boolean;
  // undefined: the person did not rate it. Then rpe is not sent at all, and the
  // server stores the set as unrated (rpe_imputed), never as a stated 8.
  rpe?: number;
}

// setPayload is one set of a log_sets call from the card.
export function setPayload(input: SetInput): Record<string, unknown> {
  const set: Record<string, unknown> = { weight_kg: input.weightKg, reps: input.reps };
  if (input.warmup) set.category = "warmup";
  if (input.rpe !== undefined) set.rpe = input.rpe;
  return set;
}

// LogAttempt is one set the person asked to log: its idempotency key, the body
// the key belongs to, and whether the server holds it waiting for approval.
export interface LogAttempt {
  key: string;
  body: string;
  pending: boolean;
}

// newKey mints an idempotency key. crypto.randomUUID only exists in secure
// contexts, and a view is not always served from one, so without it the key is
// 128 random bits as hex.
export function newKey(c: Crypto = globalThis.crypto): string {
  if (typeof c.randomUUID === "function") return c.randomUUID();
  const bytes = c.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

// attemptFor is the attempt for this body. The same body keeps its key (and its
// pending flag), so a retry replays and never doubles; other values are a new
// set with a new key.
export function attemptFor(prev: LogAttempt | undefined, body: string, mintKey: () => string): LogAttempt {
  if (prev && prev.body === body) return prev;
  return { key: mintKey(), body, pending: false };
}

// canSend is false while the attempt waits for approval: pressing Done again
// would queue a second proposal for the same set.
export function canSend(attempt: LogAttempt): boolean {
  return !attempt.pending;
}

// afterWrite is the attempt once the server answered. Accepted and rejected end
// it; pending keeps it, marked as waiting; an error keeps it as it was, so the
// retry replays the same key.
export function afterWrite(attempt: LogAttempt, outcome: WriteOutcome): LogAttempt | undefined {
  switch (outcome) {
    case "accepted":
    case "rejected":
      return undefined;
    case "pending":
      return { ...attempt, pending: true };
    default:
      return attempt;
  }
}

// isStale says the card was filled for another last set than the server holds
// now: a set was logged (or removed) somewhere else, for example in the PWA.
export function isStale(baselineLastSetId: number | undefined, fresh: RestTimerData): boolean {
  return (fresh.last_set?.id) !== baselineLastSetId;
}

export interface NoticeInput {
  // done is the success text, for example "Logged banca 80 kg × 9."
  done: string;
  // retry says how to try again, for example "Press Done again."
  retry: string;
  // idempotent: a retry replays the same key, so it can never record twice.
  idempotent: boolean;
  // server: the server answered with an error (nothing was applied).
  // unknown: no answer came back (the bridge failed), so it may have been applied.
  failure: "server" | "unknown";
  detail?: string;
}

export interface Notice {
  kind: "ok" | "pending" | "error";
  text: string;
}

// writeNotice is what the view says about a write: whether it was saved, and how
// to retry.
export function writeNotice(outcome: WriteOutcome, input: NoticeInput): Notice {
  switch (outcome) {
    case "accepted":
      return { kind: "ok", text: input.done };
    case "pending":
      return { kind: "pending", text: `${input.done.replace(/\.$/, "")}: waiting for your approval in vibeTraining.` };
    case "rejected":
      return { kind: "error", text: "Not saved: this action is set to be refused." };
    default:
      if (input.failure === "unknown") {
        return {
          kind: "error",
          text: input.idempotent
            ? `No answer came back: it may or may not have been saved. ${input.retry} It is the same request, so nothing is recorded twice.`
            : `No answer came back: it may or may not have been applied. Refresh to check before ${input.retry.charAt(0).toLowerCase()}${input.retry.slice(1)}`,
        };
      }
      return { kind: "error", text: `Not saved: ${(input.detail || "the server refused it").replace(/\.$/, "")}. ${input.retry}` };
  }
}

// title capitalizes an exercise name for display; the server stores it lowercased.
export function title(name: string): string {
  return name.charAt(0).toUpperCase() + name.slice(1);
}

// progressText is the compact progress line of a card: "2/3 sets done".
export function progressText(card: { exercise?: string; done_sets?: number; target_sets?: number }): string {
  const done = card.done_sets ?? 0;
  if (card.target_sets) return `${done}/${card.target_sets} sets done`;
  if (done === 0) return "No sets done yet";
  return `${done} ${done === 1 ? "set" : "sets"} done`;
}

export interface PickerOption {
  exercise: string;
  label: string;
}

function optionLabel(item: { exercise: string; done_sets?: number; target_sets?: number }): string {
  const done = item.done_sets ?? 0;
  const progress = item.target_sets ? `${done}/${item.target_sets}` : `${done} ${done === 1 ? "set" : "sets"} done`;
  return `${title(item.exercise)} · ${progress}`;
}

// pickerOptions are the exercises the next set can switch to: today's plan
// items first (with progress), then what was done today. The exercise the card
// offers is always among them, even when the server listed none.
export function pickerOptions(data: RestTimerData): PickerOption[] {
  const items: { exercise: string; done_sets?: number; target_sets?: number }[] = [...(data.exercises ?? [])];
  const next = data.next_set;
  if (next && !items.some((i) => i.exercise === next.exercise)) items.unshift(next);
  return items.map((i) => ({ exercise: i.exercise, label: optionLabel(i) }));
}

// cardFor is the set the card offers: the picked exercise with its own last
// weight and reps today and its own progress, or the server's next set when
// nothing (or something that is no longer listed) is picked.
export function cardFor(data: RestTimerData, picked?: string): NextSet | undefined {
  if (picked === undefined || picked === data.next_set?.exercise) return data.next_set;
  const item = data.exercises?.find((e) => e.exercise === picked);
  if (!item) return data.next_set;
  return { exercise: item.exercise, weight_kg: item.weight_kg, reps: item.reps, done_sets: item.done_sets, target_sets: item.target_sets };
}

// Card is what the next-set card remembers about how it was filled.
export interface Card {
  fillKey: string;
  // The person picked an exercise or typed a value since it was filled.
  dirty: boolean;
}

// fillKeyOf identifies what the server offered: another one means the set to
// offer changed (a set was logged here or elsewhere).
export function fillKeyOf(data: RestTimerData): string {
  const next = data.next_set;
  return `${next?.exercise ?? ""}|${next?.done_sets ?? 0}|${data.last_set?.id ?? 0}`;
}

// shouldRefill says whether a new snapshot refills the card's inputs. It never
// does while the person has edited the card: a refresh only updates progress.
export function shouldRefill(card: Card | undefined, data: RestTimerData): boolean {
  if (!card) return true;
  if (card.dirty) return false;
  return card.fillKey !== fillKeyOf(data);
}

// ViewMode is how much of the workout the view shows: compact is the countdown
// alone, full adds the next set, the picker and the last set. Both read the same
// snapshot, so switching never restarts or writes anything.
export type ViewMode = "compact" | "full";

// resolveMode is the mode to show: the one the person selected on this screen if
// any, else the one the tool asked for, else full (a result without a mode, from
// before modes, is the full view).
export function resolveMode(requested: string | undefined, chosen: ViewMode | undefined): ViewMode {
  if (chosen) return chosen;
  return requested === "compact" ? "compact" : "full";
}

// readArguments is what the view sends when it reads the timer again. It names
// the mode on screen: a read without one answers "full", which would expand a
// timer-only view.
export function readArguments(requested: string | undefined, chosen: ViewMode | undefined): { mode: ViewMode } {
  return { mode: resolveMode(requested, chosen) };
}

export function nextMode(mode: ViewMode): ViewMode {
  return mode === "compact" ? "full" : "compact";
}

// modeToggleLabel names what the toggle does from the current mode.
export function modeToggleLabel(mode: ViewMode): string {
  return mode === "compact" ? "Show workout" : "Timer only";
}

// timerLabel is the spoken label of the timer. It is the accessible name of the
// clock, which is not a live region, so the changing seconds are never announced.
export function timerLabel(view: TimerView, data: RestTimerData): string {
  switch (view.state) {
    case "resting":
      return `Rest timer: ${clock(view.remainingSeconds)} left of ${clock(view.targetSeconds)}`;
    case "ready":
      return `Rest done: ${clock(view.overBySeconds)} over the ${clock(view.targetSeconds)} target`;
    case "stopped":
      return `Rest stopped after ${clock(view.elapsedSeconds)}`;
    case "none":
      return `${headline(view, data)}. Rest target ${clock(view.targetSeconds)}`;
    default:
      return headline(view, data);
  }
}
