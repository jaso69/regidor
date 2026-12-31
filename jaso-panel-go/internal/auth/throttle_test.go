package auth

import (
	"testing"
	"time"
)

// Portado 1:1 de `apps/server/src/auth/throttle.test.ts` (7 casos).

func TestLockoutRegalaLosDosPrimerosFallos(t *testing.T) {
	if got := LockoutFor(1); got != 0 {
		t.Errorf("LockoutFor(1) = %v, se esperaba 0", got)
	}
	if got := LockoutFor(2); got != 0 {
		t.Errorf("LockoutFor(2) = %v, se esperaba 0", got)
	}
}

func TestLockoutEscalaDesdeElTercero(t *testing.T) {
	casos := map[int]time.Duration{3: time.Second, 4: 2 * time.Second, 5: 4 * time.Second}
	for fallos, quiero := range casos {
		if got := LockoutFor(fallos); got != quiero {
			t.Errorf("LockoutFor(%d) = %v, se esperaba %v", fallos, got, quiero)
		}
	}
}

func TestLockoutNoDesbordaConUnAtacanteInsistente(t *testing.T) {
	// Con un desplazamiento de bits esto valdría 0 (o negativo) alrededor del fallo
	// 34, dejando sin freno a quien más insiste. El techo debe cortar siempre.
	for _, fallos := range []int{34, 40, 66, 1000} {
		if got := LockoutFor(fallos); got != 5*time.Minute {
			t.Errorf("LockoutFor(%d) = %v, se esperaba 5m", fallos, got)
		}
	}
}

func TestThrottleInsistirDuranteElBloqueoTambienPenaliza(t *testing.T) {
	th := NewLoginThrottle()
	now := time.UnixMilli(1_000_000)

	th.Fail("10.0.0.1", now)
	th.Fail("10.0.0.1", now)
	if got := th.Fail("10.0.0.1", now); got != time.Second {
		t.Fatalf("tercer fallo = %v, se esperaba 1s", got)
	}
	// Cuarto intento, aún bloqueado: la espera sube a 2 s en vez de quedarse en 1 s.
	if got := th.Fail("10.0.0.1", now); got != 2*time.Second {
		t.Errorf("cuarto fallo = %v, se esperaba 2s", got)
	}
	if got := th.Fail("10.0.0.1", now); got != 4*time.Second {
		t.Errorf("quinto fallo = %v, se esperaba 4s", got)
	}
}

func TestThrottleNoCastigaAOtrasIPs(t *testing.T) {
	th := NewLoginThrottle()
	now := time.UnixMilli(1_000_000)
	for i := 0; i < 5; i++ {
		th.Fail("10.0.0.1", now)
	}

	if got := th.RetryAfter("10.0.0.1", now); got <= 0 {
		t.Errorf("la IP castigada debería tener espera, tiene %v", got)
	}
	if got := th.RetryAfter("10.0.0.2", now); got != 0 {
		t.Errorf("otra IP no debería estar castigada, tiene %v", got)
	}
}

func TestThrottleUnAciertoLimpiaElHistorial(t *testing.T) {
	th := NewLoginThrottle()
	now := time.UnixMilli(1_000_000)
	for i := 0; i < 5; i++ {
		th.Fail("10.0.0.1", now)
	}

	th.Succeed("10.0.0.1")
	if got := th.RetryAfter("10.0.0.1", now); got != 0 {
		t.Errorf("tras acertar no debería haber espera, hay %v", got)
	}
	if got := th.Fail("10.0.0.1", now); got != 0 {
		t.Errorf("tras acertar vuelve a tener fallos gratis, pero dio %v", got)
	}
}

func TestThrottleElBloqueoExpiraConElTiempo(t *testing.T) {
	th := NewLoginThrottle()
	now := time.UnixMilli(1_000_000)
	for i := 0; i < 3; i++ {
		th.Fail("10.0.0.1", now)
	}

	if got := th.RetryAfter("10.0.0.1", now.Add(500*time.Millisecond)); got != 500*time.Millisecond {
		t.Errorf("a los 500 ms quedan 500 ms, dio %v", got)
	}
	if got := th.RetryAfter("10.0.0.1", now.Add(time.Second)); got != 0 {
		t.Errorf("al segundo ya no hay espera, dio %v", got)
	}
}
