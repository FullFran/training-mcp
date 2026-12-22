// The first tool result. The MCP Apps specification says the host must send it
// once the view is initialized, but there is no replay: a view that never gets
// it has nothing to show. ChatGPT is reported to miss it at times (openai/
// openai-apps-sdk-examples#239), so the view then reads the timer itself.

// How long to wait before each attempt. The first leaves the host time to
// deliver, so a normal render makes no extra call.
export const RETRY_DELAYS_MS: readonly number[] = [3_000, 5_000, 10_000];

export interface ArrivalOptions {
  // Whether the view has a result, from the host or from a fetch.
  arrived: () => boolean;
  // Reads the timer through the host.
  fetch: () => Promise<unknown>;
  // Runs once when the last attempt brought nothing.
  giveUp: () => void;
}

export function fetchUntilArrived(options: ArrivalOptions, delays: readonly number[] = RETRY_DELAYS_MS): void {
  const [delay, ...rest] = delays;
  if (delay === undefined) {
    options.giveUp();
    return;
  }
  setTimeout(() => {
    if (options.arrived()) return;
    void options.fetch().finally(() => {
      if (!options.arrived()) fetchUntilArrived(options, rest);
    });
  }, delay);
}

// isOlder reports whether a result was produced before the one on screen. Both
// times are the server's, so the device clock plays no part.
export function isOlder(now: string, shown: string | undefined): boolean {
  return shown !== undefined && Date.parse(now) < Date.parse(shown);
}
