/** Client-safe copy of ActionState (lib/actions.ts is server-only). */
export type ActionState = {
  ok: boolean;
  message?: string;
  fields?: Record<string, string>;
  values?: Record<string, string>;
  data?: Record<string, string>;
};

export const idleState: ActionState = { ok: false };
