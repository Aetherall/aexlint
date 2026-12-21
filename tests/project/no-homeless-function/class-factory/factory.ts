export class Ticket {
  constructor(
    readonly serial: string,
    readonly lane: string,
  ) {}
}

export function MakeTicketStore(collection: string) {
  abstract class TicketStore {
    readonly collection = collection;

    laneOf(ticket: Ticket): string {
      return ticket.lane;
    }

    serialOf(ticket: Ticket): string {
      return ticket.serial;
    }
  }
  return TicketStore;
}

type Constructor = abstract new (...args: never[]) => object;

export function Stamped<T extends Constructor>(Base: T) {
  abstract class Stamped extends Base {
    stamp(ticket: Ticket): string {
      return `${ticket.lane}:${ticket.serial}`;
    }
  }
  return Stamped;
}

export function laneCount(tickets: Ticket[]): number {
  return new Set(tickets.map((ticket) => ticket.lane)).size;
}
