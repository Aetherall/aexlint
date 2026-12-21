# no-homeless-function

Reports a function that encodes knowledge of a project type without living on it: a free function, a member of a static-only class or of an object of functions, or a private method using no state of its class, whose body reads members of a project type or builds one. A module, a static-only class or an object of functions groups code by name, not by what it knows; a private method that uses nothing of its class only borrows a place in it. Readers of the type cannot find the knowledge, so the next one writes it again, and the type cannot keep it consistent with its own members. The declaring module of the type is not a home either: a function beside an interface is still outside it.

```json
{ "rules": { "aexlint/no-homeless-function": "warn" } }
```

No options.

## Example

Reported, each with the home it names:

```ts
// types.ts
export interface Ticket {
  readonly serial: string;
  readonly lane: string;
}
export interface TicketRecord {
  readonly serial: string;
}
export class Badge {
  constructor(readonly serial: string) {}
}
export interface Turnstile {
  admit(badge: Badge): Promise<Badge | undefined>;
}
export class Booth {
  constructor(
    readonly hall: string,
    readonly window: string,
  ) {}
  label() {
    return boothLabel(this.hall, this.window);
  }
}
export function boothLabel(hall: string, window: string) {
  return `${hall}/${window}`;
}

// readers.ts
export const laneOf = (ticket: Ticket) => ticket.lane + ticket.serial; // move to `Ticket`
export const badgeFrom = (record: TicketRecord): Badge => new Badge(record.serial); // factory on `Badge`
export async function admitted(turnstile: Turnstile, serial: string) {
  await turnstile.admit(new Badge(serial)); // move into `Turnstile`
  return serial;
}
export class TicketCodes {
  static code(ticket: Ticket) {
    return ticket.serial.toUpperCase(); // move to `Ticket`
  }
}
```

`boothLabel` reads only strings, but its caller unpacks fields of a `Booth` into it: move to `Booth`.

Accepted: utilities that read and build no project type and into which no caller unpacks a value (`padded(text, width)`), wiring whose parameters are all collaborators and which returns no project value (`mount(printer, counter)`), methods of classes with instances, and private methods using their class's state (see [no-private-step](../no-private-step/README.md)).

With `interface ToggleProps { readonly tile: Tile; readonly on: boolean }` used by nothing but `function Toggle({ tile, on }: ToggleProps)`, `ToggleProps` is skipped and `Toggle`, reading `tile.label`, is told to move to `Tile`; reading only `on`, it is accepted. Once another function also takes `ToggleProps`, both are told to move to it.

A composition root, `function bootPrinting(settings: Settings, clock: Clock): BootedPrinting` reading `settings.mode` to choose between `new NetworkPrinter(clock, address)` and `new NullPrinter()` and returning `{ printer, clock }`, is accepted: it builds services, and moving it onto `Settings` would make the settings depend on every printer. `endpointOf(settings: Settings) { return new Endpoint(settings.host, settings.port); }` builds plain data and is still told to become a factory on `Endpoint`.

A class factory or mixin, `function MakeTicketStore(collection: string) { abstract class TicketStore { laneOf(ticket: Ticket) { return ticket.lane; } } return TicketStore; }`, is accepted: the class it declares has its own `this` and is itself the home of what its methods read, so those reads are not the factory's. Its name, decorators and `extends` expression are evaluated by the factory and stay its work. A helper the factory declares for the class, `const ownerOf = (lock: Lock) => lock.owner` referenced only from the class's methods (or from other such helpers), is the class's work too; once the factory calls it itself, it is the factory's.

Only a dependency's type can make the difference. With `interface Spool { readonly thread: string }`, `wound(spool: Spool) { return spool.thread; }` is reported, to move to `Spool`. With `type Spool = { readonly [key: string]: string }`, `spool.thread` reads an index signature, no member of a type, and it is accepted.

## What counts

- Candidates are function declarations and variables initialized with a function at the top level of a module or namespace; static methods of a class that extends and implements nothing and has only static members, apart from a constructor without parameters; the members of an object literal of functions held by a module-level variable; and private methods (by modifier or `#` name) that use no `this` or `super` of their own.
- A read is a property access or an object destructuring, in the parameters and body and the functions they declare (arrow functions, nested function declarations and expressions, and methods of object literals, none of which is a home: an object literal has no named type to hold knowledge), but not in the members of a class declared in the body or in local functions only those members run, of an instance member (a property or method signature, a class property, accessor or method that is not static, or a property of the object literal a class's instance type is mapped from, as in classes a shape library builds from `Shape({ amount: Amount })`) of a value whose type has a project owner (see [the glossary](../../docs/design/decision-model.md)): a class, an interface or a type alias, through generic constraints, unions under one alias and mapped aliases such as `Readonly<T>`. `any`, `unknown`, `never`, unresolved types, anonymous object types and types of installed packages give no owner.
- A collaborator is a project type that only offers behaviour: every member others can reach is a method or a function, and every field it hides holds an object offering methods rather than data. Calls on collaborators are not reads of a value; they point to steps 4 and 5 below.
- The home is the first of: (1) the type of the value whose fields the calls unpack: two or more primitive arguments reading properties of one variable or of `this`, the one with most such arguments in a call, the first in argument order on a tie, and across calls the type unpacked most, the first on a tie (a non-primitive field passed alongside, as `this.engine`, is a value with a home of its own and does not count); (2) for a function whose only non-primitive parameter it uses as plain data (its type offers no methods, or the function calls none of them: `request.isDone()` uses the request as a value with behaviour) and whose result, awaited, is another project type, a factory on that type; (3) the type whose members it reads most; (4) the class of a `new` expression it passes to a collaborator's method whose result it uses, the command or request whose result it reads; (5) the collaborator it calls most; (6) the project type it returns, as a factory.
- A type declared in the function's module, written as the type of one of its parameters, and referenced nowhere in the program's project files but in the function's own declaration (its signature, its body, the variable or member holding it) and its own declarations is that function's input shape, as a component's props interface, not a home: no other code reads it, so knowledge moved onto it would stay as hidden as before. It is skipped at every step above; with nothing left, the function is accepted. Whether a type is referenced elsewhere is decided by the symbols the checker resolves, not by names. A function returning a class (a mixin) builds no value and is no factory.
- Wiring is a function with parameters, each an object offering methods that is a project collaborator or a type from outside the project (a union with no alias of its own, such as an indexed access into a value's type, is a project type when one of its members is, and a collaborator only when all of those are; arrays, maps and other default-library values are data), returning no project value. It is accepted.
- A composition root is a function whose result, awaited, is a service or a record of services: a project collaborator, or an object, named or not, whose every property holds a collaborator or a function, at least one a collaborator; with a union, as from branches returning different records, each member is. The result type is the checker's, declared or inferred from every `return`. It wires collaborators together, whatever it reads to choose them, and is accepted. A function returning plain data, a record with a data property among its services, or a function alone is no composition root, nor is one returning a type from outside the project, which may offer methods and still be data (a buffer, a path, a branded string, a tuple).

## Reporting and limits

Reports `homelessFunction` on the function's name, naming its home: "move to `T`", "factory on `T`", or "move into `T`" for a collaborator. No fixes.

Callers are found by name across the program's project files, through import aliases; calls through destructured or renamed references, element access or `any` are not seen, and only property reads written as arguments count as unpacking. A function reading several types picks the one read most, which can miss a home the person would choose, such as a collaborator whose error it maps. Overloads are read by their implementation. Private arrow-function properties are not candidates. Test helpers and fixtures read project types on purpose; exclude them with overrides.
