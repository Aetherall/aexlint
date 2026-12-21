import type { Locker, LockerStore, Visit, Watch } from "./types.js";

export class Attendant {
  readonly #log: string[] = [];
  private readonly lockers: LockerStore;

  constructor(
    lockers: LockerStore,
    private readonly watch: Watch,
  ) {
    this.lockers = lockers;
  }

  async open(number: string): Promise<string> {
    const locker = await this.locker(number);
    return this.describe(locker);
  }

  async close(number: string): Promise<Locker> {
    return this.locker(number);
  }

  times(first: Visit, second: Visit): Date[] {
    return [this.leftAt(first), this.leftAt(second)];
  }

  private async locker(number: string): Promise<Locker> {
    const locker = await this.lockers.find(number);
    if (!locker) throw new Error(`no locker ${number}`);
    return locker;
  }

  private leftAt(visit: Visit): Date {
    return visit.leftAt ?? this.watch.now();
  }

  private describe(locker: Locker): string {
    this.#log.push(locker.number);
    return `${locker.floor}:${this.#log.length}`;
  }

  #flush(): number {
    const size = this.#log.length;
    this.#log.length = 0;
    return size;
  }

  reset(): number {
    return this.#flush();
  }

  private trimmed(text: string): string {
    return text.trim();
  }

  summary(text: string): string {
    return this.trimmed(text) + this.#log.length;
  }
}
