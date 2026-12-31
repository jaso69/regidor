package auth

import (
	"database/sql"
	"testing"
	"time"

	"jaso-panel/internal/store"
)

// Portado 1:1 de `apps/server/src/auth/sessions.test.ts` (7 casos).

func baseDePrueba(t *testing.T) *sql.DB {
	t.Helper()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos de prueba: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s.DB()
}

func TestSessionRecienCreadaEsValida(t *testing.T) {
	db := baseDePrueba(t)
	id, err := CreateSession(db, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	valida, err := IsSessionValid(db, id, time.Now())
	if err != nil {
		t.Fatalf("IsSessionValid falló: %v", err)
	}
	if !valida {
		t.Error("la sesión recién creada debería ser válida")
	}
}

func TestSessionInventadaNoVale(t *testing.T) {
	db := baseDePrueba(t)
	if _, err := CreateSession(db, time.Hour, time.Now()); err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	valida, err := IsSessionValid(db, "no-existo", time.Now())
	if err != nil {
		t.Fatalf("IsSessionValid falló: %v", err)
	}
	if valida {
		t.Error("una sesión inventada no debería valer")
	}
}

func TestSessionDaUnIdentificadorNuevoEnCadaLogin(t *testing.T) {
	db := baseDePrueba(t)
	primero, err := CreateSession(db, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}
	segundo, err := CreateSession(db, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	if primero == segundo {
		t.Error("dos logins no pueden compartir identificador (session fixation)")
	}
}

func TestSessionNoGuardaElIdentificadorEnClaro(t *testing.T) {
	db := baseDePrueba(t)
	id, err := CreateSession(db, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	var filas int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&filas); err != nil {
		t.Fatalf("consulta falló: %v", err)
	}
	if filas != 1 {
		t.Fatalf("se esperaba 1 sesión, hay %d", filas)
	}

	var guardado string
	if err := db.QueryRow("SELECT id_sha256 FROM sessions").Scan(&guardado); err != nil {
		t.Fatalf("consulta falló: %v", err)
	}
	if guardado == id {
		t.Error("el identificador se guardó en claro: quien lea la base puede suplantar la sesión")
	}
}

func TestSessionCaducaDeFormaAbsoluta(t *testing.T) {
	db := baseDePrueba(t)
	now := time.UnixMilli(1_000_000)

	id, err := CreateSession(db, time.Second, now)
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	antes, err := IsSessionValid(db, id, now.Add(999*time.Millisecond))
	if err != nil {
		t.Fatalf("IsSessionValid falló: %v", err)
	}
	if !antes {
		t.Error("a 1 ms de caducar debería seguir valiendo")
	}

	despues, err := IsSessionValid(db, id, now.Add(time.Second))
	if err != nil {
		t.Fatalf("IsSessionValid falló: %v", err)
	}
	if despues {
		t.Error("al cumplirse el plazo debería caducar, aunque se siga usando")
	}
}

func TestLogoutInvalidaEnServidor(t *testing.T) {
	db := baseDePrueba(t)
	id, err := CreateSession(db, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	if err := DestroySession(db, id); err != nil {
		t.Fatalf("DestroySession falló: %v", err)
	}

	valida, err := IsSessionValid(db, id, time.Now())
	if err != nil {
		t.Fatalf("IsSessionValid falló: %v", err)
	}
	if valida {
		t.Error("tras el logout la sesión no debería valer en el servidor")
	}
}

func TestPurgaSoloLasCaducadas(t *testing.T) {
	db := baseDePrueba(t)
	now := time.UnixMilli(1_000_000)

	if _, err := CreateSession(db, time.Second, now); err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}
	viva, err := CreateSession(db, 10*time.Second, now)
	if err != nil {
		t.Fatalf("CreateSession falló: %v", err)
	}

	purgadas, err := PurgeExpiredSessions(db, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("PurgeExpiredSessions falló: %v", err)
	}
	if purgadas != 1 {
		t.Errorf("se esperaba purgar 1 sesión, se purgaron %d", purgadas)
	}

	sigueViva, err := IsSessionValid(db, viva, now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("IsSessionValid falló: %v", err)
	}
	if !sigueViva {
		t.Error("la sesión no caducada no debía tocarse")
	}
}
