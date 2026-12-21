export interface Ticket {
  readonly serial: string;
  readonly lane: string;
}

export interface TicketRecord {
  readonly serial: string;
}

export class Badge {
  constructor(readonly serial: string) {}
  matches(other: Badge): boolean {
    return other.serial === this.serial;
  }
}

export interface Turnstile {
  admit(badge: Badge): Promise<Badge | undefined>;
}

export class AdmitRequest {
  constructor(readonly serial: string) {}
}

export interface Dispatcher {
  send(request: AdmitRequest): Promise<Badge>;
}

export class Booth {
  constructor(
    readonly hall: string,
    readonly window: string,
  ) {}
  label(): string {
    return boothLabel(this.hall, this.window);
  }
}

export function boothLabel(hall: string, window: string): string {
  return `${hall}/${window}`;
}

export type Pass = Badge | Ticket;
