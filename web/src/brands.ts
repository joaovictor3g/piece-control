import {
  siApplemusic, siAppletv, siCrunchyroll, siDeezer, siDiscord, siFirefoxbrowser, siGooglechrome, siHbomax,
  siInstagram, siJellyfin, siKick, siKodi, siMax, siMubi, siNetflix, siParamountplus, siPlex, siReddit,
  siSpotify, siSteam, siStremio, siTiktok, siTwitch, siVlcmediaplayer, siWhatsapp, siX, siYoutube,
  siYoutubemusic,
} from "simple-icons";

/** Como desenhar o "ícone de app" de um atalho. */
export type Tile =
  | { kind: "svg"; path: string; bg: string; fg: string }
  | { kind: "text"; text: string; bg: string; fg: string }
  | { kind: "lucide"; icon: string; bg: string; fg: string };

type Entry = { id: string; match: RegExp; tile: Tile };

const svg = (path: string, bg: string, fg = "#fff"): Tile => ({ kind: "svg", path, bg, fg });
const text = (t: string, bg: string, fg = "#fff"): Tile => ({ kind: "text", text: t, bg, fg });

// Ordem importa: o primeiro que casar ganha (YouTube Music antes de YouTube).
const ENTRIES: Entry[] = [
  { id: "youtubemusic", match: /music\.youtube\.com/, tile: svg(siYoutubemusic.path, "#ff0000") },
  { id: "youtube", match: /youtube\.com|youtu\.be/, tile: svg(siYoutube.path, "#ff0000") },
  { id: "netflix", match: /netflix\.com/, tile: svg(siNetflix.path, "#000000", "#e50914") },
  { id: "twitch", match: /twitch\.tv/, tile: svg(siTwitch.path, "#9146ff") },
  { id: "spotify", match: /^spotify:|spotify\.com/, tile: svg(siSpotify.path, "#121212", "#1ed760") },
  { id: "max", match: /(^|\.)max\.com/, tile: svg(siMax.path, "#002be7") },
  { id: "hbomax", match: /hbomax\.com/, tile: svg(siHbomax.path, "#5822b4") },
  { id: "crunchyroll", match: /crunchyroll\.com/, tile: svg(siCrunchyroll.path, "#ff5e00") },
  { id: "paramountplus", match: /paramountplus\.com/, tile: svg(siParamountplus.path, "#0064ff") },
  { id: "appletv", match: /tv\.apple\.com/, tile: svg(siAppletv.path, "#000000") },
  { id: "applemusic", match: /music\.apple\.com/, tile: svg(siApplemusic.path, "#fa243c") },
  { id: "deezer", match: /deezer\.com/, tile: svg(siDeezer.path, "#a238ff") },
  { id: "mubi", match: /mubi\.com/, tile: svg(siMubi.path, "#000000") },
  { id: "plex", match: /plex\.tv|^plex:/, tile: svg(siPlex.path, "#1f1f1f", "#ebaf00") },
  { id: "jellyfin", match: /jellyfin/, tile: svg(siJellyfin.path, "#101322", "#00a4dc") },
  { id: "stremio", match: /stremio/, tile: svg(siStremio.path, "#685cee") },
  { id: "kodi", match: /kodi/i, tile: svg(siKodi.path, "#17b2e7") },
  { id: "vlc", match: /vlc/i, tile: svg(siVlcmediaplayer.path, "#ff8800") },
  { id: "kick", match: /kick\.com/, tile: svg(siKick.path, "#000000", "#53fc19") },
  { id: "tiktok", match: /tiktok\.com/, tile: svg(siTiktok.path, "#000000") },
  { id: "instagram", match: /instagram\.com/, tile: svg(siInstagram.path, "#ff0069") },
  { id: "x", match: /(^|\/\/|\.)(x|twitter)\.com/, tile: svg(siX.path, "#000000") },
  { id: "reddit", match: /reddit\.com/, tile: svg(siReddit.path, "#ff4500") },
  { id: "whatsapp", match: /whatsapp\.com|^whatsapp:/, tile: svg(siWhatsapp.path, "#25d366") },
  { id: "discord", match: /discord(app)?\.com|^discord:/, tile: svg(siDiscord.path, "#5865f2") },
  { id: "steam", match: /^steam:|steampowered\.com|steam\.exe/i, tile: svg(siSteam.path, "#171a21") },
  { id: "chrome", match: /chrome\.exe/i, tile: svg(siGooglechrome.path, "#ffffff", "#4285f4") },
  { id: "firefox", match: /firefox\.exe/i, tile: svg(siFirefoxbrowser.path, "#20123a", "#ff7139") },
  // Marcas que não estão no simple-icons: cor da marca + nome
  { id: "primevideo", match: /primevideo\.com|amazon\.[^/]+\/.*video/, tile: text("prime", "#00a8e1") },
  { id: "disneyplus", match: /disneyplus\.com/, tile: text("Disney+", "#0b1f5c") },
  { id: "globoplay", match: /globoplay/, tile: text("globo", "#fb0234") },
  { id: "explorer", match: /^explorer(\.exe)?$/i, tile: { kind: "lucide", icon: "folder", bg: "#f5b83d", fg: "#3d2a00" } },
];

export function tileFor(app: { name: string; target?: string; icon?: string }): Tile {
  if (app.icon) {
    const forced = ENTRIES.find((e) => e.id === app.icon!.toLowerCase());
    if (forced) return forced.tile;
  }
  const target = (app.target ?? "").trim();
  const hit = ENTRIES.find((e) => e.match.test(target)) ?? ENTRIES.find((e) => e.match.test(app.name.toLowerCase()));
  if (hit) return hit.tile;
  if (/^https?:/i.test(target)) return { kind: "lucide", icon: "globe", bg: "#24203f", fg: "#b9b0ff" };
  return { kind: "lucide", icon: "app-window", bg: "#1f2433", fg: "#9fb3d9" };
}

/** Gera o HTML do quadradinho do app (sem dados do usuário: só caminhos/cores fixos daqui). */
export function tileHTML(tile: Tile): string {
  const style = `background:${tile.bg};color:${tile.fg}`;
  const inner =
    tile.kind === "svg"
      ? `<svg viewBox="0 0 24 24" class="size-7" fill="currentColor" aria-hidden="true"><path d="${tile.path}"/></svg>`
      : tile.kind === "text"
        ? `<span class="text-[0.8rem] font-extrabold tracking-tight">${tile.text}</span>`
        : `<i data-lucide="${tile.icon}" class="size-7"></i>`;
  return `<span class="app-tile" style="${style}">${inner}</span>`;
}
