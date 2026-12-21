export class Locker {
  constructor(
    readonly number: string,
    readonly floor: string,
  ) {}
}

export interface LockerStore {
  find(number: string): Promise<Locker | undefined>;
}

export interface Watch {
  now(): Date;
}

export class Visit {
  constructor(readonly leftAt?: Date) {}
}
