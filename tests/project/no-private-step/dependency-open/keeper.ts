import type { Ledger } from "./ledger.js";

export class Keeper {
  constructor(private readonly ledger: Ledger) {}

  first(item: string): number {
    return this.entry(item);
  }

  second(item: string): number {
    return this.entry(item) + 1;
  }

  private entry(item: string): number {
    return this.ledger.entry(item);
  }
}
