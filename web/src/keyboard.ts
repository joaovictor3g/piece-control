import type { Conn } from "./conn";
import { haptic } from "./settings";

const MOD_ORDER = ["ctrl", "alt", "shift", "win"];

/** Server key name for a character typed while a modifier is on. */
function keyName(ch: string): string | null {
  if (/^[a-z0-9]$/i.test(ch)) return ch.toLowerCase();
  return ({ "\n": "enter", " ": "space", "+": "plus", "=": "plus", "-": "minus", "\t": "tab" } as Record<string, string>)[ch] ?? null;
}

/**
 * Docked keyboard: live typing (only the text diff is sent, so autocorrect works)
 * and sticky modifiers: tap Ctrl, then T = Ctrl+T.
 */
export function setupKeyboard(input: HTMLTextAreaElement, conn: Conn) {
  const mods = new Set<string>();
  let last = "";

  const modList = () => MOD_ORDER.filter((m) => mods.has(m));
  const paintMods = () =>
    document.querySelectorAll<HTMLElement>("[data-mod]").forEach((b) => b.classList.toggle("is-on", mods.has(b.dataset.mod!)));
  const clearMods = () => {
    if (!mods.size) return;
    mods.clear();
    paintMods();
  };

  document.querySelectorAll<HTMLElement>("[data-mod]").forEach((b) =>
    b.addEventListener("click", () => {
      const m = b.dataset.mod!;
      mods.has(m) ? mods.delete(m) : mods.add(m);
      paintMods();
      haptic();
    }),
  );

  input.addEventListener("input", () => {
    const value = input.value;
    let i = 0;
    while (i < last.length && i < value.length && last[i] === value[i]) i++;
    const removed = [...last.slice(i)].length;
    const added = value.slice(i);

    if (mods.size) {
      // With a modifier on, each key becomes a shortcut and doesn't stay in the field
      const m = modList();
      if (removed && !added) conn.send({ t: "combo", k: [...m, "backspace"] });
      for (const ch of added) {
        const k = keyName(ch);
        if (k) conn.send({ t: "combo", k: [...m, k] });
        else conn.send({ t: "text", s: ch });
      }
      input.value = last;
      clearMods();
      return;
    }

    if (removed) conn.send({ t: "key", k: "backspace", n: removed });
    if (added) conn.send({ t: "text", s: added });
    last = value;
    if (added.includes("\n")) {
      input.value = "";
      last = "";
    }
  });

  return {
    /** Applies the active modifiers to a key on the docked keyboard. */
    withMods(key: string): Record<string, unknown> {
      return mods.size ? { t: "combo", k: [...modList(), key] } : { t: "key", k: key };
    },
    clearMods,
    reset() {
      input.value = "";
      last = "";
      clearMods();
    },
  };
}
