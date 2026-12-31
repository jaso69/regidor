package panels

import (
	"strings"
	"testing"

	"jaso-panel/internal/store"
)

func baseDePrueba(t *testing.T) (*Repo, *store.Store) {
	t.Helper()
	almacen, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos: %v", err)
	}
	t.Cleanup(func() { _ = almacen.Close() })

	// Un panel siempre apunta a un layout, y la clave foránea es real (ON DELETE RESTRICT).
	if _, err := almacen.DB().Exec(
		`INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES ('l1', 'Aula 3', '{}', 1, 1)`,
	); err != nil {
		t.Fatalf("no se pudo sembrar el layout: %v", err)
	}
	return NewRepo(almacen), almacen
}

func TestUnPanelNaceSinEmparejar(t *testing.T) {
	repo, _ := baseDePrueba(t)

	vista, err := repo.Create("tablet-aula3", "l1", 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if vista.Paired {
		t.Error("un panel recién creado no puede estar emparejado")
	}
	if vista.PairedAt != nil || vista.LastSeenAt != nil {
		t.Errorf("pairedAt/lastSeenAt deberían ser nil: %+v", vista)
	}
	if vista.LayoutID != "l1" || vista.CreatedAt != 1000 {
		t.Errorf("vista = %+v", vista)
	}
}

func TestEmparejamientoDeIdaYVuelta(t *testing.T) {
	repo, almacen := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)

	codigo, err := repo.CreatePairingCode(panel.ID, 1000)
	if err != nil {
		t.Fatalf("CreatePairingCode falló: %v", err)
	}
	if len(codigo.Code) != CodeLength {
		t.Errorf("el código debería tener %d caracteres, tiene %d", CodeLength, len(codigo.Code))
	}
	// Sin caracteres que se confunden al teclear en una tablet mirando un papel.
	for _, prohibido := range []string{"0", "O", "1", "I", "L"} {
		if strings.Contains(codigo.Code, prohibido) {
			t.Errorf("el código %q no debería llevar %q", codigo.Code, prohibido)
		}
	}
	if codigo.ExpiresAt != 1000+CodeTTL.Milliseconds() {
		t.Errorf("expira en %d, se esperaba %d", codigo.ExpiresAt, 1000+CodeTTL.Milliseconds())
	}

	panelID, credencial, ok, err := repo.RedeemPairingCode(codigo.Code, 1010)
	if err != nil || !ok {
		t.Fatalf("el canje falló: %v (ok: %v)", err, ok)
	}
	if panelID != panel.ID {
		t.Errorf("panelId = %q, se esperaba %q", panelID, panel.ID)
	}
	if len(credencial) < 40 {
		t.Errorf("la credencial parece corta: %q", credencial)
	}

	// Se guarda la huella, nunca la credencial.
	var guardado string
	if err := almacen.DB().QueryRow(`SELECT credential_sha256 FROM panels WHERE id = ?`, panel.ID).
		Scan(&guardado); err != nil {
		t.Fatalf("no se pudo leer la credencial: %v", err)
	}
	if guardado == credencial {
		t.Error("la credencial se guardó en claro")
	}

	vista, ok, err := repo.Authenticate(credencial, 2000)
	if err != nil || !ok {
		t.Fatalf("Authenticate falló: %v (ok: %v)", err, ok)
	}
	if !vista.Paired || vista.ID != panel.ID {
		t.Errorf("vista = %+v", vista)
	}
	if _, ok, _ := repo.Authenticate("credencial-inventada", 2000); ok {
		t.Error("una credencial inventada no debe autenticar")
	}
}

func TestElCodigoEsDeUnSoloUso(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)
	codigo, _ := repo.CreatePairingCode(panel.ID, 1000)

	if _, _, ok, _ := repo.RedeemPairingCode(codigo.Code, 1000); !ok {
		t.Fatal("el primer canje debería funcionar")
	}
	// Dos tablets con el mismo papel no se emparejan las dos.
	if _, _, ok, _ := repo.RedeemPairingCode(codigo.Code, 1000); ok {
		t.Error("el código no debería poder canjearse dos veces")
	}
}

func TestElCodigoCaducaYSeConsume(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)
	codigo, _ := repo.CreatePairingCode(panel.ID, 1000)

	tarde := 1000 + CodeTTL.Milliseconds() + 1
	if _, _, ok, _ := repo.RedeemPairingCode(codigo.Code, tarde); ok {
		t.Error("un código caducado no debería canjearse")
	}
	// Y se consume igual: un código usado no vuelve a servir.
	if _, _, ok, _ := repo.RedeemPairingCode(codigo.Code, 1000); ok {
		t.Error("el código caducado debería haberse borrado al intentar canjearlo")
	}
}

func TestUnCodigoNuevoInvalidaElAnterior(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)

	viejo, _ := repo.CreatePairingCode(panel.ID, 1000)
	nuevo, _ := repo.CreatePairingCode(panel.ID, 1001)

	// Si el técnico pide otro porque perdió el papel, el papel perdido deja de servir.
	if _, _, ok, _ := repo.RedeemPairingCode(viejo.Code, 1001); ok {
		t.Error("el código viejo no debería servir")
	}
	if _, _, ok, _ := repo.RedeemPairingCode(nuevo.Code, 1001); !ok {
		t.Error("el código nuevo debería servir")
	}
}

func TestEmparejarDeNuevoRotaLaCredencial(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)

	primero, _ := repo.CreatePairingCode(panel.ID, 1000)
	_, credencialVieja, _, _ := repo.RedeemPairingCode(primero.Code, 1000)

	segundo, _ := repo.CreatePairingCode(panel.ID, 2000)
	_, credencialNueva, _, _ := repo.RedeemPairingCode(segundo.Code, 2000)

	// La tablet robada deja de funcionar en cuanto se vuelve a emparejar.
	if _, ok, _ := repo.Authenticate(credencialVieja, 2000); ok {
		t.Error("la credencial vieja debería haber dejado de valer")
	}
	if _, ok, _ := repo.Authenticate(credencialNueva, 2000); !ok {
		t.Error("la credencial nueva debería valer")
	}
}

func TestRevokeDejaSinCredencial(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)
	codigo, _ := repo.CreatePairingCode(panel.ID, 1000)
	_, credencial, _, _ := repo.RedeemPairingCode(codigo.Code, 1000)

	if ok, err := repo.Revoke(panel.ID); err != nil || !ok {
		t.Fatalf("Revoke falló: %v", err)
	}
	if _, ok, _ := repo.Authenticate(credencial, 2000); ok {
		t.Error("tras revocar, la tablet arrancada de la pared no debería valer")
	}

	vista, _, _ := repo.Get(panel.ID)
	if vista.Paired || vista.PairedAt != nil {
		t.Errorf("el panel debería quedar sin emparejar: %+v", vista)
	}
}

func TestElCodigoSeTecleaConPaciencia(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)
	codigo, _ := repo.CreatePairingCode(panel.ID, 1000)

	// Nadie teclea un código de 8 caracteres sin espacios ni mayúsculas perfectas.
	conPaciencia := " " + strings.ToLower(codigo.Code) + " "
	if _, _, ok, _ := repo.RedeemPairingCode(conPaciencia, 1000); !ok {
		t.Error("el código debería canjearse aunque venga con espacios y en minúsculas")
	}
}

func TestPurgaDeCodigosCaducados(t *testing.T) {
	repo, _ := baseDePrueba(t)
	panel, _ := repo.Create("tablet", "l1", 1000)
	if _, err := repo.CreatePairingCode(panel.ID, 1000); err != nil {
		t.Fatalf("CreatePairingCode falló: %v", err)
	}

	purgados, err := repo.PurgeExpiredCodes(1000 + CodeTTL.Milliseconds() + 1)
	if err != nil {
		t.Fatalf("PurgeExpiredCodes falló: %v", err)
	}
	if purgados != 1 {
		t.Errorf("se esperaba purgar 1 código, se purgaron %d", purgados)
	}
	if purgados, _ := repo.PurgeExpiredCodes(1000); purgados != 0 {
		t.Error("no debería purgarse nada todavía")
	}
}

func TestSetLayoutYDelete(t *testing.T) {
	repo, almacen := baseDePrueba(t)
	if _, err := almacen.DB().Exec(
		`INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES ('l2', 'Aula 4', '{}', 1, 1)`,
	); err != nil {
		t.Fatalf("no se pudo sembrar el segundo layout: %v", err)
	}
	panel, _ := repo.Create("tablet", "l1", 1000)

	if ok, err := repo.SetLayout(panel.ID, "l2"); err != nil || !ok {
		t.Fatalf("SetLayout falló: %v", err)
	}
	vista, _, _ := repo.Get(panel.ID)
	if vista.LayoutID != "l2" {
		t.Errorf("layoutId = %q, se esperaba l2", vista.LayoutID)
	}

	if ok, err := repo.Delete(panel.ID); err != nil || !ok {
		t.Fatalf("Delete falló: %v", err)
	}
	if _, existe, _ := repo.Get(panel.ID); existe {
		t.Error("el panel borrado sigue existiendo")
	}
	if ok, _ := repo.Delete(panel.ID); ok {
		t.Error("borrar dos veces debería devolver false")
	}

	lista, err := repo.List()
	if err != nil {
		t.Fatalf("List falló: %v", err)
	}
	if len(lista) != 0 {
		t.Errorf("la lista debería estar vacía: %+v", lista)
	}
}
