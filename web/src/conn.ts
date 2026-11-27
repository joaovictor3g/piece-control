export type Status = "connecting" | "online" | "offline" | "auth";

import { signChallenge, type Identity } from "./identity";

export type ServerMsg =
  | { t: "challenge"; nonce: string }
  | { t: "hello"; host: string; encrypted?: boolean; apps: AppInfo[]; timer: TimerState }
  | { t: "timer"; timer: TimerState }
  | { t: "error"; code: string; msg: string }
  | { t: "pong" };

export type AppInfo = { name: string; target?: string; icon?: string };

export type TimerState = { action: string; remainingMs: number; totalMs: number } | null;

/** WebSocket with automatic reconnection and challenge-signature login. */
export class Conn {
  status: Status = "connecting";
  onStatus: (s: Status) => void = () => {};
  onMessage: (m: ServerMsg) => void = () => {};

  private ws: WebSocket | null = null;
  private retry = 0;
  private retryTimer = 0;
  private pingTimer = 0;

  constructor(private identity: Identity) {
    document.addEventListener("visibilitychange", () => {
      // Phone came back from the lock screen: reconnect right away instead of waiting for the backoff
      if (document.visibilityState === "visible" && this.status !== "online" && this.status !== "auth") {
        this.connect();
      }
    });
  }

  connect() {
    clearTimeout(this.retryTimer);
    this.ws?.close();
    this.setStatus("connecting");
    const proto = location.protocol === "https:" ? "wss" : "ws";
    const ws = new WebSocket(`${proto}://${location.host}/ws`);
    this.ws = ws;

    ws.onmessage = (ev) => {
      const msg = JSON.parse(ev.data) as ServerMsg;
      if (msg.t === "challenge") {
        // Prove we're the paired phone by signing the PC's one-time challenge
        signChallenge(this.identity, msg.nonce)
          .then((sig) => ws.send(JSON.stringify({ t: "auth", id: this.identity.id, sig })))
          .catch(() => {
            this.setStatus("auth"); // key missing (e.g. browser data cleared): pair again
            ws.close();
          });
        return;
      }
      if (msg.t === "hello") {
        this.retry = 0;
        this.setStatus("online");
        clearInterval(this.pingTimer);
        this.pingTimer = window.setInterval(() => this.send({ t: "ping" }), 15000);
      }
      if (msg.t === "error" && msg.code === "auth") this.setStatus("auth");
      this.onMessage(msg);
    };
    ws.onclose = () => {
      if (this.ws !== ws) return;
      clearInterval(this.pingTimer);
      if (this.status === "auth") return;
      this.setStatus("offline");
      const delay = Math.min(500 * 2 ** this.retry++, 5000);
      this.retryTimer = window.setTimeout(() => this.connect(), delay);
    };
  }

  send(msg: Record<string, unknown>) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
  }

  private setStatus(s: Status) {
    this.status = s;
    this.onStatus(s);
  }
}
