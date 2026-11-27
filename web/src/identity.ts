import nacl from "tweetnacl";
import { loadString, saveString } from "./storage";

/**
 * The phone's identity: an Ed25519 key pair made at pairing. The PC only ever sees the public key;
 * on each connection the phone signs the PC's random challenge, so nothing reusable is sent.
 */
export type Identity = { id: string; secretKey: string };

const STORAGE_KEY = "cr.identity";
const AUTH_DOMAIN = "controle-remoto/ws-auth/v1:"; // must match the server

const toB64 = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes));
const fromB64 = (b64: string) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));

export function loadIdentity(): Identity | null {
  try {
    const raw = loadString(STORAGE_KEY);
    const id = raw ? (JSON.parse(raw) as Identity) : null;
    return id?.id && id.secretKey ? id : null;
  } catch {
    return null;
  }
}

export function saveIdentity(identity: Identity | null) {
  saveString(STORAGE_KEY, identity ? JSON.stringify(identity) : null);
}

/** Older versions stored a reusable token; it no longer works, so drop it. Returns true if one existed. */
export function dropLegacyToken(): boolean {
  const had = loadString("cr.device") != null;
  if (had) saveString("cr.device", null);
  return had;
}

export function newKeyPair() {
  const kp = nacl.sign.keyPair(); // randomness from crypto.getRandomValues (works on plain HTTP)
  return { publicKey: toB64(kp.publicKey), secretKey: toB64(kp.secretKey) };
}

export function signChallenge(identity: Identity, nonce: string): string {
  const message = new TextEncoder().encode(AUTH_DOMAIN + nonce);
  return toB64(nacl.sign.detached(message, fromB64(identity.secretKey)));
}
