/**
 * A guard against double submits: claim() succeeds once, then fails until
 * release(). React state updates too late for this (two clicks in one frame
 * both see the button enabled), so keep the guard in a ref.
 */
export interface SubmitGuard {
  claim(): boolean;
  release(): void;
}

export function submitGuard(): SubmitGuard {
  let held = false;
  return {
    claim() {
      if (held) return false;
      held = true;
      return true;
    },
    release() {
      held = false;
    },
  };
}
