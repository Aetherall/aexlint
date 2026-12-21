import {
  AdmitRequest,
  Badge,
  type Dispatcher,
  type Pass,
  type Ticket as Stub,
  type TicketRecord,
  type Turnstile,
} from "./types.js";

export function laneOf(ticket: Stub): string {
  return ticket.lane + ticket.serial;
}

export const badgeFrom = (record: TicketRecord): Badge => new Badge(record.serial);

export async function admitted(turnstile: Turnstile, serial: string): Promise<string> {
  await turnstile.admit(new Badge(serial));
  return serial;
}

export async function dispatched(dispatcher: Dispatcher, serial: string) {
  return dispatcher.send(new AdmitRequest(serial));
}

export async function inspected(dispatcher: Dispatcher, serial: string) {
  const badge = await dispatcher.send(new AdmitRequest(serial));
  return badge.serial;
}

export function printed(serial: string): Badge {
  return new Badge(serial);
}

export function first<T extends Stub>(tickets: T[]): string | undefined {
  return tickets[0]?.serial;
}

export function serialOf(pass: Pass): string {
  return pass.serial;
}

export class TicketCodes {
  private constructor() {}
  static code(ticket: Stub): string {
    return ticket.serial.toUpperCase();
  }
}

export const Lanes = {
  of: ({ lane }: Stub) => lane,
  join(ticket: Stub, other: Stub) {
    return ticket.lane === other.lane;
  },
};

export class Gate {
  readonly opened: string[] = [];
  open(ticket: Stub): void {
    this.opened.push(this.serial(ticket));
  }
  private serial(ticket: Stub): string {
    return ticket.serial;
  }
}

export function repeated(word: string, times: number): string {
  return word.repeat(times);
}

export function announce(ticket: Stub): string {
  return repeated(ticket.lane.trim(), ticket.serial.length);
}
