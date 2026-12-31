package layouts

import (
	"encoding/json"
	"testing"

	"jaso-panel/internal/layout"
	"jaso-panel/internal/store"
)

func baseDePrueba(t *testing.T) (*Repo, *store.Store) {
	t.Helper()
	almacen, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos: %v", err)
	}
	t.Cleanup(func() { _ = almacen.Close() })
	return NewRepo(almacen), almacen
}

func documentoValido() layout.Layout {
	return layout.Layout{
		SchemaVersion: layout.SchemaVersion,
		Name:          "Aula 3",
		Pages: []layout.Page{{
			ID: "p1", Title: "Principal",
			Widgets: []layout.Widget{{
				ID: "encender", Kind: layout.KindButton, W: 1, H: 1, Label: "Encender",
				Ref:     &layout.Ref{ServerID: "s1", DeviceID: "proyector"},
				Command: "power_on",
			}},
		}},
	}
}

func TestLayoutRepoIdaYVuelta(t *testing.T) {
	repo, _ := baseDePrueba(t)

	vista, err := repo.Create(documentoValido(), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if vista.Name != "Aula 3" || vista.CreatedAt != 1000 || vista.UpdatedAt != 1000 {
		t.Errorf("vista = %+v", vista)
	}

	documento, existe, err := repo.Doc(vista.ID)
	if err != nil || !existe {
		t.Fatalf("Doc falló: %v (existe: %v)", err, existe)
	}
	if documento.SchemaVersion != layout.SchemaVersion || documento.Name != "Aula 3" {
		t.Errorf("documento = %+v", documento)
	}
	if len(layout.CommandRefsOf(documento)) != 1 {
		t.Errorf("el documento guardado perdió el enlace: %+v", documento)
	}

	lista, err := repo.List()
	if err != nil || len(lista) != 1 {
		t.Fatalf("List devolvió %d layouts (%v)", len(lista), err)
	}
}

func TestLayoutRepoRechazaUnDocumentoInvalido(t *testing.T) {
	repo, _ := baseDePrueba(t)

	roto := documentoValido()
	roto.Pages[0].Widgets[0].Command = "" // un botón sin comando no vale

	if _, err := repo.Create(roto, 1000); err == nil {
		t.Fatal("Create debería rechazar un documento inválido")
	}

	bueno, err := repo.Create(documentoValido(), 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if _, _, err := repo.Update(bueno.ID, roto, 2000); err == nil {
		t.Error("Update debería rechazar un documento inválido")
	}
}

func TestLayoutRepoSubeUnV1AlLeer(t *testing.T) {
	repo, almacen := baseDePrueba(t)

	// Un layout que se guardó con la versión anterior (una tablet ya colgada en la pared).
	v1 := `{"schemaVersion":1,"name":"Viejo","pages":[{"id":"p","title":"P","columns":6,"widgets":[]}]}`
	if _, err := almacen.DB().Exec(
		`INSERT INTO layouts (id, name, doc, created_at, updated_at) VALUES ('l1', 'Viejo', ?, 1, 1)`, v1,
	); err != nil {
		t.Fatalf("no se pudo sembrar el v1: %v", err)
	}

	vista, existe, err := repo.Get("l1")
	if err != nil || !existe {
		t.Fatalf("Get falló: %v", err)
	}
	var documento map[string]any
	if err := json.Unmarshal(vista.Layout, &documento); err != nil {
		t.Fatalf("el documento no es JSON: %v", err)
	}
	if version, _ := documento["schemaVersion"].(float64); int(version) != layout.SchemaVersion {
		t.Errorf("schemaVersion = %v, se esperaba %d al leer", documento["schemaVersion"], layout.SchemaVersion)
	}
}

func TestLayoutRepoUpdate(t *testing.T) {
	repo, _ := baseDePrueba(t)
	vista, _ := repo.Create(documentoValido(), 1000)

	renombrado := documentoValido()
	renombrado.Name = "Aula 4"
	actualizado, existe, err := repo.Update(vista.ID, renombrado, 2000)
	if err != nil || !existe {
		t.Fatalf("Update falló: %v", err)
	}
	if actualizado.Name != "Aula 4" || actualizado.UpdatedAt != 2000 {
		t.Errorf("vista = %+v", actualizado)
	}
	if actualizado.CreatedAt != 1000 {
		t.Errorf("createdAt no debería cambiar: %d", actualizado.CreatedAt)
	}

	if _, existe, err := repo.Update("no-existe", renombrado, 3000); err != nil || existe {
		t.Errorf("actualizar un layout que no existe debería devolver false: %v", err)
	}
}

func TestBorrarUnLayoutUsadoPorUnPanelFalla(t *testing.T) {
	repo, almacen := baseDePrueba(t)
	vista, _ := repo.Create(documentoValido(), 1000)

	if _, err := almacen.DB().Exec(
		`INSERT INTO panels (id, name, layout_id, created_at) VALUES ('p1', 'Tablet', ?, 1)`, vista.ID,
	); err != nil {
		t.Fatalf("no se pudo crear el panel: %v", err)
	}

	// RESTRICT y no CASCADE: borrar el layout de una tablet colgada en la pared la dejaría
	// inservible sin que nadie se entere hasta la mañana siguiente.
	if _, err := repo.Delete(vista.ID); err == nil {
		t.Error("no debería poder borrarse un layout en uso")
	}

	if _, err := almacen.DB().Exec(`DELETE FROM panels WHERE id = 'p1'`); err != nil {
		t.Fatalf("no se pudo borrar el panel: %v", err)
	}
	if borrado, err := repo.Delete(vista.ID); err != nil || !borrado {
		t.Errorf("sin paneles que lo usen debería borrarse: %v", err)
	}
}
