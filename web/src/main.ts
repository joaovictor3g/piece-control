import "./style.css";
import {
  createIcons, AppWindow, ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronDown, ChevronLeft, ChevronRight,
  ChevronUp, ChevronsDown, ChevronsLeft, ChevronsRight, ChevronsUp, CornerDownLeft, Delete, Expand, Folder,
  Gamepad2, Globe, Keyboard, Layers, LayoutGrid, Link, Lock, Maximize, Maximize2, Minus, Monitor, MonitorOff,
  MonitorUp, Moon, MouseLeft, MouseRight, MousePointer2, Pause, Play, Plus, Power, RefreshCw, RotateCcw, Scan,
  Search, Settings2, SkipBack, SkipForward, SquareX, Undo2, VolumeX, WifiOff, X, ZoomIn, ZoomOut,
} from "lucide";
import { Conn, type AppInfo, type Status, type TimerState } from "./conn";
import { setupTouchpad } from "./touchpad";
import { setupKeyboard } from "./keyboard";
import { tileFor, tileHTML } from "./brands";
import { haptic, saveSettings, settings } from "./settings";
import { loadString, saveString } from "./storage";
import { createKeys, dropLegacyToken, forgetIdentity, loadIdentity, type Identity } from "./identity";

const icons = {
  AppWindow, ArrowDown, ArrowLeft, ArrowRight, ArrowUp, ChevronDown, ChevronLeft, ChevronRight, ChevronUp,
  ChevronsDown, ChevronsLeft, ChevronsRight, ChevronsUp, CornerDownLeft, Delete, Expand, Folder, Gamepad2, Globe,
  Keyboard, Layers, LayoutGrid, Link, Lock, Maximize, Maximize2, Minus, Monitor, MonitorOff, MonitorUp, Moon,
  MouseLeft, MouseRight, MousePointer2, Pause, Play, Plus, Power, RefreshCw, RotateCcw, Scan, Search, Settings2,
  SkipBack, SkipForward, SquareX, Undo2, VolumeX, WifiOff, X, ZoomIn, ZoomOut,
};
const paintIcons = () => createIcons({ icons });
paintIcons();

const $ = <T extends HTMLElement = HTMLElement>(sel: string) => document.querySelector<T>(sel)!;
const $$ = <T extends HTMLElement = HTMLElement>(sel: string) => [...document.querySelectorAll<T>(sel)];

// Consistent press feedback (:active is unreliable on iOS/Android)
document.addEventListener("pointerdown", (e) => {
  const el = (e.target as HTMLElement).closest<HTMLElement>("button");
  if (!el) return;
  el.classList.add("is-pressed");
  const off = () => {
    el.classList.remove("is-pressed");
    ["pointerup", "pointercancel", "pointerleave"].forEach((ev) => el.removeEventListener(ev, off));
  };
  ["pointerup", "pointercancel", "pointerleave"].forEach((ev) => el.addEventListener(ev, off));
});

let toastTimer = 0;
function toast(msg: string) {
  const el = $("#toast");
  el.textContent = msg;
  el.classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => el.classList.remove("show"), 2600);
}

// ---------- Pairing ----------
// The QR code carries a single-use pairing code in the fragment (#c=K7Q2M9XD). Keep it for this tab
// and take it out of the address bar. Old versions put a token in the query (?t=...): drop it too.
const codeFromQR = location.hash.match(/^#c=([A-Za-z0-9-]+)$/)?.[1] ?? null;
try {
  if (codeFromQR) sessionStorage.setItem("cr.code", codeFromQR);
} catch {}
if (location.search || codeFromQR) history.replaceState(null, "", location.pathname + (codeFromQR ? "" : location.hash));
let pairingCode = codeFromQR ?? "";
try {
  pairingCode = pairingCode || sessionStorage.getItem("cr.code") || "";
} catch {}
const identity = loadIdentity();
const hadLegacyToken = dropLegacyToken();

function guessDeviceName(): string {
  const ua = navigator.userAgent;
  if (/iPhone/.test(ua)) return "iPhone";
  if (/iPad/.test(ua)) return "iPad";
  const android = ua.match(/Android[^;)]*;\s*([^;)]+?)(?:\s+Build|\))/);
  if (android && !/^(K|wv)$/.test(android[1].trim())) return android[1].trim();
  if (/Android/.test(ua)) return "Android";
  return "Celular";
}

async function showPairing(message?: string) {
  $("#app").classList.add("hidden");
  $("#pairing").classList.replace("hidden", "flex");
  const nameInput = $<HTMLInputElement>("#pair-name");
  const pwInput = $<HTMLInputElement>("#pair-password");
  const codeInput = document.querySelector<HTMLInputElement>("#pair-code");
  const codeField = document.querySelector<HTMLElement>("#pair-code-field");
  // Code from the QR: no need to type it. Opened by hand: ask for the code shown on the PC.
  if (codeInput) codeInput.value = pairingCode;
  codeField?.classList.toggle("hidden", !!pairingCode);
  const errorBox = $("#pair-error");
  const submit = $<HTMLButtonElement>("#pair-submit");
  nameInput.value = loadString("cr.deviceName") ?? guessDeviceName();

  const showError = (msg: string) => {
    errorBox.textContent = msg;
    errorBox.classList.toggle("hidden", !msg);
  };
  if (message) showError(message);

  // No password on the PC yet: say so and keep checking until there is one
  const refreshInfo = async () => {
    try {
      const code = codeInput?.value.trim() || pairingCode;
      const info = await (await fetch(`/api/info?c=${encodeURIComponent(code)}`, { cache: "no-store" })).json();
      $("#pairing-host").textContent = info.host ?? "";
      if (pairingCode && !info.codeValid) {
        // the code in the QR expired or was used: ask for the one on the PC screen now
        pairingCode = "";
        codeField?.classList.remove("hidden");
      }
      $("#pair-form").classList.toggle("opacity-40", !info.passwordSet);
      submit.disabled = !info.passwordSet;
      $("#pairing-text").textContent = info.passwordSet
        ? codeField && !codeField.classList.contains("hidden")
          ? "Digite o código que aparece na tela do PC e a senha do controle."
          : "Digite a senha do controle que você criou no PC."
        : "Primeiro crie a senha do controle na tela do PC (ela abre sozinha quando o programa inicia).";
      if (!info.passwordSet) setTimeout(refreshInfo, 3000);
    } catch {
      $("#pairing-text").textContent = "Não consegui falar com o PC. Ele está ligado e no mesmo Wi-Fi?";
      setTimeout(refreshInfo, 3000);
    }
  };
  refreshInfo();

  $("#pair-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!pwInput.value) return pwInput.focus();
    submit.disabled = true;
    submit.textContent = "Conectando…";
    showError("");
    try {
      // This phone's key pair: only the public half goes to the PC
      const keys = await createKeys();
      const code = codeInput?.value.trim() || pairingCode;
      const res = await fetch("/api/devices/pair", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: nameInput.value.trim(),
          password: pwInput.value,
          publicKey: keys.publicKey,
          keyType: keys.keyType,
          code,
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok && data.id) {
        await keys.commit(data.id);
        try {
          sessionStorage.removeItem("cr.code");
        } catch {}
        saveString("cr.deviceName", nameInput.value.trim());
        haptic(40);
        location.reload();
        return;
      }
      pwInput.value = "";
      if (data.error === "senha") {
        showError(data.retryAfter ? `Senha incorreta. Muitas tentativas: espere ${fmtWait(data.retryAfter)}.` : "Senha incorreta.");
      } else if (data.error === "tentativas") {
        showError(`Muitas tentativas erradas. Espere ${fmtWait(data.retryAfter)} e tente de novo.`);
      } else if (data.error === "codigo") {
        pairingCode = "";
        if (codeInput) codeInput.value = "";
        codeField?.classList.remove("hidden");
        showError("Código inválido ou expirado. Digite o código que aparece agora na tela do PC.");
      } else if (data.error === "sem-senha") {
        showError("O PC ainda não tem senha. Crie a senha na tela do PC.");
      } else {
        showError(data.error ?? "Não deu certo. Tente de novo.");
      }
      haptic(80);
    } catch {
      showError("Não consegui falar com o PC.");
    } finally {
      submit.disabled = false;
      submit.textContent = "Conectar";
    }
  });
  if (!message) setTimeout(() => pwInput.focus(), 300);
}

function fmtWait(sec: number) {
  return sec >= 90 ? `${Math.ceil(sec / 60)} min` : `${sec} s`;
}

if (identity) start(identity);
else if (hadLegacyToken) showPairing("Atualização de segurança: digite a senha do controle mais uma vez para reconectar este celular.");
else showPairing();

function start(identity: Identity) {
  const conn = new Conn(identity);

  // ---------- Status ----------
  const statusText: Record<Status, string> = {
    connecting: "Conectando…",
    online: "Conectado",
    offline: "Sem conexão",
    auth: "Link inválido",
  };
  const statusColor: Record<Status, string> = {
    connecting: "bg-warn",
    online: "bg-ok shadow-[0_0_10px_var(--color-ok)]",
    offline: "bg-danger",
    auth: "bg-danger",
  };
  let everOnline = false;
  let encrypted = false;
  const paintStatusText = (s: Status) => {
    $("#status-text").textContent = s === "online" && encrypted ? "Conectado · criptografado" : statusText[s];
  };
  conn.onStatus = (s) => {
    paintStatusText(s);
    $("#status-dot").className = `size-2 rounded-full ${statusColor[s]}`;
    if (s === "online") everOnline = true;
    const showBanner = everOnline && (s === "offline" || s === "connecting");
    $("#offline").classList.toggle("hidden", !showBanner);
    $("#offline").classList.toggle("flex", showBanner);
    if (s === "auth") {
      forgetIdentity();
      showPairing("Este celular não está mais autorizado. Digite a senha do controle para conectar de novo.");
    }
  };

  conn.onMessage = (m) => {
    if (m.t === "hello") {
      $("#host").textContent = m.host;
      encrypted = !!m.encrypted;
      paintStatusText(conn.status);
      renderApps(m.apps);
      setTimer(m.timer);
    } else if (m.t === "timer") {
      setTimer(m.timer);
    } else if (m.t === "error" && m.code === "tailscale-only") {
      $("#offline-text").textContent = "Só pelo Tailscale: ligue o Tailscale no celular e use o QR code do Tailscale";
    } else if (m.t === "error" && m.code !== "auth") {
      toast(m.msg);
    }
  };

  // ---------- Tabs ----------
  const selectTab = (name: string) => {
    if (!$$("[data-tab-panel]").some((p) => p.dataset.tabPanel === name)) name = "remote";
    $$("[data-tab-panel]").forEach((p) => p.classList.toggle("active", p.dataset.tabPanel === name));
    $$("[data-tab]").forEach((b) => b.classList.toggle("active", b.dataset.tab === name));
    saveString("cr.tab", name);
  };
  $$("[data-tab]").forEach((b) =>
    b.addEventListener("click", () => {
      selectTab(b.dataset.tab!);
      haptic(6);
    }),
  );
  selectTab(location.hash.slice(1) || loadString("cr.tab") || "remote");

  // ---------- Touchpad ----------
  setupTouchpad($("#pad"), conn);

  // ---------- Docked keyboard ----------
  const kbd = $("#kbd");
  const kbdInput = $<HTMLTextAreaElement>("#kbd-input");
  const keyboard = setupKeyboard(kbdInput, conn);
  const setKeyboard = (open: boolean) => {
    kbd.classList.toggle("hidden", !open);
    kbd.classList.toggle("flex", open);
    $("#tabs").classList.toggle("hidden", open);
    $("#kbd-toggle").classList.toggle("is-on", open);
    if (open) kbdInput.focus();
    else {
      kbdInput.blur();
      keyboard.reset();
    }
  };
  $("#kbd-toggle").addEventListener("click", () => setKeyboard(kbd.classList.contains("hidden")));
  $("#kbd-close").addEventListener("click", () => setKeyboard(false));
  // Tapping the extra keys must not steal focus from the field (or the phone's keyboard closes)
  ["pointerdown", "mousedown"].forEach((ev) =>
    kbd.addEventListener(ev, (e) => {
      if (e.target !== kbdInput) e.preventDefault();
    }),
  );

  // ---------- Buttons ----------
  const actionFor = (el: HTMLElement): Record<string, unknown> | null => {
    if (el.dataset.key) return el.closest("#kbd") ? keyboard.withMods(el.dataset.key) : { t: "key", k: el.dataset.key };
    if (el.dataset.combo) return { t: "combo", k: el.dataset.combo.split("+") };
    if (el.dataset.power) return { t: "power", a: el.dataset.power };
    if (el.dataset.scroll) return { t: "scroll", x: 0, y: Number(el.dataset.scroll) * 240 };
    return null;
  };

  document.addEventListener("click", (e) => {
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-key],[data-combo],[data-power],[data-scroll]");
    if (!el) return;
    const inKbd = !!el.closest("#kbd");
    if (!el.hasAttribute("data-repeat") && !el.hasAttribute("data-hold")) {
      const msg = actionFor(el);
      if (msg) {
        conn.send(msg);
        haptic();
      }
    }
    if (inKbd) keyboard.clearMods();
  });

  // Hold to repeat (volume, arrows, scroll, backspace)
  $$("[data-repeat]").forEach((el) => {
    let delay = 0, interval = 0;
    const stop = () => {
      clearTimeout(delay);
      clearInterval(interval);
    };
    el.addEventListener("pointerdown", () => {
      const msg = actionFor(el)!;
      conn.send(msg);
      haptic();
      delay = window.setTimeout(() => (interval = window.setInterval(() => conn.send(msg), 90)), 380);
    });
    ["pointerup", "pointercancel", "pointerleave"].forEach((ev) => el.addEventListener(ev, stop));
  });

  // Hold to confirm (shut down, restart, sleep)
  $$("[data-hold]").forEach((el) => {
    let raf = 0;
    const cancel = () => {
      cancelAnimationFrame(raf);
      el.style.setProperty("--hold", "0");
    };
    el.addEventListener("pointerdown", () => {
      const startAt = performance.now();
      haptic(15);
      const tick = () => {
        const p = Math.min((performance.now() - startAt) / 900, 1);
        el.style.setProperty("--hold", String(p));
        if (p < 1) raf = requestAnimationFrame(tick);
        else {
          haptic(60);
          conn.send(actionFor(el)!);
          setTimeout(cancel, 300);
        }
      };
      raf = requestAnimationFrame(tick);
    });
    ["pointerup", "pointercancel", "pointerleave"].forEach((ev) => el.addEventListener(ev, cancel));
    el.addEventListener("contextmenu", (e) => e.preventDefault());
  });

  // Mouse buttons: separate press/release, so they can be held to drag
  $$("[data-mouse]").forEach((el) => {
    const b = el.dataset.mouse!;
    let down = false;
    el.addEventListener("pointerdown", () => {
      down = true;
      conn.send({ t: "btn", b, d: true });
      haptic(8);
    });
    const up = () => {
      if (!down) return;
      down = false;
      conn.send({ t: "btn", b, d: false });
    };
    ["pointerup", "pointercancel", "pointerleave"].forEach((ev) => el.addEventListener(ev, up));
  });

  // ---------- Apps & web ----------
  $("#url-form").addEventListener("submit", (e) => {
    e.preventDefault();
    const input = $<HTMLInputElement>("#url-input");
    const text = input.value.trim();
    if (!text) return;
    const hasScheme = /^https?:\/\//i.test(text);
    const looksLikeUrl = hasScheme || /^[^\s]+\.[a-z]{2,}(\/.*)?$/i.test(text);
    const url = looksLikeUrl
      ? (hasScheme ? text : `https://${text}`)
      : `https://www.google.com/search?q=${encodeURIComponent(text)}`;
    conn.send({ t: "open", s: url });
    haptic();
    toast("Abrindo no PC…");
    input.value = "";
    input.blur();
  });

  function renderApps(apps: AppInfo[]) {
    const box = $("#apps");
    box.replaceChildren(
      ...apps.map((app, i) => {
        const b = document.createElement("button");
        b.className = "flex min-w-0 flex-col items-center gap-1.5";
        b.innerHTML = tileHTML(tileFor(app));
        const label = document.createElement("span");
        label.className = "w-full truncate text-center text-[0.7rem] font-semibold text-white/80";
        label.textContent = app.name;
        b.append(label);
        b.addEventListener("click", () => {
          conn.send({ t: "app", n: i });
          haptic();
          toast(`Abrindo ${app.name}…`);
        });
        return b;
      }),
    );
    paintIcons();
  }

  // ---------- Sleep timer ----------
  let timerAction = loadString("cr.timerAction") ?? "shutdown";
  const paintTimerAction = () =>
    $$("[data-timer-action]").forEach((b) => {
      const on = b.dataset.timerAction === timerAction;
      b.classList.toggle("bg-surface-2", on);
      b.classList.toggle("text-white", on);
      b.classList.toggle("text-muted", !on);
    });
  paintTimerAction();
  $$("[data-timer-action]").forEach((b) =>
    b.addEventListener("click", () => {
      timerAction = b.dataset.timerAction!;
      saveString("cr.timerAction", timerAction);
      paintTimerAction();
    }),
  );
  $$("[data-timer]").forEach((b) =>
    b.addEventListener("click", () => {
      conn.send({ t: "timer", a: timerAction, n: Number(b.dataset.timer) });
      haptic();
    }),
  );
  $("#timer-cancel").addEventListener("click", () => conn.send({ t: "timer", a: "", n: 0 }));

  let deadline: { action: string; at: number; total: number } | null = null;
  function setTimer(t: TimerState) {
    deadline = t ? { action: t.action, at: Date.now() + t.remainingMs, total: t.totalMs } : null;
    paintTimer();
  }
  function paintTimer() {
    const box = $("#timer-status");
    box.classList.toggle("hidden", !deadline);
    box.classList.toggle("flex", !!deadline);
    if (!deadline) return;
    const left = Math.max(0, deadline.at - Date.now());
    const mins = Math.ceil(left / 60000);
    const hour = new Date(deadline.at).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
    const verb = deadline.action === "sleep" ? "Suspende" : "Desliga";
    $("#timer-text").innerHTML =
      `<div class="text-[0.95rem] font-bold">${verb} às ${hour}</div>` +
      `<div class="text-[0.75rem] font-medium text-muted">faltam ${mins} min</div>`;
    const ring = $("#timer-ring");
    const circumference = 131.95;
    ring.setAttribute("stroke-dashoffset", String(circumference * (1 - left / (deadline.total || left || 1))));
  }
  setInterval(paintTimer, 10000);

  // ---------- Settings ----------
  const dialog = $<HTMLDialogElement>("#settings");
  $("#open-settings").addEventListener("click", () => dialog.showModal());
  const bindRange = (id: "sens" | "scroll") => {
    const input = $<HTMLInputElement>(`#${id}`);
    const out = $(`#${id}-out`);
    input.value = String(settings[id]);
    out.textContent = `${settings[id].toFixed(1)}×`;
    input.addEventListener("input", () => {
      settings[id] = Number(input.value);
      out.textContent = `${settings[id].toFixed(1)}×`;
      saveSettings();
    });
  };
  bindRange("sens");
  bindRange("scroll");
  const bindCheck = (id: "invert" | "haptics") => {
    const input = $<HTMLInputElement>(`#${id}`);
    input.checked = settings[id];
    input.addEventListener("change", () => {
      settings[id] = input.checked;
      saveSettings();
    });
  };
  bindCheck("invert");
  bindCheck("haptics");
  $("#forget").addEventListener("click", () => {
    conn.send({ t: "forget" }); // also revokes this phone's key on the PC
    forgetIdentity();
    setTimeout(() => location.reload(), 400); // give the message time to leave before the page reloads
  });

  conn.connect();
}
