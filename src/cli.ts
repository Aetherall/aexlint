#!/usr/bin/env node
import { spawnSync, type SpawnSyncOptionsWithStringEncoding } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";
import { formatBaseline, parseBaseline, projectPath, type BaselineEntry } from "./baseline.ts";
import { rules as syntaxRules, typedRuleNames } from "./rules.ts";

const ignoreFile = ".aexlintignore";
const configFile = ".aexlintrc.json";
const levels = new Map([
  ["error", "error"],
  ["info", "warn"],
  ["off", "off"],
]);

interface Reported {
  filename: string;
  code?: string;
  message: string;
  labels: unknown[];
}

const help = `Usage: aexlint check [options] [paths...]

Check the current directory when no paths are supplied.

  --typed                  Include type-aware rules (requires a TS project)
  --no-cache               Recompute every finding instead of reusing those of unchanged files and projects
  -f, --format <format>     Oxlint output format (default: default)
  --ignore-pattern <glob>   Additional ignore pattern; repeatable
  --baseline <file>        Skip diagnostics recorded in a baseline file
  --write-baseline <file>  Record current diagnostics in a baseline file instead of reporting them;
                           with paths, replace only the entries under those paths
  -h, --help                Show help
  -V, --version             Show version

Uses standalone defaults, not project Oxlint configurations.
Reads ignore globs from .aexlintignore in the current directory.
Reads rule levels from .aexlintrc.json in the current directory:
  { "rules": { "<rule>": "error" | "info" | "off" } }
Info findings are reported without failing the command.
Baseline paths are relative to the current directory.
Use -- before paths beginning with a dash.
`;

function readIgnorePatterns(): string[] {
  if (!existsSync(ignoreFile)) return [];
  const lines = readFileSync(ignoreFile, "utf8").split(/\r?\n/);
  return lines.map((line) => line.trim()).filter((line) => line && !line.startsWith("#"));
}

function configError(problem: string): Error {
  return new Error(`${configFile}: ${problem}`);
}

function parseConfig(): unknown {
  try {
    return JSON.parse(readFileSync(configFile, "utf8"));
  } catch (error) {
    throw configError(error instanceof Error ? error.message : String(error));
  }
}

function readRuleLevels(): Map<string, string> {
  if (!existsSync(configFile)) return new Map();
  const config = parseConfig();
  const known = new Set([...Object.keys(syntaxRules), ...typedRuleNames]);
  if (typeof config !== "object" || config === null || Array.isArray(config)) {
    throw configError('expected an object such as { "rules": { "no-else-if": "info" } }');
  }
  const { rules = {}, ...rest } = config as { rules?: unknown };
  const unexpected = Object.keys(rest);
  if (unexpected.length) throw configError(`unknown key "${unexpected[0]}"; expected "rules"`);
  if (typeof rules !== "object" || rules === null || Array.isArray(rules)) {
    throw configError('"rules" must map rule names to "error", "info" or "off"');
  }
  const configured = new Map<string, string>();
  for (const [name, level] of Object.entries(rules)) {
    if (!known.has(name)) throw configError(`unknown rule "${name}"`);
    const severity = levels.get(level);
    if (!severity) {
      throw configError(
        `rule "${name}" has level ${JSON.stringify(level)}; expected "error", "info" or "off"`,
      );
    }
    configured.set(`aexlint/${name}`, severity);
  }
  return configured;
}

function applyRuleLevels(rules: Record<string, unknown>, configured: Map<string, string>): void {
  for (const [rule, severity] of configured) {
    const setting = rules[rule];
    if (setting === undefined) continue;
    if (severity === "off") delete rules[rule];
    else rules[rule] = Array.isArray(setting) ? [severity, ...setting.slice(1)] : severity;
  }
}

function cacheDirectory(): string {
  if (process.env.AEXLINT_CACHE_DIR) return resolve(process.env.AEXLINT_CACHE_DIR);
  if (process.platform === "darwin") return join(homedir(), "Library/Caches/aexlint");
  return join(process.env.XDG_CACHE_HOME || join(homedir(), ".cache"), "aexlint");
}

function failed(reason: string): Error {
  return new Error(`no baseline recorded; the run failed:\n${reason}`);
}

function within(scopes: string[], { file }: BaselineEntry): boolean {
  return scopes.some((scope) => !scope || file === scope || file.startsWith(`${scope}/`));
}

function keptEntries(file: string, paths: string[]): BaselineEntry[] {
  if (!paths.length || !existsSync(file)) return [];
  const scopes = paths.map((path) => projectPath(process.cwd(), resolve(path)));
  return parseBaseline(readFileSync(file, "utf8")).filter((entry) => !within(scopes, entry));
}

function writeBaseline(file: string, output: string, recorded: string, paths: string[]): number {
  let diagnostics: Reported[];
  try {
    ({ diagnostics } = JSON.parse(output) as { diagnostics: Reported[] });
  } catch {
    throw failed(output.trim());
  }
  const failure = diagnostics.find(({ code, labels }) => !code && !labels.length);
  if (failure) throw failed(failure.message);
  const entries = existsSync(recorded) ? parseBaseline(readFileSync(recorded, "utf8")) : [];
  const kept = keptEntries(file, paths);
  writeFileSync(file, formatBaseline([...kept, ...entries]));
  const outside = kept.length ? `, kept ${kept.length} outside the checked paths` : "";
  console.log(`aexlint: recorded ${entries.length} diagnostics in ${file}${outside}`);
  return 0;
}

function oxlintOptions(
  env: NodeJS.ProcessEnv,
  record: string | undefined,
): SpawnSyncOptionsWithStringEncoding {
  return {
    env,
    encoding: "utf8",
    maxBuffer: 1024 * 1024 * 1024,
    stdio: ["inherit", record ? "pipe" : "inherit", "inherit"],
  };
}

function check(): number {
  const { values, positionals } = parseArgs({
    allowPositionals: true,
    options: {
      typed: { type: "boolean" },
      format: { type: "string", short: "f" },
      "ignore-pattern": { type: "string", multiple: true },
      baseline: { type: "string" },
      "write-baseline": { type: "string" },
      "no-cache": { type: "boolean" },
      help: { type: "boolean", short: "h" },
      version: { type: "boolean", short: "V" },
    },
  });
  if (values.help) {
    console.log(help);
    return 0;
  }
  if (values.version) {
    const manifest = JSON.parse(
      readFileSync(new URL("../../package.json", import.meta.url), "utf8"),
    );
    console.log(manifest.version);
    return 0;
  }
  const [command, ...paths] = positionals;
  if (command !== "check") throw new Error("Expected 'check'. Run aexlint --help for usage.");
  const { baseline, "write-baseline": record } = values;
  if (baseline && record) {
    throw new Error("--baseline cannot be combined with --write-baseline.");
  }
  if (record && values.format) {
    throw new Error("--write-baseline cannot be combined with --format.");
  }
  if (baseline) parseBaseline(readFileSync(baseline, "utf8"));
  if (record) keptEntries(record, paths);
  const configured = readRuleLevels();

  const rules: Record<string, unknown> = {
    "aexlint/max-expression-depth": ["error", { max: 3 }],
    "aexlint/max-expression-complexity": ["error", { max: 4 }],
    "aexlint/max-decision-depth": ["error", { max: 2 }],
    "aexlint/max-call-assembly": ["error", { maxWidth: 60, maxReferences: 3 }],
    "aexlint/max-held-context": ["error", { max: 3 }],
    "aexlint/no-else-if": "error",
    "aexlint/no-multiline-condition": "error",
    "aexlint/prefer-domain-predicate": "error",
    "aexlint/no-positional-separator": "error",
  };
  const jsPlugins = [fileURLToPath(new URL("./baseline-plugin.js", import.meta.url))];
  if (values.typed) {
    Object.assign(rules, {
      "aexlint/prefer-truthy-presence-check": "error",
      "aexlint/max-interpretation-spread": ["error", { max: 4 }],
      "aexlint/max-projection-spread": ["error", { max: 2 }],
      "aexlint/no-forgeable-validated-result": "error",
      "aexlint/no-caller-enforced-invariant": "error",
      "aexlint/no-repeated-value-group": "error",
      "aexlint/no-repeated-value-policy": "error",
      "aexlint/no-procedural-value-dispatch": "error",
      "aexlint/no-external-variant-behavior": "error",
      "aexlint/no-repeated-selection": "error",
      "aexlint/no-repeated-conversion": "error",
      "aexlint/no-repeated-presence-check": "error",
      "aexlint/no-fact-outside-owner": "error",
      "aexlint/no-overbroad-type-predicate": "error",
      "aexlint/no-embedded-translation": "error",
      "aexlint/no-lookup-fallback": "error",
      "aexlint/no-widened-union": "error",
      "aexlint/no-split-result": "error",
      "aexlint/no-detached-assertion": "error",
      "aexlint/no-default-outside-owner": ["error", { max: 1 }],
      "aexlint/no-detached-key": "error",
      "aexlint/no-lost-write": "error",
      "aexlint/no-deferred-entry": "error",
      "aexlint/no-inline-scan": "error",
      "aexlint/no-derivation-outside-owner": ["error", { max: 2 }],
      "aexlint/no-homeless-function": "error",
      "aexlint/no-private-step": "error",
    });
  }
  applyRuleLevels(rules, configured);
  const directory = mkdtempSync(join(tmpdir(), "aexlint-cli-"));
  try {
    const config = join(directory, ".oxlintrc.json");
    writeFileSync(config, JSON.stringify({ categories: { correctness: "off" }, jsPlugins, rules }));
    const oxlint = fileURLToPath(
      new URL("./bin/oxlint", import.meta.resolve("oxlint/package.json")),
    );
    const args = [oxlint, "--config", config, "--disable-nested-config"];
    const format = record ? "json" : values.format;
    if (format) args.push("--format", format);
    const patterns = [...readIgnorePatterns(), ...(values["ignore-pattern"] ?? [])];
    for (const pattern of patterns) args.push("--ignore-pattern", pattern);
    args.push("--", ...(paths.length ? paths : ["."]));
    const { AEXLINT_BASELINE: _, AEXLINT_RECORD: __, AEXLINT_FINDINGS: ___, ...env } = process.env;
    const cache = values["no-cache"] ? undefined : cacheDirectory();
    if (cache) env.AEXLINT_FINDINGS = cache;
    if (values.typed) {
      env.AEXLINT_TYPED_RUN = JSON.stringify({
        prefetch_roots: (paths.length ? paths : ["."]).map((path) => resolve(path)),
        ...(cache ? { cache_dir: cache } : {}),
      });
    }
    if (baseline) env.AEXLINT_BASELINE = resolve(baseline);
    const recorded = join(directory, "recorded");
    if (record) env.AEXLINT_RECORD = recorded;
    const result = spawnSync(process.execPath, args, oxlintOptions(env, record));
    if (result.error) throw result.error;
    if (!record) return result.status ?? 2;
    const finished = result.status === 0 || result.status === 1;
    if (!finished) {
      process.stdout.write(result.stdout);
      return result.status ?? 2;
    }
    return writeBaseline(record, result.stdout, recorded, paths);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
}

try {
  process.exitCode = check();
} catch (error) {
  console.error(`aexlint: ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 2;
}
