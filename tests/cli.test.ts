import assert from "node:assert/strict";
import { spawnSync, type SpawnSyncOptionsWithStringEncoding } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { test, type TestContext } from "node:test";
import { fileURLToPath } from "node:url";

const cli = fileURLToPath(new URL("../dist/src/cli.js", import.meta.url));
const { version } = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));
const depthViolation = "publish(encode(parse(read(input))));\n";

interface Diagnostic {
  code: string;
  severity: string;
  filename: string;
  message: string;
}

function snapshot(root: string): Record<string, string> {
  const files: Record<string, string> = {};
  for (const entry of readdirSync(root, { recursive: true, withFileTypes: true })) {
    const path = join(entry.parentPath, entry.name);
    files[path] = entry.isDirectory() ? "directory" : readFileSync(path).toString("base64");
  }
  return files;
}

function consumer(t: TestContext, shared?: string) {
  const root = mkdtempSync(join(tmpdir(), "aexlint-cli-"));
  const outside = mkdtempSync(join(tmpdir(), "aexlint-baseline-"));
  const baseline = join(outside, "baseline");
  const cache = shared ?? join(outside, "cache");
  t.after(() => {
    rmSync(root, { recursive: true, force: true });
    rmSync(outside, { recursive: true, force: true });
  });
  const write = (name: string, source: string) => {
    const path = join(root, name);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, source);
  };
  write("package.json", JSON.stringify({ private: true, type: "module" }));
  const options: SpawnSyncOptionsWithStringEncoding = {
    cwd: root,
    encoding: "utf8",
    timeout: 60_000,
    env: { ...process.env, AEXLINT_CACHE_DIR: cache },
  };
  const run = (args: string[], expectedStatus = 0) => {
    const before = snapshot(root);
    const result = spawnSync(process.execPath, [cli, ...args], options);
    if (result.error) throw result.error;
    assert.deepEqual(
      snapshot(root),
      before,
      "CLI must not create, remove, or modify consumer files",
    );
    assert.equal(result.signal, null);
    assert.equal(
      result.status,
      expectedStatus,
      `${args.join(" ")}\n${result.stdout}\n${result.stderr}`,
    );
    return result.stdout + result.stderr;
  };
  const report = (args: string[] = [], expectedStatus = 0): Diagnostic[] => {
    const output = run(["check", "--format", "json", ...args], expectedStatus);
    const parsed = JSON.parse(output) as { diagnostics: Diagnostic[] };
    assert.ok(Array.isArray(parsed.diagnostics));
    return parsed.diagnostics;
  };
  const check = (args: string[] = [], expectedStatus = 0): Diagnostic[] => {
    const diagnostics = report(args, expectedStatus);
    for (const diagnostic of diagnostics) {
      assert.equal(diagnostic.severity, "error");
      assert.match(diagnostic.code, /^aexlint(?:-typed)?\(/);
    }
    return diagnostics;
  };
  const record = (args: string[] = []) => {
    assert.match(run(["check", "--write-baseline", baseline, ...args]), /aexlint: recorded \d+/);
    return readFileSync(baseline, "utf8")
      .split("\n")
      .filter((line) => line && !line.startsWith("#"));
  };
  return { write, run, report, check, record, baseline, cache };
}

function codes(diagnostics: Diagnostic[]): string[] {
  return diagnostics.map(({ code }) => code).toSorted();
}

function sorted(diagnostics: Diagnostic[]): Diagnostic[] {
  return diagnostics.toSorted((a, b) => a.code.localeCompare(b.code));
}

function recordedFiles(lines: string[]): (string | undefined)[] {
  return lines.map((line) => line.split("\t")[0]);
}

function filenames(diagnostics: Diagnostic[]): string[] {
  return diagnostics.map(({ filename }) => filename).toSorted();
}

test("CLI defaults to the current directory and enforces limits as errors", (t) => {
  const { write, check } = consumer(t);
  write("depth.ts", depthViolation);
  write("complexity.ts", "result(a(), b(), c(), d());\n");
  write("decision.ts", "const value = a && (b || (c && d));\n");
  assert.deepEqual(codes(check([], 1)), [
    "aexlint(max-decision-depth)",
    "aexlint(max-expression-complexity)",
    "aexlint(max-expression-depth)",
  ]);
  assert.deepEqual(codes(check(["depth.ts", "decision.ts"], 1)), [
    "aexlint(max-decision-depth)",
    "aexlint(max-expression-depth)",
  ]);
  write("depth.ts", "publish(encode(parse(input)));\n");
  write("complexity.ts", "result(a(), b(), c());\n");
  write("decision.ts", "const value = a && (b || c);\n");
  assert.deepEqual(check(), []);
});

test("CLI ignores root and nested Oxlint configs and never enables builtin rules", (t) => {
  const { write, check } = consumer(t);
  const config = JSON.stringify({
    rules: { "no-debugger": "error", "aexlint/max-expression-depth": "off" },
    ignorePatterns: ["**/violation.ts"],
  });
  write(".oxlintrc.json", config);
  write("nested/.oxlintrc.json", config);
  write("clean.ts", "debugger;\nconst unused = 1;\nif (true) {}\n");
  write("nested/clean.ts", "debugger;\nconst unused = 1;\n");
  write("violation.ts", depthViolation);
  write("nested/violation.ts", depthViolation);
  assert.deepEqual(check(["clean.ts", "nested/clean.ts"]), []);
  const diagnostics = check([], 1);
  assert.deepEqual(codes(diagnostics), [
    "aexlint(max-expression-depth)",
    "aexlint(max-expression-depth)",
  ]);
  assert.deepEqual(diagnostics.map(({ filename }) => filename.replaceAll("\\", "/")).toSorted(), [
    "nested/violation.ts",
    "violation.ts",
  ]);
});

test("CLI enables every syntax rule", (t) => {
  const { write, check } = consumer(t);
  write("else.ts", "if (a) work(); else if (b) other();\n");
  write("held.ts", "if (a) { if (b) { if (c) { if (d) work(); } } }\n");
  write("multiline.ts", "if (a &&\n b) work();\n");
  write("predicate.ts", "if (node.type === 'Array' || node.type === 'Object') use(node);\n");
  write(
    "assembly.ts",
    'export function start() {\n  spawn(command, [first, second, ...rest], { cwd: root, env, stdio: "inherit" });\n}\n',
  );
  assert.deepEqual(codes(check([], 1)), [
    "aexlint(max-call-assembly)",
    "aexlint(max-held-context)",
    "aexlint(no-else-if)",
    "aexlint(no-multiline-condition)",
    "aexlint(prefer-domain-predicate)",
  ]);
  write("held.ts", "if (a) { if (b) { if (c) work(); } }\n");
  assert.deepEqual(check(["held.ts"]), []);
});

test("CLI resolves imported types and enables typed rules with --typed", (t) => {
  const { write, check } = consumer(t);
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", types: [] },
      include: ["*.ts"],
    }),
  );
  write("dependency.ts", "export declare const value: { id: string } | undefined;\n");
  write("input.ts", 'import { value } from "./dependency.js";\nif (value !== undefined) {}\n');
  write(
    "clock.ts",
    "export class Clock {\n  note?: string;\n  hasNote() {\n    return this.note !== undefined;\n  }\n}\n",
  );
  write(
    "contract.ts",
    'import type { Clock } from "./clock.js";\nexport const label = (clock: Clock) => (clock.note !== undefined ? "noted" : "");\n',
  );
  assert.deepEqual(check(), []);
  assert.deepEqual(codes(check(["--typed"], 1)), [
    "aexlint(no-fact-outside-owner)",
    "aexlint(no-homeless-function)",
    "aexlint(prefer-truthy-presence-check)",
  ]);
  write("dependency.ts", "export declare const value: string | undefined;\n");
  assert.deepEqual(codes(check(["--typed"], 1)), [
    "aexlint(no-fact-outside-owner)",
    "aexlint(no-homeless-function)",
  ]);
});

test("CLI reports predicate contracts and observes dependency-only changes", (t) => {
  const { write, check } = consumer(t);
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", types: [] },
      include: ["*.ts"],
    }),
  );
  write("product.ts", "export interface Product { category: string; id: string }\n");
  write(
    "guard.ts",
    'import type { Product } from "./product.js";\nexport const isPhysical = (value: Product | undefined): value is Product => !!value && value.category === "physical";\n',
  );
  assert.deepEqual(check(), []);
  const diagnostics = sorted(check(["--typed"], 1));
  assert.deepEqual(codes(diagnostics), [
    "aexlint(no-homeless-function)",
    "aexlint(no-overbroad-type-predicate)",
  ]);
  assert.match(diagnostics[1]!.message, /false|reject/i);
  assert.doesNotMatch(diagnostics[1]!.message, /"restrictions"|"observedHarm"/);
  write("product.ts", 'export interface Product { category: "physical"; id: string }\n');
  assert.deepEqual(codes(check(["--typed"], 1)), ["aexlint(no-homeless-function)"]);
});

test("CLI keeps syntax findings of unchanged files and recomputes them when a file changes", (t) => {
  const { write, check, cache } = consumer(t);
  write("deep.js", depthViolation);
  write("flat.js", "publish(input);\n");
  const first = check(["--no-cache"], 1);
  assert.deepEqual(codes(first), ["aexlint(max-expression-depth)"]);
  assert.equal(existsSync(cache), false);
  assert.deepEqual(check([], 1), first);
  assert.equal(readdirSync(cache).length, 1);
  assert.deepEqual(check([], 1), first);
  write("flat.js", depthViolation);
  const files = check([], 1).map(({ filename }) => filename);
  assert.deepEqual(files.toSorted(), ["deep.js", "flat.js"]);
  write("deep.js", "publish(input);\n");
  assert.deepEqual(
    check([], 1).map(({ filename }) => filename),
    ["flat.js"],
  );
});

function guard(name: string): string {
  return `import type { Product } from "./product.js";\nexport const ${name} = (value: Product | undefined): value is Product => !!value && value.category === "physical";\n`;
}

test("CLI keeps typed findings of unchanged projects and recomputes them when files are added", (t) => {
  const { write, check, cache } = consumer(t);
  const kept = () =>
    readdirSync(cache, { recursive: true }).filter((name) => String(name).endsWith(".run"));
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", types: [] },
      include: ["*.ts"],
    }),
  );
  write("product.ts", "export interface Product { category: string; id: string }\n");
  write("guard.ts", guard("isPhysical"));
  assert.deepEqual(check(["--no-cache"]), []);
  const first = check(["--typed", "--no-cache"], 1);
  assert.equal(existsSync(cache), false);
  assert.deepEqual(check(["--typed"], 1), first);
  assert.equal(kept().length, 1);
  assert.deepEqual(check(["--typed"], 1), first);
  write("other.ts", guard("isShipped"));
  const files = check(["--typed"], 1).map(({ filename }) => filename);
  assert.deepEqual(files.toSorted(), ["guard.ts", "guard.ts", "other.ts", "other.ts"]);
});

test("CLI reuses findings from another checkout of the same files and keeps those of each", (t) => {
  const first = consumer(t);
  const second = consumer(t, first.cache);
  const kept = () =>
    readdirSync(first.cache, { recursive: true }).filter((name) => String(name).endsWith(".run"));
  const config = JSON.stringify({
    compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", types: [] },
    include: ["*.ts"],
  });
  for (const { write } of [first, second]) {
    write("tsconfig.json", config);
    write("product.ts", "export interface Product { category: string; id: string }\n");
    write("guard.ts", guard("isPhysical") + depthViolation);
  }
  const found = sorted(first.check(["--typed"], 1));
  assert.deepEqual(codes(found), [
    "aexlint(max-expression-depth)",
    "aexlint(no-homeless-function)",
    "aexlint(no-overbroad-type-predicate)",
  ]);
  assert.deepEqual(sorted(second.check(["--typed"], 1)), found);
  assert.equal(kept().length, 1);
  second.write("product.ts", 'export interface Product { category: "physical"; id: string }\n');
  assert.deepEqual(codes(second.check(["--typed"], 1)), [
    "aexlint(max-expression-depth)",
    "aexlint(no-homeless-function)",
  ]);
  assert.equal(kept().length, 2);
  assert.deepEqual(sorted(first.check(["--typed"], 1)), found);
  assert.equal(kept().length, 2);
});

test("CLI respects ignore files, repeated ignore patterns, and disable comments", (t) => {
  const { write, check } = consumer(t);
  write(".gitignore", "git-ignored.ts\n");
  write(".eslintignore", "ignored.ts\n");
  for (const name of ["git-ignored.ts", "ignored.ts", "first.ts", "second.ts"]) {
    write(name, depthViolation);
  }
  write(
    "disabled.ts",
    `// oxlint-disable-next-line aexlint/max-expression-depth\n${depthViolation}`,
  );
  assert.deepEqual(codes(check([], 1)), [
    "aexlint(max-expression-depth)",
    "aexlint(max-expression-depth)",
  ]);
  assert.deepEqual(check(["--ignore-pattern", "first.ts", "--ignore-pattern", "second.ts"]), []);
});

test("CLI skips globs listed in .aexlintignore in addition to other ignore sources", (t) => {
  const { write, check } = consumer(t);
  write(".aexlintignore", "# generated code\n\ngenerated/**\n  *.legacy.ts  \n");
  for (const name of ["generated/output.ts", "old.legacy.ts", "kept.ts", "extra.ts"]) {
    write(name, depthViolation);
  }
  assert.deepEqual(filenames(check([], 1)), ["extra.ts", "kept.ts"]);
  assert.deepEqual(filenames(check(["--ignore-pattern", "extra.ts"], 1)), ["kept.ts"]);
});

test("CLI skips diagnostics recorded in a baseline but reports new ones", (t) => {
  const { write, run, check, record, baseline } = consumer(t);
  const skip = (args: string[] = [], expectedStatus = 0) =>
    check(["--baseline", baseline, ...args], expectedStatus);
  const complexity = "result(a(), b(), c(), d());\n";
  write("legacy.ts", depthViolation + complexity);
  write("other.ts", depthViolation);
  write("broken.ts", "export const = ;\n");
  const recorded = record();
  assert.equal(recorded.length, 3);
  assert.ok(
    recorded.some((line) => line.startsWith('"legacy.ts"\taexlint(max-expression-depth)\t"')),
  );
  assert.equal(check(["legacy.ts", "other.ts"], 1).length, 3);
  assert.deepEqual(skip(["legacy.ts", "other.ts"]), []);
  const remaining = JSON.parse(run(["check", "--format", "json", "--baseline", baseline], 1));
  assert.deepEqual(
    remaining.diagnostics.map(({ filename, message }: Diagnostic) => [filename, message]),
    [["broken.ts", "Unexpected token"]],
  );
  write("legacy.ts", `\n\n${complexity}${depthViolation}`);
  assert.deepEqual(skip(["legacy.ts"]), []);
  write("legacy.ts", `${depthViolation}${complexity}publish(encode(parse(read(other))));\n`);
  assert.deepEqual(codes(skip(["legacy.ts"], 1)), ["aexlint(max-expression-depth)"]);
  write("legacy.ts", `${depthViolation}a(b(c(d(e(input)))));\n`);
  const changed = skip(["legacy.ts"], 1);
  assert.equal(changed.length, 1);
  assert.match(changed[0]?.message ?? "", /depth is 5/);
  write("other.ts", depthViolation + depthViolation);
  assert.equal(skip(["other.ts"], 1).length, 1);
  write("other.ts", "export {};\n");
  assert.deepEqual(skip(["other.ts"]), []);
});

test("CLI baselines are unaffected by a suppressed copy of a finding", (t) => {
  const { write, check, record, baseline } = consumer(t);
  const suppression = "// oxlint-disable-next-line aexlint/max-expression-depth\n";
  write("legacy.ts", suppression + depthViolation + depthViolation);
  assert.equal(check([], 1).length, 1);
  record();
  assert.deepEqual(check(["--baseline", baseline]), []);
  write("legacy.ts", suppression + depthViolation + depthViolation + depthViolation);
  assert.equal(check(["--baseline", baseline], 1).length, 1);
});

test("CLI baselines files whose names look like comments or hold tabs", (t) => {
  const { write, check, record, baseline } = consumer(t);
  write("#legacy.ts", depthViolation);
  write("tab\tname.ts", depthViolation);
  assert.equal(record().length, 2);
  assert.deepEqual(check(["--baseline", baseline]), []);
});

test("CLI rejects conflicting, missing, and malformed baselines", (t) => {
  const { run, baseline } = consumer(t);
  assert.match(
    run(["check", "--write-baseline", baseline, "--format", "json"], 2),
    /--write-baseline cannot be combined with --format/,
  );
  assert.match(
    run(["check", "--baseline", baseline, "--write-baseline", baseline], 2),
    /--baseline cannot be combined with --write-baseline/,
  );
  assert.match(run(["check", "--baseline", baseline], 2), /ENOENT/);
  writeFileSync(baseline, "not a baseline\n");
  assert.match(run(["check", "--baseline", baseline], 2), /Malformed baseline line/);
});

test("CLI --write-baseline shows why Oxlint failed and writes nothing", (t) => {
  const { run, baseline } = consumer(t);
  const output = run(["check", "--write-baseline", baseline, "missing.ts"], 2);
  assert.match(output, /no baseline recorded; the run failed:\nNo files found to lint/);
  assert.ok(!existsSync(baseline));
});

test("CLI --write-baseline replaces the whole file without paths", (t) => {
  const { write, record } = consumer(t);
  write("first.ts", depthViolation);
  write("second.ts", "if (a) work(); else if (b) other();\n");
  const all = record();
  assert.ok(all.some((line) => line.startsWith('"second.ts"\taexlint(no-else-if)')));
  write("second.ts", "export {};\n");
  assert.deepEqual(
    record().map((line) => line.split("\t").slice(0, 2)),
    [['"first.ts"', "aexlint(max-expression-depth)"]],
  );
});

test("CLI --write-baseline with paths replaces only the entries under them", (t) => {
  const { write, run, record, baseline } = consumer(t);
  write("first.ts", depthViolation);
  write("first.tsx", depthViolation);
  write("src/a.ts", depthViolation);
  write("src/b.ts", depthViolation);
  assert.deepEqual(recordedFiles(record()), [
    '"first.ts"',
    '"first.tsx"',
    '"src/a.ts"',
    '"src/b.ts"',
  ]);
  write("first.ts", "export {};\n");
  write("src/a.ts", depthViolation + depthViolation);
  write("src/b.ts", "export {};\n");
  assert.deepEqual(recordedFiles(record(["first.ts"])), [
    '"first.tsx"',
    '"src/a.ts"',
    '"src/b.ts"',
  ]);
  assert.deepEqual(recordedFiles(record(["src"])), ['"first.tsx"', '"src/a.ts"', '"src/a.ts"']);
  assert.match(run(["check", "--write-baseline", baseline, "src"]), /kept 1 outside/);
  writeFileSync(baseline, "not a baseline\n");
  assert.match(run(["check", "--write-baseline", baseline, "src"], 2), /Malformed baseline line/);
});

test("CLI checks one checkout against a baseline recorded in another", (t) => {
  const base = consumer(t);
  const head = consumer(t);
  for (const checkout of [base, head]) checkout.write("src/legacy.ts", depthViolation);
  const recorded = base.record();
  assert.equal(recorded.length, 1);
  assert.ok(recorded[0]?.startsWith('"src/legacy.ts"\taexlint(max-expression-depth)\t'));
  assert.deepEqual(head.check(["--baseline", base.baseline]), []);
  head.write("src/new.ts", depthViolation);
  assert.deepEqual(filenames(head.check(["--baseline", base.baseline], 1)), ["src/new.ts"]);
});

test("CLI skips baseline typed diagnostics", (t) => {
  const { write, check, record, baseline } = consumer(t);
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", types: [] },
      include: ["*.ts"],
    }),
  );
  write("dependency.ts", "export declare const value: { id: string } | undefined;\n");
  write("input.ts", 'import { value } from "./dependency.js";\nif (value !== undefined) {}\n');
  assert.equal(record(["--typed"]).length, 1);
  assert.deepEqual(check(["--typed", "--baseline", baseline]), []);
  write(
    "input.ts",
    'import { value } from "./dependency.js";\nif (value !== undefined) {}\nif (value !== undefined) {}\n',
  );
  assert.deepEqual(codes(check(["--typed", "--baseline", baseline], 1)), [
    "aexlint(prefer-truthy-presence-check)",
  ]);
});

test("CLI baselines report only the file joining an over-limit spread", (t) => {
  const { write, check, record, baseline } = consumer(t);
  const flags = ["--typed"];
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { strict: true, target: "ESNext", module: "NodeNext", types: [] },
      include: ["*.ts"],
    }),
  );
  write("kinds.ts", 'export type Kind = "a" | "b" | "c";\n');
  write(
    "inventory.ts",
    'export class InventoryItem {\n  sku = { serialize: () => "alpha" };\n  getPackaging() {\n    return { is: (value: string) => value === "boxed" };\n  }\n}\n',
  );
  const participant = (name: string) =>
    write(
      `${name}.ts`,
      [
        'import type { Kind } from "./kinds.js";',
        'import type { InventoryItem } from "./inventory.js";',
        'export const kind = (value: Kind) => value === "a";',
        "export const project = (item: InventoryItem) => ({",
        "  sku: item.sku.serialize(),",
        '  boxed: item.getPackaging().is("boxed"),',
        "});",
        "",
      ].join("\n"),
    );
  for (const name of ["first", "second", "third", "fourth", "fifth"]) participant(name);
  assert.deepEqual(codes(check(flags, 1)), [
    ...Array(5).fill("aexlint(max-interpretation-spread)"),
    ...Array(5).fill("aexlint(max-projection-spread)"),
    ...Array(5).fill("aexlint(no-homeless-function)"),
  ]);
  assert.equal(record(flags).length, 15);
  participant("sixth");
  assert.deepEqual(
    check([...flags, "--baseline", baseline], 1)
      .map(({ code, filename }) => [code, filename])
      .toSorted(),
    [
      ["aexlint(max-interpretation-spread)", "sixth.ts"],
      ["aexlint(max-projection-spread)", "sixth.ts"],
      ["aexlint(no-homeless-function)", "sixth.ts"],
    ],
  );
});

test("CLI skips typed rules outside TypeScript projects and fails on malformed source", (t) => {
  const { write, run, baseline } = consumer(t);
  write("input.ts", "export const value = 1;\n");
  run(["check", "--format", "default", "--typed", "input.ts"]);
  run(["check", "--typed", "--write-baseline", baseline, "input.ts"]);
  assert.ok(existsSync(baseline));
  write("broken.ts", "export const = ;\n");
  const report = JSON.parse(run(["check", "--format", "json", "broken.ts"], 1));
  assert.equal(report.diagnostics[0].filename, "broken.ts");
  assert.equal(report.diagnostics[0].message, "Unexpected token");
});

test("CLI supports help/version, rejects invalid arguments, and honors --", (t) => {
  const { write, run, check } = consumer(t);
  for (const flag of ["--help", "-h"]) {
    assert.match(run([flag]), /check/);
    assert.match(run(["check", flag]), /--typed/);
  }
  for (const flag of ["--version", "-V"]) {
    assert.ok(run([flag]).includes(version));
  }
  for (const args of [
    ["unknown-command"],
    ["--unknown"],
    ["check", "--unknown"],
    ["check", "--format"],
    ["check", "--ignore-pattern"],
  ]) {
    assert.match(run(args, 2), /unknown|unexpected|invalid|requires|missing|expected/i);
  }
  write("--typed.ts", depthViolation);
  assert.deepEqual(codes(check(["--", "--typed.ts"], 1)), ["aexlint(max-expression-depth)"]);
});

function severities(diagnostics: Diagnostic[]): string[][] {
  return diagnostics.map(({ code, severity }) => [code, severity]).toSorted();
}

test("CLI reports info rules from .aexlintrc.json without failing and silences off rules", (t) => {
  const { write, run, report, check } = consumer(t);
  write(
    ".aexlintrc.json",
    JSON.stringify({
      rules: {
        "max-expression-depth": "info",
        "no-else-if": "off",
        "no-fact-outside-owner": "info",
      },
    }),
  );
  write("depth.ts", depthViolation);
  write("else.ts", "if (a) work(); else if (b) other();\n");
  assert.deepEqual(severities(report()), [["aexlint(max-expression-depth)", "warning"]]);
  assert.match(run(["check"]), /depth\.ts[\s\S]*Found 1 warning and 0 errors/);
  assert.match(
    run(["check", "--format", "unix"]),
    /depth\.ts:1:\d+: .*\[Warning\/aexlint\(max-expression-depth\)\]/,
  );
  write("complexity.ts", "result(a(), b(), c(), d());\n");
  assert.deepEqual(severities(report([], 1)), [
    ["aexlint(max-expression-complexity)", "error"],
    ["aexlint(max-expression-depth)", "warning"],
  ]);
  assert.deepEqual(codes(check(["complexity.ts"], 1)), ["aexlint(max-expression-complexity)"]);
});

test("CLI baselines record and skip info findings like errors", (t) => {
  const { write, report, record, baseline } = consumer(t);
  write("legacy.ts", depthViolation);
  assert.equal(record().length, 1);
  write(".aexlintrc.json", JSON.stringify({ rules: { "max-expression-depth": "info" } }));
  assert.deepEqual(report(["--baseline", baseline]), []);
  write("fresh.ts", depthViolation);
  assert.deepEqual(severities(report(["--baseline", baseline])), [
    ["aexlint(max-expression-depth)", "warning"],
  ]);
  assert.deepEqual(recordedFiles(record()), ['"fresh.ts"', '"legacy.ts"']);
  write(".aexlintrc.json", JSON.stringify({ rules: { "max-expression-depth": "off" } }));
  assert.deepEqual(record(), []);
});

test("CLI rejects malformed .aexlintrc.json, unknown rules and unknown levels", (t) => {
  const { write, run } = consumer(t);
  write("depth.ts", depthViolation);
  for (const [config, problem] of [
    ["{ rules: ", /\.aexlintrc\.json: .*JSON/],
    ["[]", /\.aexlintrc\.json: expected an object/],
    ['{ "limits": {} }', /unknown key "limits"/],
    ['{ "rules": ["no-else-if"] }', /"rules" must map rule names/],
    ['{ "rules": { "aexlint/no-else-if": "off" } }', /unknown rule "aexlint\/no-else-if"/],
    ['{ "rules": { "no-such-rule": "off" } }', /unknown rule "no-such-rule"/],
    ['{ "rules": { "no-else-if": "warn" } }', /rule "no-else-if" has level "warn"/],
    ['{ "rules": { "no-else-if": "toString" } }', /rule "no-else-if" has level "toString"/],
  ] as const) {
    write(".aexlintrc.json", config);
    assert.match(run(["check"], 2), problem);
  }
});
