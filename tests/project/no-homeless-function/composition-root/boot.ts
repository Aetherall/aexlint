export interface Settings {
  readonly mode: "live" | "fake";
  readonly host: string;
  readonly port: number;
}

export interface Printer {
  print(page: string): Promise<void>;
}

export interface Clock {
  now(): number;
}

export class NetworkPrinter implements Printer {
  constructor(
    private readonly clock: Clock,
    private readonly address: string,
  ) {}

  async print(page: string): Promise<void> {
    await fetch(this.address, { method: "POST", body: `${this.clock.now()} ${page}` });
  }
}

export class NullPrinter implements Printer {
  async print(): Promise<void> {}
}

export interface BootedPrinting {
  printer: Printer;
  clock: Clock;
}

export class Endpoint {
  constructor(
    readonly host: string,
    readonly port: number,
  ) {}
}

export function bootPrinting(settings: Settings, clock: Clock): BootedPrinting {
  if (settings.mode === "fake") {
    return { printer: new NullPrinter(), clock };
  }
  const printer = new NetworkPrinter(clock, `${settings.host}:${settings.port}`);
  return { printer, clock };
}

export function endpointOf(settings: Settings): Endpoint {
  return new Endpoint(settings.host, settings.port);
}
