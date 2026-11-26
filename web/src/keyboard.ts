import type { Conn } from "./conn";
import { haptic } from "./settings";

const MOD_ORDER = ["ctrl", "alt", "shift", "win"];

/** Nome de tecla que o servidor entende para um caractere digitado com modificador ligado. */
function keyName(ch: string): string | null {
  if (/^[a-z0-9]$/i.test(ch)) return ch.toLowerCase();
  return ({ "\n": "enter", " ": "space", "+": "plus", "=": "plus", "-": "minus", "\t": "tab" } as Record<string, string>)[ch] ?? null;
}

/**
 * Teclado encaixado: digitação "ao vivo" (manda só a diferença do texto, então autocorretor funciona)
 * e modificadores "grudentos": toque Ctrl e depois T = Ctrl+T.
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
      // Com modificador ligado, cada tecla vira um atalho e não fica no campo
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
    /** Aplica os modificadores ligados a uma tecla do próprio teclado encaixado. */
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
