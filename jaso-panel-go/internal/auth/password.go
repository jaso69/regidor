// Package auth es la autenticación del editor: contraseña, sesiones y freno a la
// fuerza bruta. Espejo de `apps/server/src/auth/`.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/scrypt"
)

// Parámetros de scrypt: ~100 ms y ~32 MiB por intento. Probar contraseñas a mano no
// compensa y un login humano no lo nota.
const (
	scryptN       = 32768
	scryptR       = 8
	scryptP       = 1
	scryptKeyLen  = 32
	scryptSaltLen = 16
)

// HashPassword devuelve `scrypt$N$r$p$sal$hash`, con sal y hash en base64url SIN
// relleno. Es exactamente el mismo formato que el servidor TypeScript: una
// contraseña puesta con uno se valida con el otro (imprescindible mientras las dos
// implementaciones convivan durante el puerto).
func HashPassword(password string) (string, error) {
	salt := make([]byte, scryptSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("no se pudo generar la sal: %w", err)
	}
	key, err := scrypt.Key([]byte(password), salt, scryptN, scryptR, scryptP, scryptKeyLen)
	if err != nil {
		return "", fmt.Errorf("scrypt: %w", err)
	}
	return fmt.Sprintf("scrypt$%d$%d$%d$%s$%s",
		scryptN, scryptR, scryptP,
		base64.RawURLEncoding.EncodeToString(salt),
		base64.RawURLEncoding.EncodeToString(key),
	), nil
}

// VerifyPassword compara en tiempo constante. Un hash con formato ajeno devuelve
// false en vez de un error: no hay nada distinto que el llamante pueda hacer, y
// distinguir «formato inválido» de «contraseña incorrecta» solo ayuda a quien prueba.
func VerifyPassword(password, stored string) bool {
	partes := strings.Split(stored, "$")
	if len(partes) != 6 || partes[0] != "scrypt" {
		return false
	}

	n, errN := strconv.Atoi(partes[1])
	r, errR := strconv.Atoi(partes[2])
	p, errP := strconv.Atoi(partes[3])
	// Los mínimos evitan que un hash manipulado pida N=0 (o negativo) y reviente.
	if errN != nil || errR != nil || errP != nil || n < 2 || r < 1 || p < 1 {
		return false
	}

	sal, err := base64.RawURLEncoding.DecodeString(partes[4])
	if err != nil || len(sal) == 0 {
		return false
	}
	esperado, err := base64.RawURLEncoding.DecodeString(partes[5])
	if err != nil || len(esperado) == 0 {
		return false
	}

	// La longitud de la clave la manda el hash guardado, como en el original: así se
	// pueden verificar hashes de otra longitud sin tocar el código.
	real, err := scrypt.Key([]byte(password), sal, n, r, p, len(esperado))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(real, esperado) == 1
}
