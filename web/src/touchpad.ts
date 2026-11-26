import type { Conn } from "./conn";
import { haptic, settings } from "./settings";

const TAP_MAX_TRAVEL = 10; // px
const TAP_MAX_MS = 280;
const LONG_PRESS_MS = 450;

/**
 * Touchpad: 1 dedo move, toque clica, 2 dedos rolam, toque com 2 dedos = botão direito,
 * 3 dedos = botão do meio, segurar parado = arrastar (botão esquerdo pressionado).
 */
export function setupTouchpad(pad: HTMLElement, conn: Conn) {
  const pointers = new Map<number, { x: number; y: number }>();
  let maxPointers = 0;
  let downAt = 0;
  let travel = 0;
  let dragging = false;
  let longTimer = 0;
  let moveX = 0, moveY = 0, scrollX = 0, scrollY = 0;
  let frame = 0;

  const flush = () => {
    frame = 0;
    const mx = Math.trunc(moveX), my = Math.trunc(moveY);
    if (mx || my) {
      conn.send({ t: "move", x: mx, y: my });
      moveX -= mx;
      moveY -= my;
    }
    const sx = Math.trunc(scrollX), sy = Math.trunc(scrollY);
    if (sx || sy) {
      conn.send({ t: "scroll", x: sx, y: sy });
      scrollX -= sx;
      scrollY -= sy;
    }
  };
  const schedule = () => {
    if (!frame) frame = requestAnimationFrame(flush);
  };

  const stopDrag = () => {
    if (!dragging) return;
    dragging = false;
    pad.classList.remove("dragging");
    conn.send({ t: "btn", b: "left", d: false });
  };

  pad.addEventListener("pointerdown", (e) => {
    pad.setPointerCapture(e.pointerId);
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    document.getElementById("pad-hint")?.remove();

    if (pointers.size === 1) {
      downAt = performance.now();
      travel = 0;
      maxPointers = 1;
      longTimer = window.setTimeout(() => {
        if (pointers.size === 1 && travel < TAP_MAX_TRAVEL) {
          dragging = true;
          pad.classList.add("dragging");
          conn.send({ t: "btn", b: "left", d: true });
          haptic(30);
        }
      }, LONG_PRESS_MS);
    } else {
      maxPointers = Math.max(maxPointers, pointers.size);
      clearTimeout(longTimer);
    }
  });

  pad.addEventListener("pointermove", (e) => {
    const p = pointers.get(e.pointerId);
    if (!p) return;
    const dx = e.clientX - p.x;
    const dy = e.clientY - p.y;
    p.x = e.clientX;
    p.y = e.clientY;
    travel += Math.abs(dx) + Math.abs(dy);
    if (travel > TAP_MAX_TRAVEL) clearTimeout(longTimer);

    if (pointers.size === 1) {
      // Aceleração: movimentos rápidos andam mais, lentos ficam precisos
      const speed = Math.hypot(dx, dy);
      const gain = settings.sens * Math.min(1 + speed * 0.09, 3.2);
      moveX += dx * gain;
      moveY += dy * gain;
    } else if (pointers.size === 2) {
      // Cada dedo contribui com metade; rolagem "natural" como no celular
      const k = settings.scroll * 2.2 * (settings.invert ? -1 : 1);
      scrollY += dy * k;
      scrollX -= dx * k;
    }
    schedule();
  });

  const end = (e: PointerEvent) => {
    if (!pointers.delete(e.pointerId)) return;
    if (pointers.size > 0) return;
    clearTimeout(longTimer);
    if (dragging) {
      stopDrag();
    } else if (travel < TAP_MAX_TRAVEL && performance.now() - downAt < TAP_MAX_MS) {
      const b = maxPointers >= 3 ? "middle" : maxPointers === 2 ? "right" : "left";
      conn.send({ t: "click", b });
      haptic(8);
    }
    maxPointers = 0;
  };
  pad.addEventListener("pointerup", end);
  pad.addEventListener("pointercancel", end);

  // Faixa de rolagem na borda direita: rolar com um dedo só
  const strip = pad.querySelector<HTMLElement>("#scroll-strip");
  if (strip) {
    let stripY: number | null = null;
    strip.addEventListener("pointerdown", (e) => {
      e.stopPropagation();
      strip.setPointerCapture(e.pointerId);
      stripY = e.clientY;
      strip.classList.add("active");
      document.getElementById("pad-hint")?.remove();
    });
    strip.addEventListener("pointermove", (e) => {
      if (stripY == null) return;
      e.stopPropagation();
      const dy = e.clientY - stripY;
      stripY = e.clientY;
      scrollY += dy * settings.scroll * 3 * (settings.invert ? -1 : 1);
      schedule();
    });
    const stop = (e: PointerEvent) => {
      e.stopPropagation();
      stripY = null;
      strip.classList.remove("active");
    };
    strip.addEventListener("pointerup", stop);
    strip.addEventListener("pointercancel", stop);
  }
}
