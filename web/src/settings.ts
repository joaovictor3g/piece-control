import { load, save } from "./storage";

export const settings = load("cr.settings", {
  sens: 1.4,
  scroll: 1,
  invert: false,
  haptics: true,
});

export function saveSettings() {
  save("cr.settings", settings);
}

export function haptic(ms = 10) {
  if (settings.haptics && "vibrate" in navigator) navigator.vibrate(ms);
}
