import { createCipheriv, createDecipheriv, randomBytes } from "node:crypto";

const NONCE_BYTES = 12;
const TAG_BYTES = 16;

/**
 * Cifra los tokens de jaso-rc en reposo con AES-256-GCM.
 *
 * jaso-rc guarda de sus tokens solo el SHA-256, porque nunca necesita el original. Nosotros
 * sí: hay que presentarlo en cada petición. Cifrar es lo más fuerte que se puede hacer con
 * esa restricción, y compra algo concreto — que una copia de la base de datos, por sí sola,
 * no entregue el control de los equipos.
 *
 * El `aad` ata el criptograma a la fila que lo guarda: mover el token del servidor A a la
 * fila del servidor B produce un fallo de autenticación, no un descifrado silencioso.
 */
export function seal(key: Buffer, plaintext: string, aad: string): Buffer {
  const nonce = randomBytes(NONCE_BYTES);
  const cipher = createCipheriv("aes-256-gcm", key, nonce);
  cipher.setAAD(Buffer.from(aad, "utf8"));

  const ciphertext = Buffer.concat([cipher.update(plaintext, "utf8"), cipher.final()]);
  return Buffer.concat([nonce, ciphertext, cipher.getAuthTag()]);
}

export function open(key: Buffer, sealed: Buffer, aad: string): string {
  if (sealed.length < NONCE_BYTES + TAG_BYTES) {
    throw new Error("criptograma truncado");
  }

  const nonce = sealed.subarray(0, NONCE_BYTES);
  const tag = sealed.subarray(sealed.length - TAG_BYTES);
  const ciphertext = sealed.subarray(NONCE_BYTES, sealed.length - TAG_BYTES);

  const decipher = createDecipheriv("aes-256-gcm", key, nonce);
  decipher.setAAD(Buffer.from(aad, "utf8"));
  decipher.setAuthTag(tag);

  return Buffer.concat([decipher.update(ciphertext), decipher.final()]).toString("utf8");
}
