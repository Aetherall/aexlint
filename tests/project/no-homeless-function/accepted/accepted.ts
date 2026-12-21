import type { Counter, Coupon, Printer } from "./types.js";
import type { Unknown } from "./missing.js";

export function padded(text: string, width: number): string {
  return text.padStart(width);
}

export function mount(printer: Printer, counter: Counter): void {
  printer.print(String(counter.increment()));
}

export function sized(entries: Map<string, number>): number {
  return entries.size;
}

export function loose(value: any): string {
  return value.code;
}

export function vague(value: unknown): string {
  return String(value);
}

export function never(value: never): string {
  return value;
}

export function lost(value: Unknown): string {
  return value.code;
}

export function shaped(value: { readonly code: string }): string {
  return value.code;
}

export function wrapping(coupons: Coupon[]): string[] {
  return coupons.map(function inner() {
    return "";
  });
}

export function shout(word: string, times: number): string {
  return word.repeat(times);
}
