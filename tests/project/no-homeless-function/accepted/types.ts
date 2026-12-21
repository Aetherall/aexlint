export interface Coupon {
  readonly code: string;
}

export interface Printer {
  print(text: string): void;
}

export interface Counter {
  increment(): number;
}

export class Kiosk {
  constructor(
    readonly code: string,
    readonly printer: Printer,
  ) {}
  receipt(coupon: Coupon): string {
    return this.code + coupon.code;
  }
  static of(code: string, printer: Printer): Kiosk {
    return new Kiosk(code, printer);
  }
  private stamp(): string {
    return this.code;
  }
  stamped(): string {
    return this.stamp() + this.stamp();
  }
}
