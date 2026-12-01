// Passkeys: the server sends WebAuthn options as JSON (binary fields as
// base64url); the browser API wants ArrayBuffers – and the answer back as JSON.
import { post, api } from './api'
import type { User } from './api'

const b64 = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/') + '==='.slice((s.length + 3) % 4)), (c) => c.charCodeAt(0)).buffer
const str = (b: ArrayBuffer | null) => (b ? btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '') : undefined)

// browsers allow passkeys only in a secure context and for a name, not an IP address
export const passkeysSupported = () => typeof window !== 'undefined' && !!window.PublicKeyCredential && window.isSecureContext && !/^[\d.]+$|:/.test(location.hostname)

type Opts = { publicKey: Record<string, any> } // eslint-disable-line @typescript-eslint/no-explicit-any

function credJSON(c: PublicKeyCredential) {
  const r = c.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse
  return {
    id: c.id, rawId: str(c.rawId), type: c.type, clientExtensionResults: c.getClientExtensionResults(),
    authenticatorAttachment: c.authenticatorAttachment ?? undefined,
    response: {
      clientDataJSON: str(r.clientDataJSON),
      attestationObject: r.attestationObject ? str(r.attestationObject) : undefined,
      transports: r.getTransports ? r.getTransports() : undefined,
      authenticatorData: r.authenticatorData ? str(r.authenticatorData) : undefined,
      signature: r.signature ? str(r.signature) : undefined,
      userHandle: r.userHandle ? str(r.userHandle) : undefined,
    },
  }
}

function friendly(e: unknown): Error {
  const n = (e as Error).name
  if (n === 'NotAllowedError') return new Error('Abgebrochen oder Zeit abgelaufen')
  if (n === 'InvalidStateError') return new Error('Dieses Gerät hat schon einen Passkey für dein Konto')
  if (n === 'SecurityError') return new Error('Passkeys gehen nur über HTTPS mit einem Namen, nicht über eine IP-Adresse')
  return e as Error
}

/** Creates a passkey on this device for the signed-in user. */
export async function addPasskey(name: string) {
  const o = await post<Opts>('/auth/passkeys/begin')
  const pk = o.publicKey
  pk.challenge = b64(pk.challenge)
  pk.user.id = b64(pk.user.id)
  pk.excludeCredentials = (pk.excludeCredentials ?? []).map((c: { id: string }) => ({ ...c, id: b64(c.id) }))
  let c: PublicKeyCredential
  try { c = (await navigator.credentials.create({ publicKey: pk as PublicKeyCredentialCreationOptions })) as PublicKeyCredential } catch (e) { throw friendly(e) }
  return api(`/auth/passkeys/finish?name=${encodeURIComponent(name)}`, { method: 'POST', body: credJSON(c) })
}

/** Signs in with a passkey (no username needed). */
export async function passkeyLogin(): Promise<User> {
  const { id, options } = await post<{ id: string; options: Opts }>('/auth/passkey/begin')
  const pk = options.publicKey
  pk.challenge = b64(pk.challenge)
  pk.allowCredentials = (pk.allowCredentials ?? []).map((c: { id: string }) => ({ ...c, id: b64(c.id) }))
  let c: PublicKeyCredential
  try { c = (await navigator.credentials.get({ publicKey: pk as PublicKeyCredentialRequestOptions })) as PublicKeyCredential } catch (e) { throw friendly(e) }
  return post<User>(`/auth/passkey/finish?id=${encodeURIComponent(id)}`, credJSON(c))
}
