package crypto

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
)

// Portado 1:1 de `apps/server/src/crypto/secretbox.test.ts` (7 casos), más uno de
// compatibilidad cruzada con el servidor TypeScript.

// vectorNode es un criptograma producido por node:crypto (el mismo AES-256-GCM que usa
// el servidor en TypeScript) con clave fija 32×0x07, nonce fijo 12×0x03 y aad
// "servidor-1", sobre el texto "token-secreto".
const vectorNode = "0303030303030303030303035191c86634052d2719322628849d9abe31e37c81eab9c9779e523fefb1"

func claveDePrueba(t *testing.T) []byte {
	t.Helper()
	clave := make([]byte, 32)
	if _, err := rand.Read(clave); err != nil {
		t.Fatalf("no se pudo generar la clave: %v", err)
	}
	return clave
}

func TestSecretboxVaYVuelve(t *testing.T) {
	clave := claveDePrueba(t)

	sellado, err := Seal(clave, "token-secreto", "servidor-1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	claro, err := Open(clave, sellado, "servidor-1")
	if err != nil {
		t.Fatalf("Open falló: %v", err)
	}
	if claro != "token-secreto" {
		t.Errorf("claro = %q, se esperaba «token-secreto»", claro)
	}
}

func TestSecretboxNoDejaElTextoClaroALaVista(t *testing.T) {
	clave := claveDePrueba(t)

	sellado, err := Seal(clave, "token-secreto", "s1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	if bytes.Contains(sellado, []byte("token-secreto")) {
		t.Error("el texto claro aparece dentro del criptograma")
	}
}

func TestSecretboxUsaUnNonceDistintoCadaVez(t *testing.T) {
	clave := claveDePrueba(t)

	primero, err := Seal(clave, "mismo", "s1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	segundo, err := Seal(clave, "mismo", "s1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	if bytes.Equal(primero, segundo) {
		t.Error("dos cifrados del mismo texto no pueden coincidir (nonce repetido)")
	}
}

func TestSecretboxRechazaElTokenMovidoAOtraFila(t *testing.T) {
	// Sin el aad, copiar el criptograma del servidor 1 sobre la fila del servidor 2
	// descifraría sin protestar, y el panel del aula hablaría con el equipo equivocado.
	clave := claveDePrueba(t)

	sellado, err := Seal(clave, "token-secreto", "servidor-1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	if _, err := Open(clave, sellado, "servidor-2"); err == nil {
		t.Error("el criptograma de otra fila no debe abrirse")
	}
}

func TestSecretboxRechazaOtraClave(t *testing.T) {
	clave := claveDePrueba(t)

	sellado, err := Seal(clave, "token-secreto", "s1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	if _, err := Open(claveDePrueba(t), sellado, "s1"); err == nil {
		t.Error("con otra clave no debe abrirse")
	}
}

func TestSecretboxRechazaUnCriptogramaManipulado(t *testing.T) {
	clave := claveDePrueba(t)

	sellado, err := Seal(clave, "token-secreto", "s1")
	if err != nil {
		t.Fatalf("Seal falló: %v", err)
	}
	sellado[len(sellado)-1] ^= 0xff // toca la etiqueta de autenticación
	if _, err := Open(clave, sellado, "s1"); err == nil {
		t.Error("un criptograma manipulado no debe abrirse")
	}
}

func TestSecretboxRechazaUnCriptogramaTruncado(t *testing.T) {
	clave := claveDePrueba(t)

	_, err := Open(clave, make([]byte, 8), "s1")
	if !errors.Is(err, ErrTruncado) {
		t.Errorf("err = %v, se esperaba ErrTruncado", err)
	}
}

func TestSecretboxEsIntercambiableConElServidorTypeScript(t *testing.T) {
	clave := bytes.Repeat([]byte{7}, 32)
	sellado, err := hex.DecodeString(vectorNode)
	if err != nil {
		t.Fatalf("vector inválido: %v", err)
	}

	claro, err := Open(clave, sellado, "servidor-1")
	if err != nil {
		t.Fatalf("Go no descifra un criptograma del servidor TypeScript: %v", err)
	}
	if claro != "token-secreto" {
		t.Errorf("claro = %q, se esperaba «token-secreto»", claro)
	}

	// Y el aad del original sigue atando el criptograma a su fila.
	if _, err := Open(clave, sellado, "servidor-2"); err == nil {
		t.Error("con otro aad no debe abrirse")
	}
}
