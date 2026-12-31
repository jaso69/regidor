// Package crypto guarda el cifrado en reposo de los tokens de jaso-rc.
//
// Espejo de `apps/server/src/crypto/secretbox.ts`: AES-256-GCM con el MISMO formato
// de criptograma —nonce (12) || cifrado || etiqueta (16)— para que un criptograma
// producido por una implementación se abra con la otra.
//
// jaso-rc guarda de sus tokens solo el SHA-256, porque nunca necesita el original.
// Nosotros sí: hay que presentarlo en cada petición. Cifrar es lo más fuerte que se
// puede hacer con esa restricción, y compra algo concreto: que una copia de la base
// de datos, por sí sola, no entregue el control de los equipos.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

const (
	// NonceBytes es el tamaño del nonce de GCM.
	NonceBytes = 12
	// TagBytes es el tamaño de la etiqueta de autenticación de GCM.
	TagBytes = 16
)

// ErrTruncado se devuelve con un criptograma demasiado corto para ser válido.
var ErrTruncado = errors.New("criptograma truncado")

// Seal cifra `plaintext` y ata el resultado al `aad`.
//
// El `aad` ata el criptograma a la fila que lo guarda: mover el token del servidor A
// a la fila del servidor B produce un fallo de autenticación, no un descifrado
// silencioso (que haría que el panel del aula hablara con el equipo equivocado).
func Seal(key []byte, plaintext, aad string) ([]byte, error) {
	gcm, err := nuevoGCM(key)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, NonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("no se pudo generar el nonce: %w", err)
	}

	// gcm.Seal devuelve cifrado || etiqueta; anteponer el nonce deja el mismo
	// formato que el original.
	criptograma := gcm.Seal(nil, nonce, []byte(plaintext), []byte(aad))
	sellado := make([]byte, 0, NonceBytes+len(criptograma))
	sellado = append(sellado, nonce...)
	sellado = append(sellado, criptograma...)
	return sellado, nil
}

// Open descifra un criptograma producido por Seal (o por el servidor TypeScript).
//
// No se distingue «clave distinta» de «aad distinto» de «criptograma manipulado» a
// propósito: los tres son el mismo fallo de autenticación, y detallar cuál fue solo
// ayudaría a quien está probando.
func Open(key, sellado []byte, aad string) (string, error) {
	if len(sellado) < NonceBytes+TagBytes {
		return "", ErrTruncado
	}
	gcm, err := nuevoGCM(key)
	if err != nil {
		return "", err
	}

	nonce := sellado[:NonceBytes]
	criptograma := sellado[NonceBytes:]
	claro, err := gcm.Open(nil, nonce, criptograma, []byte(aad))
	if err != nil {
		return "", fmt.Errorf("no se pudo descifrar: %w", err)
	}
	return string(claro), nil
}

func nuevoGCM(key []byte) (cipher.AEAD, error) {
	bloque, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("clave de cifrado inválida: %w", err)
	}
	return cipher.NewGCM(bloque)
}
