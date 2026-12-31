package store

import (
	"testing"
)

func abrirPrueba(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatalf("Open falló: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestMigrateDejaTodasLasVersionesAplicadas(t *testing.T) {
	s := abrirPrueba(t)

	var version int
	if err := s.DB().QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("no se pudo leer user_version: %v", err)
	}
	if version != len(Migrations) {
		t.Fatalf("user_version = %d, se esperaba %d", version, len(Migrations))
	}

	// Las tablas de las cuatro migraciones deben existir.
	for _, tabla := range []string{"settings", "sessions", "servers", "layouts", "panels", "pairing_codes", "assets"} {
		var nombre string
		err := s.DB().QueryRow(
			"SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", tabla).Scan(&nombre)
		if err != nil {
			t.Errorf("falta la tabla %q tras migrar: %v", tabla, err)
		}
	}
}

func TestMigrateEsIdempotente(t *testing.T) {
	s := abrirPrueba(t)
	antes := len(Migrations)

	// Volver a migrar no debe fallar ni cambiar la versión (relanzar es la forma
	// de actualizar en el aparato).
	if err := Migrate(s.DB()); err != nil {
		t.Fatalf("la segunda migración falló: %v", err)
	}
	if err := Migrate(s.DB()); err != nil {
		t.Fatalf("la tercera migración falló: %v", err)
	}

	var version int
	if err := s.DB().QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("no se pudo leer user_version: %v", err)
	}
	if version != antes {
		t.Errorf("user_version = %d tras re-migrar, se esperaba %d", version, antes)
	}
}

func TestSettingIdaYVuelta(t *testing.T) {
	s := abrirPrueba(t)

	if _, existe, err := s.Setting(AdminPasswordHash); err != nil {
		t.Fatalf("Setting falló: %v", err)
	} else if existe {
		t.Error("un ajuste que nadie escribió no debería existir")
	}

	if err := s.SetSetting(AdminPasswordHash, "scrypt$..."); err != nil {
		t.Fatalf("SetSetting falló: %v", err)
	}
	valor, existe, err := s.Setting(AdminPasswordHash)
	if err != nil {
		t.Fatalf("Setting falló: %v", err)
	}
	if !existe || valor != "scrypt$..." {
		t.Errorf("Setting devolvió (%q, %v), se esperaba el valor escrito", valor, existe)
	}

	// Reescribir actualiza, no duplica.
	if err := s.SetSetting(AdminPasswordHash, "otro"); err != nil {
		t.Fatalf("SetSetting falló: %v", err)
	}
	var filas int
	if err := s.DB().QueryRow("SELECT COUNT(*) FROM settings").Scan(&filas); err != nil {
		t.Fatalf("consulta falló: %v", err)
	}
	if filas != 1 {
		t.Errorf("se esperaba 1 fila de ajustes, hay %d", filas)
	}
}

func TestClavesForaneasActivas(t *testing.T) {
	s := abrirPrueba(t)

	// Un panel que apunta a un layout inexistente debe rechazarse: si el PRAGMA
	// foreign_keys no estuviera activo, entraría y la tablet quedaría rota.
	_, err := s.DB().Exec(
		`INSERT INTO panels (id, name, layout_id, created_at) VALUES ('p1', 'Panel', 'no-existe', 1)`)
	if err == nil {
		t.Error("se aceptó un panel con un layout inexistente (foreign_keys desactivado)")
	}
}

func TestBorrarUnLayoutUsadoPorUnPanelSeRechaza(t *testing.T) {
	s := abrirPrueba(t)

	if _, err := s.DB().Exec(
		`INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES ('l1', 'Sala', '{}', 1, 1)`,
	); err != nil {
		t.Fatalf("no se pudo crear el layout: %v", err)
	}
	if _, err := s.DB().Exec(
		`INSERT INTO panels (id, name, layout_id, created_at) VALUES ('p1', 'Tablet', 'l1', 1)`,
	); err != nil {
		t.Fatalf("no se pudo crear el panel: %v", err)
	}

	// RESTRICT y no CASCADE: borrar el layout de una tablet colgada en la pared la
	// dejaría inservible sin que nadie se entere hasta la mañana siguiente.
	if _, err := s.DB().Exec(`DELETE FROM layouts WHERE id = 'l1'`); err == nil {
		t.Error("se permitió borrar un layout en uso por un panel")
	}
}
