export class ExportCreated {
  constructor(
    readonly id: string,
    readonly tasks: string[],
  ) {}
}

export class ExportZipped {
  constructor(readonly id: string) {}
}

export class RenderCommand {
  constructor(
    readonly exportId: string,
    readonly task: string,
  ) {}
}

export class MailCommand {
  constructor(readonly props: { exportId: string }) {}
}

export interface Bus {
  execute(command: object): Promise<void>;
}

export class ExportSaga {
  constructor(private readonly bus: Bus) {}

  async handle(event: ExportCreated | ExportZipped): Promise<void> {
    if (event instanceof ExportCreated) {
      await this.onCreated(event);
      await this.onCreated(event);
      return;
    }
    await this.onZipped(event);
    await this.onZipped(event);
  }

  private async onCreated({ id, tasks }: ExportCreated): Promise<void> {
    await Promise.all(tasks.map((task) => this.bus.execute(new RenderCommand(id, task))));
  }

  private async onZipped(event: ExportZipped): Promise<void> {
    await this.bus.execute(new MailCommand({ exportId: event.id }));
  }
}
