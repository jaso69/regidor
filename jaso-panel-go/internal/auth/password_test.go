package auth

import (
	"strings"
	"testing"
)

// Portado 1:1 de `apps/server/src/auth/password.test.ts` (3 casos), más uno de
// compatibilidad cruzada con el servidor TypeScript.

func TestPasswordAceptaLaCorrectaYRechazaLaIncorrecta(t *testing.T) {
	stored, err := HashPassword("contraseña-larga-123")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}

	if !VerifyPassword("contraseña-larga-123", stored) {
		t.Error("debería aceptar la contraseña correcta")
	}
	if VerifyPassword("contraseña-larga-124", stored) {
		t.Error("debería rechazar la contraseña incorrecta")
	}
}

func TestPasswordUsaUnaSalDistintaCadaVez(t *testing.T) {
	primero, err := HashPassword("misma")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}
	segundo, err := HashPassword("misma")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}

	if primero == segundo {
		t.Error("dos hashes de la misma contraseña no pueden coincidir (sal repetida)")
	}
}

func TestPasswordRechazaUnHashConFormatoAjeno(t *testing.T) {
	for _, stored := range []string{"", "bcrypt$x", "scrypt$a$b$c$d$e", "scrypt$32768$8$1$$"} {
		if VerifyPassword("lo-que-sea", stored) {
			t.Errorf("un hash con formato ajeno (%q) no debe validar", stored)
		}
	}
}

func TestPasswordEsIntercambiableConElServidorTypeScript(t *testing.T) {
	// Vector generado con node:crypto (el mismo scrypt que usa el servidor en
	// TypeScript) sobre la contraseña "prueba-cruzada-ts" y sal fija. Si esto pasa,
	// una contraseña puesta con una implementación se valida con la otra.
	const vector = "scrypt$32768$8$1$MDEyMzQ1Njc4OWFiY2RlZg$bDnKjNJi-rTufbrMSadFdYN8YZtqeUAROZdFuCWFoEM"

	if !VerifyPassword("prueba-cruzada-ts", vector) {
		t.Fatal("Go no valida un hash generado por el servidor TypeScript")
	}
	if VerifyPassword("otra-cosa", vector) {
		t.Error("ese vector no debe validar con otra contraseña")
	}

	// Y a la inversa: el hash que produce Go tiene la forma que el TS sabe leer.
	propio, err := HashPassword("ida-y-vuelta")
	if err != nil {
		t.Fatalf("HashPassword falló: %v", err)
	}
	partes := strings.Split(propio, "$")
	if len(partes) != 6 {
		t.Fatalf("el hash debería tener 6 campos, tiene %d: %q", len(partes), propio)
	}
	if partes[0] != "scrypt" || partes[1] != "32768" || partes[2] != "8" || partes[3] != "1" {
		t.Errorf("cabecera del hash inesperada: %q", strings.Join(partes[:4], "$"))
	}
	if strings.Contains(propio, "=") {
		t.Error("base64url del original no lleva relleno ('='), y este sí")
	}
	if !VerifyPassword("ida-y-vuelta", propio) {
		t.Error("el hash propio debería validar consigo mismo")
	}
}
