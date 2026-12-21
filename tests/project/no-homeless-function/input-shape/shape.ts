export interface Tile {
  readonly label: string;
}

export interface SwitchProps {
  readonly on: boolean;
}

export const Switch = ({ on }: SwitchProps): string => (on ? "on" : "off");

export interface ToggleProps {
  readonly tile: Tile;
  readonly on: boolean;
}

export function Toggle({ tile, on }: ToggleProps): string {
  return on ? tile.label : "";
}

export interface BadgeProps {
  readonly text: string;
}

export function Badge(props: BadgeProps): string {
  return props.text;
}

export function Framed(props: BadgeProps): string {
  return `[${props.text}]`;
}
