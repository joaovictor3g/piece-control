import "./style.css";
import "./pair.css";

type Device = { id: string; name: string; created: string; lastSeen: string; online: boolean };
type PairURL = { ip: string; url: string; kind: "tailscale-https" | "tailscale" | "lan" };
type Failure = { at: string; from: string; reason: string };
type HttpsStatus = { dnsName: string; cert: boolean; error?: string };
type PairInfo = {
  host: string;
  version: string;
  port: number;
  urls: PairURL[];
  passwordSet: boolean;
  devices: Device[];
  passwordOutdated: boolean;
  minPasswordLen: number;
  tailscale: { detected: boolean; only: boolean; https: HttpsStatus };
  failures: Failure[];
};
type Status = { clients: number; pairings: number; devices: Device[]; failures: Failure[] };

const $ = <T extends HTMLElement = HTMLElement>(sel: string, root: ParentNode = document) => root.querySelector<T>(sel)!;

// App icon drawn in the middle of the QR (the QR uses high error correction to tolerate it)
const LOGO = `<defs><linearGradient id="lg" x1="0" y1="0" x2="64" y2="64" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#8b7dff"/><stop offset="1" stop-color="#5b4be0"/></linearGradient></defs><rect width="64" height="64" rx="16" fill="url(#lg)"/><path d="M25 19.5v25a2 2 0 0 0 3 1.7l20-12.5a2 2 0 0 0 0-3.4l-20-12.5a2 2 0 0 0-3 1.7z" fill="#fff"/>`;

/** Draws the QR as SVG: rounded dots, styled finder "eyes" and the logo in the middle. */
function qrSVG(rows: string[]): string {
  const n = rows.length;
  const finder = (x: number, y: number) => (x < 7 && y < 7) || (x >= n - 7 && y < 7) || (x < 7 && y >= n - 7);
  let logo = Math.round(n * 0.24);
  if ((n - logo) % 2) logo++;
  const lo = (n - logo) / 2;
  const inLogo = (x: number, y: number) => x >= lo - 1 && x < lo + logo + 1 && y >= lo - 1 && y < lo + logo + 1;

  let dots = "";
  for (let y = 0; y < n; y++) {
    for (let x = 0; x < n; x++) {
      if (rows[y][x] === "1" && !finder(x, y) && !inLogo(x, y)) {
        dots += `<rect x="${x + 0.08}" y="${y + 0.08}" width="0.84" height="0.84" rx="0.32"/>`;
      }
    }
  }
  const eye = (x: number, y: number) =>
    `<rect x="${x + 0.5}" y="${y + 0.5}" width="6" height="6" rx="1.9" fill="none" stroke="#15131f" stroke-width="1"/>` +
    `<rect x="${x + 2}" y="${y + 2}" width="3" height="3" rx="0.95" fill="url(#eye)"/>`;

  return `<svg viewBox="0 0 ${n} ${n}" class="size-full" role="img" aria-label="QR code para conectar o celular">
    <defs><linearGradient id="eye" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#8f81ff"/><stop offset="1" stop-color="#5b4be0"/></linearGradient></defs>
    <g fill="#15131f">${dots}</g>
    ${eye(0, 0)}${eye(n - 7, 0)}${eye(0, n - 7)}
    <g transform="translate(${lo} ${lo}) scale(${logo / 64})">${LOGO}</g>
  </svg>`;
}

// ---------- Admin key ----------
// The tray opens this page with a one-time ticket (?t=...). We trade it for this launch's session key,
// keep the key only in this tab (sessionStorage) and remove the ticket from the address bar, so browser
// history only ever holds dead tickets. Without the key, the API refuses to answer.
const ADMIN_STORAGE = "cr.admin";
let adminKey = "";
try {
  adminKey = sessionStorage.getItem(ADMIN_STORAGE) || "";
} catch {}

async function redeemTicket() {
  const ticket = new URLSearchParams(location.search).get("t");
  if (!ticket) return;
  history.replaceState(null, "", location.pathname + location.hash);
  const res = await fetch("/api/admin/session", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ticket }),
  });
  if (!res.ok) return;
  adminKey = (await res.json()).key ?? "";
  try {
    sessionStorage.setItem(ADMIN_STORAGE, adminKey);
  } catch {}
}

class AdminError extends Error {}

async function api<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    cache: "no-store",
    ...init,
    headers: { "Content-Type": "application/json", "X-Admin-Key": adminKey, ...init?.headers },
  });
  const data = await res.json().catch(() => ({}));
  if (res.status === 401 && data.error === "admin") throw new AdminError("admin");
  if (!res.ok) throw new Error(data.error ?? `erro ${res.status}`);
  return data as T;
}

function relTime(iso: string) {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (s < 60) return "agora há pouco";
  if (s < 3600) return `há ${Math.round(s / 60)} min`;
  if (s < 86400) return `há ${Math.round(s / 3600)} h`;
  const d = Math.round(s / 86400);
  return d === 1 ? "ontem" : `há ${d} dias`;
}

// ---------- Views ----------
let passwordSet = false;

function showView(name: string) {
  if (name === "password") name = "security"; // old link
  if (!passwordSet) name = "setup";
  if (!["connect", "devices", "security", "setup"].includes(name)) name = "connect";
  document.querySelectorAll<HTMLElement>("[data-view]").forEach((v) => v.classList.toggle("active", v.dataset.view === name));
  document.querySelectorAll<HTMLElement>("[data-nav]").forEach((a) => a.classList.toggle("is-on", a.dataset.nav === name));
  $("#nav").classList.toggle("hidden", !passwordSet);
  $("#nav").classList.toggle("flex", passwordSet);
}
window.addEventListener("hashchange", () => showView(location.hash.slice(1)));

// ---------- Password forms ----------
function bindPasswordForm(form: HTMLFormElement, onDone: () => void) {
  const error = $(".form-error", form);
  const ok = form.querySelector<HTMLElement>(".form-ok");
  const button = $<HTMLButtonElement>("button", form);
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const fd = new FormData(form);
    const password = String(fd.get("password"));
    error.classList.add("hidden");
    ok?.classList.add("hidden");
    const fail = (msg: string) => {
      error.textContent = msg;
      error.classList.remove("hidden");
    };
    if ([...password].length < 10) return fail("A senha precisa ter pelo menos 10 caracteres.");
    if (password !== String(fd.get("confirm"))) return fail("As senhas não são iguais.");
    button.disabled = true;
    try {
      await api("/api/password", {
        method: "POST",
        body: JSON.stringify({ current: String(fd.get("current") ?? ""), password, logoutAll: fd.get("logoutAll") === "on" }),
      });
      form.reset();
      if (ok) {
        ok.textContent = "Senha alterada.";
        ok.classList.remove("hidden");
      }
      onDone();
    } catch (err) {
      fail((err as Error).message);
    } finally {
      button.disabled = false;
    }
  });
}

// ---------- Tailscale ----------
function renderTailscale(info: PairInfo) {
  const { detected, only } = info.tailscale;
  $("#ts-off").classList.toggle("hidden", detected);
  $("#ts-off").classList.toggle("flex", !detected);
  $("#ts-on").classList.toggle("hidden", !detected);
  $("#ts-on").classList.toggle("flex", detected);
  $("#ts-hint").classList.toggle("hidden", detected);
  $("#ts-recheck").onclick = () => location.reload();
  renderHttps(info.tailscale.https, detected);
  const toggle = $<HTMLInputElement>("#ts-only");
  toggle.checked = only;
  toggle.onchange = async () => {
    const error = $("#ts-error");
    error.classList.add("hidden");
    if (toggle.checked && !confirm("Aceitar só pelo Tailscale? Os celulares pareados pelo Wi-Fi serão removidos e precisarão ser pareados de novo pelo QR code do Tailscale.")) {
      toggle.checked = false;
      return;
    }
    try {
      await api("/api/settings", { method: "POST", body: JSON.stringify({ tailscaleOnly: toggle.checked }) });
      location.reload(); // the QR choices change with the mode
    } catch (err) {
      toggle.checked = !toggle.checked;
      error.textContent = (err as Error).message;
      error.classList.remove("hidden");
    }
  };
}

function renderHttps(h: HttpsStatus, detected: boolean) {
  const card = document.querySelector<HTMLElement>("#https-card");
  if (!card) return;
  card.classList.toggle("hidden", !detected);
  card.classList.toggle("flex", detected);
  const on = document.querySelector<HTMLElement>("#https-on");
  const off = document.querySelector<HTMLElement>("#https-off");
  on?.classList.toggle("hidden", !h.cert);
  off?.classList.toggle("hidden", h.cert);
  const name = document.querySelector<HTMLElement>("#https-name");
  if (name) name.textContent = h.dnsName;
  const err = document.querySelector<HTMLElement>("#https-error");
  if (err) err.textContent = h.error ?? "";
  const recheck = document.querySelector<HTMLButtonElement>("#https-recheck");
  if (recheck)
    recheck.onclick = async () => {
      recheck.disabled = true;
      recheck.textContent = "Verificando…";
      try {
        await api("/api/tailscale/refresh", { method: "POST", body: "{}" });
      } finally {
        location.reload();
      }
    };
}

// ---------- Phones ----------
function renderDevices(devices: Device[]) {
  $("#dev-count").textContent = String(devices.length);
  $("#device-empty").classList.toggle("hidden", devices.length > 0);
  $("#device-empty").classList.toggle("flex", devices.length === 0);
  $("#remove-all").classList.toggle("hidden", devices.length < 2);
  const list = $("#device-list");
  list.replaceChildren(
    ...[...devices]
      .sort((a, b) => b.lastSeen.localeCompare(a.lastSeen))
      .map((d) => {
        const li = document.createElement("li");
        li.className = "card flex items-center gap-5 px-6 py-5";
        li.innerHTML = `
          <div class="grid size-12 shrink-0 place-items-center rounded-2xl bg-white/8 text-[#b0a6ff]">
            <svg viewBox="0 0 24 24" class="size-6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><rect x="6" y="2" width="12" height="20" rx="3"/><path d="M11 18h2"/></svg>
          </div>
          <div class="min-w-0 flex-1">
            <p class="name truncate text-lg font-bold"></p>
            <p class="text-sm text-white/50">${
              d.online
                ? '<span class="font-semibold text-[#3ddc97]">● Conectado agora</span>'
                : `Visto ${relTime(d.lastSeen)}`
            } · pareado em ${new Date(d.created).toLocaleDateString("pt-BR")}</p>
          </div>
          <button class="btn-ghost shrink-0 text-[#ff8a96]">Remover</button>`;
        $(".name", li).textContent = d.name; // the name comes from the phone: plain text, never HTML
        $("button", li).addEventListener("click", async () => {
          if (!confirm(`Remover "${d.name}"? Ele vai precisar da senha para conectar de novo.`)) return;
          await api(`/api/devices/${encodeURIComponent(d.id)}`, { method: "DELETE" });
          refreshStatus();
        });
        return li;
      }),
  );
}

$("#remove-all").addEventListener("click", async () => {
  if (!confirm("Remover todos os celulares? Eles vão precisar da senha para conectar de novo.")) return;
  const st = await api<Status>("/api/pair/status");
  for (const d of st.devices) await api(`/api/devices/${encodeURIComponent(d.id)}`, { method: "DELETE" });
  refreshStatus();
});

// ---------- Failed attempts (someone guessing?) ----------
function renderFailures(list: Failure[]) {
  const box = document.querySelector<HTMLElement>("#failures");
  if (!box) return;
  box.classList.toggle("hidden", list.length === 0);
  box.classList.toggle("flex", list.length > 0);
  const title = document.querySelector<HTMLElement>("#failures-title");
  if (title) title.textContent = `${list.length} tentativa${list.length > 1 ? "s" : ""} de pareamento recusada${list.length > 1 ? "s" : ""} nas últimas 24 h`;
  const ul = document.querySelector<HTMLElement>("#failures-list");
  ul?.replaceChildren(
    ...list.slice(0, 8).map((f) => {
      const li = document.createElement("li");
      const when = new Date(f.at).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
      li.textContent = `${when} · ${f.reason === "senha" ? "senha errada" : "código inválido"} · ${f.from}`;
      return li;
    }),
  );
}

// ---------- Pairing code + QR ----------
let currentCode = "";
let showQR: (i: number) => Promise<void> = async () => {};
let selectedURL = 0;

async function refreshCode() {
  const c = await api<{ code: string; display: string }>("/api/pair/code");
  if (c.code === currentCode) return;
  currentCode = c.code;
  const el = document.querySelector<HTMLElement>("#pair-code-display");
  if (el) el.textContent = c.display;
  await showQR(selectedURL);
}

// ---------- Live status (celebrates when a new phone pairs) ----------
let baseline: number | null = null;
async function refreshStatus() {
  try {
    const st = await api<Status>("/api/pair/status");
    renderDevices(st.devices);
    renderFailures(st.failures);
    await refreshCode(); // a used/expiring code is replaced: the QR follows
    $("#waiting-text").textContent =
      st.clients > 0 ? `${st.clients} celular${st.clients > 1 ? "es" : ""} conectado${st.clients > 1 ? "s" : ""}` : "Aguardando o celular…";
    if (baseline == null) baseline = st.pairings;
    if (st.pairings > baseline) {
      baseline = st.pairings;
      const newest = [...st.devices].sort((a, b) => b.created.localeCompare(a.created))[0];
      $("#success-text").textContent = newest ? `"${newest.name}" já pode controlar este PC.` : "";
      document.body.classList.add("paired");
      setTimeout(() => document.body.classList.remove("paired"), 6000);
    }
  } catch {}
}
$("#success-close").addEventListener("click", () => document.body.classList.remove("paired"));

// ---------- Startup ----------
async function main() {
  await redeemTicket();
  let info: PairInfo;
  try {
    info = await api<PairInfo>("/api/pair");
  } catch (err) {
    if (err instanceof AdminError) {
      document.querySelector("main")?.remove();
      $("#no-admin").classList.replace("hidden", "flex");
    } else {
      document.body.innerHTML = '<p class="grid min-h-dvh place-items-center text-xl font-semibold text-[#ff8a96]">Abra esta página no próprio PC.</p>';
    }
    return;
  }
  $("#host").textContent = info.host;
  $("#version").textContent = info.version;
  passwordSet = info.passwordSet;
  if (info.passwordOutdated) $("#weak-banner").classList.replace("hidden", "flex");
  renderDevices(info.devices);

  bindPasswordForm($<HTMLFormElement>("#setup-form"), () => {
    passwordSet = true;
    location.hash = "connect";
    showView("connect");
  });
  bindPasswordForm($<HTMLFormElement>("#password-form"), () => refreshStatus());
  showView(location.hash.slice(1));

  renderTailscale(info);

  if (info.urls.length === 0) {
    $("#qr").innerHTML = '<p class="p-6 text-center text-base font-semibold text-[#e0394b]">Nenhuma rede encontrada.<br>O PC está no Wi-Fi ou no cabo?</p>';
  } else {
    const show = async (i: number) => {
      const u = info.urls[i];
      selectedURL = i;
      if (!currentCode) return;
      const qr = await api<{ rows: string[] }>(`/api/pair/qr?i=${i}&c=${encodeURIComponent(currentCode)}`);
      $("#qr").innerHTML = qrSVG(qr.rows);
      $("#url").textContent = u.url;
      const ts = u.kind !== "lan";
      $("#step1").innerHTML = ts
        ? 'Tailscale <b class="text-white">ligado no celular</b> (mesma conta)'
        : 'Celular no <b class="text-white">mesmo Wi-Fi</b> deste PC';
      const badge = $("#conn-badge");
      badge.classList.replace("hidden", "flex");
      badge.className = `flex items-center gap-2 rounded-full px-4 py-1.5 text-sm font-bold ${
        ts ? "bg-[#3ddc97]/15 text-[#7ff0bf]" : "bg-white/8 text-white/60"
      }`;
      badge.textContent =
        u.kind === "tailscale-https"
          ? "🔒 HTTPS + Tailscale · o mais seguro"
          : ts
            ? "🔒 Conexão criptografada (Tailscale)"
            : "Wi-Fi de casa · sem criptografia";
      document.querySelectorAll<HTMLElement>("[data-ip]").forEach((b) => b.classList.toggle("is-on", Number(b.dataset.ip) === i));
    };
    // Let the user pick which address goes in the QR: Tailscale (encrypted) or each Wi-Fi/cable network
    if (info.urls.length > 1) {
      const list = $("#ips");
      list.classList.replace("hidden", "flex");
      info.urls.forEach((u, i) => {
        const b = document.createElement("button");
        b.dataset.ip = String(i);
        b.className = "ip-chip";
        b.textContent =
          u.kind === "tailscale-https" ? `🔒 HTTPS · ${u.ip.split(".")[0]}` : u.kind === "tailscale" ? `🔒 Tailscale · ${u.ip}` : `Wi-Fi · ${u.ip}`;
        b.addEventListener("click", () => show(i));
        list.append(b);
      });
    }
    showQR = show;
    await refreshCode();
  }
  renderFailures(info.failures);

  refreshStatus();
  setInterval(refreshStatus, 1500);
}

main();
