import type { Spool } from "./spool.js";

export function wound(spool: Spool): string {
  return spool.thread ?? "";
}
