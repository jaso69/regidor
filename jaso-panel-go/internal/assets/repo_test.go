package assets

import (
	"os"
	"path/filepath"
	"testing"

	"jaso-panel/internal/store"
)

// El original cubre el repositorio de forma indirecta (desde routes/assets.test.ts). Aquí van
// sus tests propios: lo que las rutas no enseñan —el fichero en disco, sus permisos y la
// recogida de huérfanos— es justo lo que puede dejar basura en el aparato.

func baseDePrueba(t *testing.T) (*Repo, string) {
	t.Helper()

	almacen, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos: %v", err)
	}
	t.Cleanup(func() { _ = almacen.Close() })

	datos := t.TempDir()
	repo, err := NewRepo(almacen, datos)
	if err != nil {
		t.Fatalf("NewRepo falló: %v", err)
	}
	return repo, datos
}

func ficherosEn(t *testing.T, dir string) []string {
	t.Helper()
	entradas, err := os.ReadDir(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatalf("no se pudo leer el directorio de assets: %v", err)
	}
	var nombres []string
	for _, entrada := range entradas {
		nombres = append(nombres, entrada.Name())
	}
	return nombres
}

func TestCreateDeduplicaYGuardaUnSoloFichero(t *testing.T) {
	repo, datos := baseDePrueba(t)

	primero, err := repo.Create("logo.png", "image/png", []byte("misma-imagen"), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	segundo, err := repo.Create("otra-copia.png", "image/png", []byte("misma-imagen"), 2000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	// El id es estable: deduplicar por contenido es lo que permite cachear «immutable».
	if primero.ID != segundo.ID {
		t.Errorf("ids distintos: %s vs %s", primero.ID, segundo.ID)
	}
	if primero.SHA256 == "" || len(primero.SHA256) != 64 {
		t.Errorf("sha256 = %q", primero.SHA256)
	}
	if segundo.Name != primero.Name {
		t.Errorf("el deduplicado debería devolver el asset original, no el nombre nuevo")
	}
	if ficheros := ficherosEn(t, datos); len(ficheros) != 1 {
		t.Errorf("debería haber 1 fichero, hay %d: %v", len(ficheros), ficheros)
	}
}

func TestCreateDejaElFicheroSoloParaSuDueño(t *testing.T) {
	repo, datos := baseDePrueba(t)

	asset, err := repo.Create("logo.png", "image/png", []byte("secreto"), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	info, err := os.Stat(filepath.Join(datos, "assets", asset.ID))
	if err != nil {
		t.Fatalf("no se escribió el fichero: %v", err)
	}
	if permisos := info.Mode().Perm(); permisos != 0o600 {
		t.Errorf("permisos = %o, se esperaban 600", permisos)
	}
}

func TestDeleteBorraLaFilaYElFichero(t *testing.T) {
	repo, datos := baseDePrueba(t)

	asset, err := repo.Create("logo.png", "image/png", []byte("imagen"), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	borrado, err := repo.Delete(asset.ID)
	if err != nil || !borrado {
		t.Fatalf("Delete falló: %v (borrado: %v)", err, borrado)
	}
	if ficheros := ficherosEn(t, datos); len(ficheros) != 0 {
		t.Errorf("el fichero debería haberse borrado: %v", ficheros)
	}
	if _, existe, _ := repo.Get(asset.ID); existe {
		t.Error("la fila debería haberse borrado")
	}
	if borrado, _ := repo.Delete(asset.ID); borrado {
		t.Error("borrar dos veces debería devolver false")
	}
}

func TestCollectGarbageRespetaGraciaYReferencias(t *testing.T) {
	repo, _ := baseDePrueba(t)

	// `ahora` está más de una gracia por delante del viejo: si no, la ventana lo protegería.
	ahora := GraceMs + 60_000

	viejo, err := repo.Create("viejo.png", "image/png", []byte("viejo"), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	enUso, err := repo.Create("en-uso.png", "image/png", []byte("en-uso"), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	reciente, err := repo.Create("reciente.png", "image/png", []byte("reciente"), ahora-1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	referenciados := map[string]bool{enUso.ID: true}

	// Con la gracia por defecto, el reciente se libra aunque nadie lo referencie; el viejo no.
	if quitados, err := repo.CollectGarbage(referenciados, GraceMs, ahora); err != nil || quitados != 1 {
		t.Fatalf("gc = %d (%v), se esperaba borrar solo el viejo", quitados, err)
	}

	// Gracia cero: ahora también cae el reciente, pero el referenciado sigue a salvo.
	if quitados, err := repo.CollectGarbage(referenciados, 0, ahora); err != nil || quitados != 1 {
		t.Fatalf("gc = %d (%v), se esperaba borrar el reciente", quitados, err)
	}

	if _, existe, _ := repo.Get(viejo.ID); existe {
		t.Error("el viejo huérfano debería haberse borrado")
	}
	if _, existe, _ := repo.Get(enUso.ID); !existe {
		t.Error("el asset referenciado no debería borrarse nunca")
	}
	if _, existe, _ := repo.Get(reciente.ID); existe {
		t.Error("con gracia cero el reciente debería haberse borrado")
	}
}

func TestReadDevuelveFalsoSiElFicheroDesaparece(t *testing.T) {
	repo, datos := baseDePrueba(t)

	asset, err := repo.Create("logo.png", "image/png", []byte("imagen"), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	// Alguien borró el fichero por detrás (o se restauró una base sin los bytes): la fila
	// sigue, pero el asset no se puede servir.
	if err := os.Remove(filepath.Join(datos, "assets", asset.ID)); err != nil {
		t.Fatalf("no se pudo borrar el fichero: %v", err)
	}
	if _, hay, err := repo.Read(asset.ID); err != nil || hay {
		t.Errorf("Read = (%v, %v), se esperaba no encontrarlo", hay, err)
	}
}
