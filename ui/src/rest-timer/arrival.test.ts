// The first tool result: hosts may never deliver it, or deliver it late.
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { fetchUntilArrived, isOlder, RETRY_DELAYS_MS } from "./arrival.ts";

// settle lets the awaited promises between two timers run.
const settle = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve();
};

async function run(options: { arrivesAfter?: number; fetchWorksAt?: number }) {
  mock.timers.enable({ apis: ["setTimeout"] });
  try {
    let arrived = false;
    let fetches = 0;
    let gaveUp = 0;
    fetchUntilArrived({
      arrived: () => arrived,
      fetch: async () => {
        fetches++;
        if (fetches === options.fetchWorksAt) arrived = true;
      },
      giveUp: () => gaveUp++,
    });
    if (options.arrivesAfter === 0) arrived = true;
    for (const delay of RETRY_DELAYS_MS) {
      mock.timers.tick(delay);
      await settle();
    }
    mock.timers.tick(60_000);
    await settle();
    return { fetches, gaveUp };
  } finally {
    mock.timers.reset();
  }
}

test("a result the host delivers costs no extra call", async () => {
  assert.deepEqual(await run({ arrivesAfter: 0 }), { fetches: 0, gaveUp: 0 });
});

test("a result the host never delivers is fetched by the view", async () => {
  assert.deepEqual(await run({ fetchWorksAt: 1 }), { fetches: 1, gaveUp: 0 });
});

test("a failed fetch is retried", async () => {
  assert.deepEqual(await run({ fetchWorksAt: 2 }), { fetches: 2, gaveUp: 0 });
});

test("it stops after the last retry and says so once", async () => {
  assert.deepEqual(await run({}), { fetches: RETRY_DELAYS_MS.length, gaveUp: 1 });
});

test("a delivered result older than the one shown is recognised, across time zones", () => {
  assert.equal(isOlder("2026-12-22T12:00:00+01:00", "2026-12-22T11:00:05Z"), true);
  assert.equal(isOlder("2026-12-22T12:00:10+01:00", "2026-12-22T11:00:05Z"), false);
  assert.equal(isOlder("2026-12-22T11:00:05Z", "2026-12-22T11:00:05Z"), false);
  assert.equal(isOlder("2026-12-22T11:00:05Z", undefined), false);
});
