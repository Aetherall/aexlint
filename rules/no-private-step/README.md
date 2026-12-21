# no-private-step

Reports a private method that hides a step of its class instead of encapsulating anything: one called from a single place, which splits its caller so the reader jumps to it and back while the caller's real size stays hidden, or one that only uses an injected collaborator, which knows how to use that collaborator and nothing of its class. Called once, it belongs inlined into its caller; working through one collaborator, it belongs in the collaborator, where other users can find it.

```json
{ "rules": { "aexlint/no-private-step": "warn" } }
```

No options.

## Example

```ts
export interface LockerStore {
  find(number: string): Promise<Locker | undefined>;
}

export class Attendant {
  readonly #log: string[] = [];
  constructor(private readonly lockers: LockerStore) {}

  async open(number: string) {
    return this.describe(await this.locker(number));
  }
  async close(number: string) {
    return this.locker(number);
  }

  // Reported: only uses `this.lockers` to call a `LockerStore`: move into `LockerStore`.
  private async locker(number: string) {
    const locker = await this.lockers.find(number);
    if (!locker) throw new Error(`no locker ${number}`);
    return locker;
  }

  // Reported: called only by `open`: inline into `open`.
  private describe(locker: Locker) {
    this.#log.push(locker.number);
    return `${locker.floor}:${this.#log.length}`;
  }
}
```

When the method also reads members of a project type it is given and computes with them, as `visit.leftAt ?? this.watch.now()`, the knowledge is that type's: move to `Visit`. When it only forwards them to the field's calls, as `templateId ? this.templates.load(templateId) : this.templates.loadDefault(schemaId)`, the knowledge is the collaborator's: move into its type.

A method that translates, handing its collaborator a value of another project type built from what it reads, as a saga's `onZipped(event: ExportZipped) { return this.bus.execute(new MailCommand({ exportId: event.id })); }`, connects two owners: the class doing the translation is its home. It is not told to move, neither to the event, which would then depend on commands and the bus, nor into the bus, which would hold saga logic. Called once, it is still told to inline into its caller; called more often, it is accepted. The same holds for command handlers and projectors that turn what they are given into another project value.

Accepted: a method called from two or more places that uses its class's state, as `record(item) { this.#sold.push(item); }`; a method referenced other than by a call, such as a callback `this.label`; a recursive method; an unused one.

Only a dependency's type can make the difference. A private `entry(item) { return this.ledger.entry(item); }` called twice, with `interface Ledger { entry(item: string): number }`, is reported to move into `Ledger`. With `type Ledger = any`, the field has no project type to move into, and it is accepted.

## What counts

- A private method is a method declared `private` or with a `#` name, with a body. Its calls are every reference to it in its class; each must be a call from another member.
- A private method using no `this` or `super` and reading or building a project type is left to [no-homeless-function](../no-homeless-function/README.md), which names the type it belongs to.
- Collaborator step: the only instance state the method uses, `this` and `super` in its body and arrow functions, is one field, every use calling a member of it, the field is injected (a constructor parameter property, or a property without initializer the constructor assigns from one of its parameters), and its type has a project owner (see [the glossary](../../docs/design/decision-model.md)). This is reported at any number of calls, and wins over inlining. When the method also reads members of a project type through one of its parameters, the home is the type read most there, unless every such read is forwarded: each read (a property access on the parameter, or a name it destructures) is, as a whole, an argument of a call on the field, or the bare test of a conditional or `if` choosing between such calls. A read combined with anything else, as an operand of `??` or a comparison, is computing.
- Translation: neither home applies when the method hands its field a value of another project type built from what it reads: an argument of a call on the field, written there or as a `const` of the method initialized with it, that is a `new` expression, or a call not made on `this`, whose value, awaited, has a project owner that is not a collaborator and not the type of one of its parameters (or of a member of their unions), with an argument reading one of its parameters of a project type. Values built for anything else, as an error it throws, and values built from primitives alone, as an id parsed from a string, are not translations. Such a method is then judged as a once-called step only.
- Once-called step: otherwise, exactly one call.

## Reporting and limits

Reports on the method's name: `onceCalledStep` ("inline into `caller`"), `collaboratorStep` ("move into `T`") and `valueStep` ("move to `T`"). No fixes.

A once-called method kept so a `try`/`catch` stays readable is reported too. Private arrow-function properties, getters and setters are not read. Calls through element access or `any` are not seen.
