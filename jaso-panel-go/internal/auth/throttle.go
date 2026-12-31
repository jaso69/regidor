package auth

import (
	"sync"
	"time"
)

// Freno a la fuerza bruta del login, por IP. Copia el criterio de jaso-rc: los dos
// primeros fallos son gratis (un humano se equivoca) y a partir del tercero la espera
// crece 1 s, 2 s, 4 s… con techo de 5 minutos.
const (
	freeAttempts = 2
	baseLockout  = time.Second
	maxLockout   = 5 * time.Minute
	// Una IP que se porta bien deja de ocupar memoria.
	forgetAfter = time.Hour
	// El barrido solo se intenta cuando la tabla ya es grande: no se paga en cada login.
	sweepThreshold = 1000
	// 1s<<20 son ~12 días: a partir de ahí el techo ya ha cortado antes.
	maxShifts = 20
)

// LockoutFor es la espera que corresponde tras `failures` fallos consecutivos.
//
// El techo se aplica con saturación y NO desplazando bits: con `1s << (n-3)` el valor
// desbordaría alrededor del fallo 34 y dejaría sin freno precisamente al atacante más
// insistente (es el bug que documenta el original en TypeScript). Aquí, 1000 fallos
// devuelven igualmente el techo de 5 minutos.
func LockoutFor(failures int) time.Duration {
	if failures <= freeAttempts {
		return 0
	}
	shifts := failures - freeAttempts - 1
	if shifts >= maxShifts {
		return maxLockout
	}
	lockout := baseLockout << shifts
	if lockout > maxLockout {
		return maxLockout
	}
	return lockout
}

type entry struct {
	failures    int
	lockedUntil time.Time
	lastSeen    time.Time
}

// LoginThrottle lleva el historial por IP. Es seguro para uso concurrente (el
// servidor Go atiende peticiones en paralelo; el original en Node era monohilo).
type LoginThrottle struct {
	mu      sync.Mutex
	entries map[string]entry
}

// NewLoginThrottle crea el freno vacío.
func NewLoginThrottle() *LoginThrottle {
	return &LoginThrottle{entries: make(map[string]entry)}
}

// RetryAfter dice cuánto falta para poder reintentar. 0 = adelante.
func (t *LoginThrottle) RetryAfter(ip string, now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	e, ok := t.entries[ip]
	if !ok {
		return 0
	}
	return restante(e.lockedUntil, now)
}

// Fail anota un fallo y devuelve la espera resultante.
//
// Se llama TAMBIÉN cuando la petición se rechaza por estar bloqueada: si solo
// contaran los intentos que llegan a comparar la contraseña, a un atacante le
// bastaría con espaciarlos justo por encima del bloqueo mínimo para martillear a
// ~1 intento/s sin escalar nunca.
func (t *LoginThrottle) Fail(ip string, now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.sweep(now)
	e := t.entries[ip] // el cero value sirve como entrada nueva
	e.failures++
	e.lastSeen = now
	e.lockedUntil = now.Add(LockoutFor(e.failures))
	t.entries[ip] = e

	return restante(e.lockedUntil, now)
}

// Succeed limpia el historial de esa IP.
func (t *LoginThrottle) Succeed(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, ip)
}

// sweep olvida las IPs que llevan una hora sin aparecer, y solo cuando la tabla ya
// es grande.
func (t *LoginThrottle) sweep(now time.Time) {
	if len(t.entries) < sweepThreshold {
		return
	}
	for ip, e := range t.entries {
		if now.Sub(e.lastSeen) > forgetAfter {
			delete(t.entries, ip)
		}
	}
}

func restante(until, now time.Time) time.Duration {
	if d := until.Sub(now); d > 0 {
		return d
	}
	return 0
}
