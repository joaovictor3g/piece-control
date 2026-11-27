import nacl from "tweetnacl";
import { loadString, saveString } from "./storage";

/**
 * The phone's identity: a key pair made at pairing. The PC only ever sees the public key; on each
 * connection the phone signs the PC's random challenge, so nothing reusable is sent.
 *
 * - HTTPS (Tailscale with certificates): WebCrypto ECDSA P-256 with a NON-EXTRACTABLE private key kept in
 *   IndexedDB. Scripts can ask the browser to sign, but can't read or copy the key.
 * - Plain HTTP: WebCrypto isn't available there, so an Ed25519 key (tweetnacl) is kept in localStorage.
 */
export type Identity = { id: string; keyType: "ed25519" | "p256"; secretKey?: string };

const STORAGE_KEY = "cr.identity";
const AUTH_DOMAIN = "controle-remoto/ws-auth/v1:"; // must match the server

const toB64 = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes));
const fromB64 = (b64: string) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));

const secureCrypto = () => window.isSecureContext && !!globalThis.crypto?.subtle && "indexedDB" in window;

// ---------- IndexedDB (stores the non-extractable CryptoKey) ----------

function idb<T>(mode: IDBTransactionMode, fn: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open("piece-control", 1);
    open.onupgradeneeded = () => open.result.createObjectStore("keys");
    open.onerror = () => reject(open.error);
    open.onsuccess = () => {
      const tx = open.result.transaction("keys", mode);
      const req = fn(tx.objectStore("keys"));
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
      tx.oncomplete = () => open.result.close();
    };
  });
}

// ---------- Public API ----------

export function loadIdentity(): Identity | null {
  try {
    const raw = loadString(STORAGE_KEY);
    const id = raw ? (JSON.parse(raw) as Partial<Identity>) : null;
    if (!id?.id) return null;
    const keyType = id.keyType ?? "ed25519"; // identities from v1.0.4 have no keyType
    if (keyType === "ed25519" && !id.secretKey) return null;
    return { id: id.id, keyType, secretKey: id.secretKey };
  } catch {
    return null;
  }
}

export function forgetIdentity() {
  saveString(STORAGE_KEY, null);
  if (secureCrypto()) idb("readwrite", (s) => s.delete("device")).catch(() => {});
}

/** Older versions stored a reusable token; it no longer works, so drop it. Returns true if one existed. */
export function dropLegacyToken(): boolean {
  const had = loadString("cr.device") != null;
  if (had) saveString("cr.device", null);
  return had;
}

/** Makes a new key pair. Call commit(id) after the PC accepts the pairing to keep it. */
export async function createKeys(): Promise<{
  keyType: Identity["keyType"];
  publicKey: string;
  commit: (id: string) => Promise<void>;
}> {
  if (secureCrypto()) {
    const pair = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, ["sign", "verify"]);
    const publicKey = toB64(new Uint8Array(await crypto.subtle.exportKey("raw", pair.publicKey)));
    return {
      keyType: "p256",
      publicKey,
      commit: async (id) => {
        await idb("readwrite", (s) => s.put(pair.privateKey, "device"));
        saveString(STORAGE_KEY, JSON.stringify({ id, keyType: "p256" }));
      },
    };
  }
  const kp = nacl.sign.keyPair(); // randomness from crypto.getRandomValues (works on plain HTTP)
  return {
    keyType: "ed25519",
    publicKey: toB64(kp.publicKey),
    commit: async (id) => saveString(STORAGE_KEY, JSON.stringify({ id, keyType: "ed25519", secretKey: toB64(kp.secretKey) })),
  };
}

export async function signChallenge(identity: Identity, nonce: string): Promise<string> {
  const message = new TextEncoder().encode(AUTH_DOMAIN + nonce);
  if (identity.keyType === "p256") {
    const key = await idb<CryptoKey | undefined>("readonly", (s) => s.get("device"));
    if (!key) throw new Error("chave do celular não encontrada");
    const sig = await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, key, message);
    return toB64(new Uint8Array(sig));
  }
  return toB64(nacl.sign.detached(message, fromB64(identity.secretKey!)));
}
