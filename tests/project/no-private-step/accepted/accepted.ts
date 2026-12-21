export interface Shelf {
  stock(item: string): number;
}

export class Clerk {
  readonly #sold: string[] = [];
  private readonly ledger = new Map<string, number>();

  constructor(private readonly shelf: Shelf) {}

  sell(item: string): number {
    this.record(item);
    return this.left(item);
  }

  refund(item: string): number {
    this.record(item);
    return this.left(item) + this.count(3);
  }

  restock(item: string): number {
    return this.left(item) + [item].map(() => this.label).length;
  }

  private record(item: string): void {
    this.#sold.push(item);
  }

  private left(item: string): number {
    return this.shelf.stock(item) - this.#sold.length;
  }

  private label(): string {
    return String(this.ledger.size);
  }

  private count(n: number): number {
    return n > 0 && this.ledger.size > 0 ? this.count(n - 1) : this.#sold.length;
  }

  private unused(): number {
    return this.#sold.length;
  }

  private tally(): number {
    return this.ledger.get("total") ?? 0;
  }

  totals(): number[] {
    return [this.tally(), this.tally()];
  }
}
