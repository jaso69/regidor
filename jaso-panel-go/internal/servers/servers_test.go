package servers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"jaso-panel/internal/jasorc"
	"jaso-panel/internal/store"
)

// El original cubre el repositorio y el registro de forma indirecta (desde
// routes/servers.test.ts). Aquí van sus tests propios: son las piezas donde se cifra el
// token y se comparte el sondeo.

func baseDePrueba(t *testing.T) (*Repo, *store.Store) {
	t.Helper()
	almacen, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("no se pudo abrir la base de datos: %v", err)
	}
	t.Cleanup(func() { _ = almacen.Close() })

	clave := make([]byte, 32)
	for i := range clave {
		clave[i] = byte(i)
	}
	return NewRepo(almacen.DB(), clave), almacen
}

func TestRepoGuardaElSecretoCifradoYLoDevuelveEntero(t *testing.T) {
	repo, almacen := baseDePrueba(t)

	vista, err := repo.Create(CreateInput{
		Name: "planta-1", BaseURL: "http://10.0.0.5:8443", Token: "token-secretísimo",
	}, 1000)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	if vista.Capability != jasorc.CapabilityUnknown {
		t.Errorf("capability inicial = %q, se esperaba unknown", vista.Capability)
	}
	if vista.CreatedAt != 1000 || vista.UpdatedAt != 1000 {
		t.Errorf("fechas = %d/%d, se esperaban 1000", vista.CreatedAt, vista.UpdatedAt)
	}

	secrets, existe, err := repo.Secrets(vista.ID)
	if err != nil || !existe {
		t.Fatalf("Secrets falló: %v (existe: %v)", err, existe)
	}
	if secrets.Token != "token-secretísimo" {
		t.Errorf("token = %q, no ha vuelto entero", secrets.Token)
	}

	// Y en disco está cifrado: ni el token en claro ni nada parecido.
	var guardado []byte
	if err := almacen.DB().QueryRow(`SELECT token_enc FROM servers WHERE id = ?`, vista.ID).
		Scan(&guardado); err != nil {
		t.Fatalf("no se pudo leer el token cifrado: %v", err)
	}
	if strings.Contains(string(guardado), "token-secretísimo") {
		t.Error("el token se guardó en claro")
	}

	// La vista que se enseña a un navegador no lleva token.
	crudo, _ := json.Marshal(vista)
	if strings.Contains(string(crudo), "token") {
		t.Errorf("la vista menciona el token: %s", crudo)
	}
}

func TestRepoElCriptogramaEstaAtadoASuFila(t *testing.T) {
	repo, almacen := baseDePrueba(t)

	primero, _ := repo.Create(CreateInput{Name: "a", BaseURL: "http://a", Token: "token-a"}, 1)
	segundo, _ := repo.Create(CreateInput{Name: "b", BaseURL: "http://b", Token: "token-b"}, 2)

	var selladoA []byte
	if err := almacen.DB().QueryRow(`SELECT token_enc FROM servers WHERE id = ?`, primero.ID).
		Scan(&selladoA); err != nil {
		t.Fatalf("no se pudo leer: %v", err)
	}

	// Copiar el criptograma del servidor A sobre la fila del B no debe descifrar: si lo
	// hiciera, el panel hablaría con los equipos de la instalación equivocada.
	if _, err := almacen.DB().Exec(`UPDATE servers SET token_enc = ? WHERE id = ?`, selladoA, segundo.ID); err != nil {
		t.Fatalf("no se pudo mover el criptograma: %v", err)
	}
	if _, _, err := repo.Secrets(segundo.ID); err == nil {
		t.Error("el criptograma movido de fila debería fallar al descifrar")
	}
}

func TestRepoUpdateConservaLoAusenteYCambiaLoIndicado(t *testing.T) {
	repo, _ := baseDePrueba(t)

	creado, _ := repo.Create(CreateInput{
		Name: "planta", BaseURL: "http://a", Token: "token-1", CACert: "PEM", Insecure: false,
	}, 1)
	if !creado.HasCACert {
		t.Fatal("debería tener CA")
	}

	nombre := "planta-renombrada"
	actualizado, existe, err := repo.Update(creado.ID, UpdateInput{Name: &nombre}, 2)
	if err != nil || !existe {
		t.Fatalf("Update falló: %v", err)
	}
	if actualizado.Name != nombre {
		t.Errorf("name = %q", actualizado.Name)
	}
	if actualizado.BaseURL != "http://a" || !actualizado.HasCACert {
		t.Errorf("lo ausente debería conservarse: %+v", actualizado)
	}

	secrets, _, _ := repo.Secrets(creado.ID)
	if secrets.Token != "token-1" {
		t.Errorf("el token debería conservarse, es %q", secrets.Token)
	}
	if actualizado.UpdatedAt != 2 {
		t.Errorf("updatedAt = %d, se esperaba 2", actualizado.UpdatedAt)
	}

	// Un token nuevo NO hereda la capacidad: hasta sondearlo no se sabe qué puede hacer.
	if err := repo.SetCapability(creado.ID, jasorc.CapabilityFull); err != nil {
		t.Fatalf("SetCapability falló: %v", err)
	}
	nuevoToken := "token-2"
	conToken, _, _ := repo.Update(creado.ID, UpdateInput{Token: &nuevoToken}, 3)
	if conToken.Capability != jasorc.CapabilityUnknown {
		t.Errorf("capability tras cambiar el token = %q, se esperaba unknown", conToken.Capability)
	}
	secrets, _, _ = repo.Secrets(creado.ID)
	if secrets.Token != "token-2" {
		t.Errorf("token = %q, se esperaba el nuevo", secrets.Token)
	}

	// CACert apuntando a "" borra.
	vacio := ""
	sinCA, _, _ := repo.Update(creado.ID, UpdateInput{CACert: &vacio}, 4)
	if sinCA.HasCACert {
		t.Error("con CACert = \"\" debería borrarse")
	}
}

func TestRepoNormalizaLaURL(t *testing.T) {
	repo, _ := baseDePrueba(t)

	vista, _ := repo.Create(CreateInput{Name: "x", BaseURL: "  http://10.0.0.9:8443///  ", Token: "t"}, 1)
	if vista.BaseURL != "http://10.0.0.9:8443" {
		t.Errorf("baseUrl = %q, se esperaba sin espacios ni barras finales", vista.BaseURL)
	}
}

func TestRepoListaOrdenaPorNombreYBorra(t *testing.T) {
	repo, _ := baseDePrueba(t)

	if _, err := repo.Create(CreateInput{Name: "zeta", BaseURL: "http://z", Token: "t"}, 1); err != nil {
		t.Fatalf("Create falló: %v", err)
	}
	alfa, _ := repo.Create(CreateInput{Name: "alfa", BaseURL: "http://a", Token: "t"}, 1)

	lista, err := repo.List()
	if err != nil {
		t.Fatalf("List falló: %v", err)
	}
	if len(lista) != 2 || lista[0].Name != "alfa" {
		t.Errorf("lista = %+v, se esperaba alfa primero", lista)
	}

	borrado, err := repo.Delete(alfa.ID)
	if err != nil || !borrado {
		t.Fatalf("Delete falló: %v", err)
	}
	if _, existe, _ := repo.Get(alfa.ID); existe {
		t.Error("el servidor borrado sigue existiendo")
	}
	if borrado, _ := repo.Delete(alfa.ID); borrado {
		t.Error("borrar dos veces debería devolver false")
	}
}

// --- registro ---

func mockJasoRc(t *testing.T, devices *[]jasorc.DeviceView, peticiones *int32, token string) *httptest.Server {
	t.Helper()
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/devices" {
			atomic.AddInt32(peticiones, 1)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "token no válido o ausente"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"devices": *devices})
	}))
	t.Cleanup(servidor.Close)
	return servidor
}

func TestRegistryCacheaLaListaDeEquiposYAunaLasPeticiones(t *testing.T) {
	repo, _ := baseDePrueba(t)
	registro := NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	devices := []jasorc.DeviceView{{ID: "proyector", Driver: "pjlink", Host: "h", Port: 1, Commands: []string{"on"}}}
	var peticiones int32
	mock := mockJasoRc(t, &devices, &peticiones, "token-bueno")

	vista, err := repo.Create(CreateInput{Name: "planta", BaseURL: mock.URL, Token: "token-bueno"}, 1)
	if err != nil {
		t.Fatalf("Create falló: %v", err)
	}

	equipos, err := registro.Devices(context.Background(), vista.ID, false)
	if err != nil {
		t.Fatalf("Devices falló: %v", err)
	}
	if len(equipos) != 1 || equipos[0].ID != "proyector" {
		t.Fatalf("equipos = %+v", equipos)
	}
	if got := atomic.LoadInt32(&peticiones); got != 1 {
		t.Fatalf("peticiones = %d, se esperaba 1", got)
	}

	// Dentro del TTL no se vuelve a preguntar.
	if _, err := registro.Devices(context.Background(), vista.ID, false); err != nil {
		t.Fatalf("Devices falló: %v", err)
	}
	if got := atomic.LoadInt32(&peticiones); got != 1 {
		t.Errorf("peticiones = %d, la caché no evitó la segunda", got)
	}

	// Con force sí.
	if _, err := registro.Devices(context.Background(), vista.ID, true); err != nil {
		t.Fatalf("Devices falló: %v", err)
	}
	if got := atomic.LoadInt32(&peticiones); got != 2 {
		t.Errorf("peticiones = %d, force debería releer", got)
	}
}

func TestRegistrySirveUnEquipoONoLoTiene(t *testing.T) {
	repo, _ := baseDePrueba(t)
	registro := NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	devices := []jasorc.DeviceView{{ID: "proyector", Driver: "pjlink"}}
	var peticiones int32
	mock := mockJasoRc(t, &devices, &peticiones, "t")
	vista, _ := repo.Create(CreateInput{Name: "p", BaseURL: mock.URL, Token: "t"}, 1)

	equipo, existe, err := registro.Device(context.Background(), vista.ID, "proyector")
	if err != nil || !existe {
		t.Fatalf("Device falló: %v (existe: %v)", err, existe)
	}
	if equipo.ID != "proyector" {
		t.Errorf("equipo = %+v", equipo)
	}

	if _, existe, err := registro.Device(context.Background(), vista.ID, "no-existe"); err != nil || existe {
		t.Errorf("un equipo que no está no debe existir: %v (existe: %v)", err, existe)
	}
}

func TestRegistryUnaPeticionEnVueloSeComparte(t *testing.T) {
	repo, _ := baseDePrueba(t)
	registro := NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	devices := []jasorc.DeviceView{{ID: "proyector"}}
	var peticiones int32
	mock := mockJasoRc(t, &devices, &peticiones, "t")
	vista, _ := repo.Create(CreateInput{Name: "p", BaseURL: mock.URL, Token: "t"}, 1)

	// Diez paneles pidiendo a la vez deben hacer UNA llamada, no diez. Sin `force`: con
	// force cada llamada que llegue después de la primera vuelve a leer a propósito.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := registro.Devices(context.Background(), vista.ID, false); err != nil {
				t.Errorf("Devices falló: %v", err)
			}
		}()
	}
	wg.Wait()

	if got := atomic.LoadInt32(&peticiones); got != 1 {
		t.Errorf("peticiones = %d, se esperaba 1 (aunadas)", got)
	}
}

func TestRegistryInvalidateDescartaClienteYCache(t *testing.T) {
	repo, _ := baseDePrueba(t)
	registro := NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	devices := []jasorc.DeviceView{{ID: "proyector"}}
	var peticiones int32
	mock := mockJasoRc(t, &devices, &peticiones, "t")
	vista, _ := repo.Create(CreateInput{Name: "p", BaseURL: mock.URL, Token: "t"}, 1)

	if _, err := registro.Devices(context.Background(), vista.ID, false); err != nil {
		t.Fatalf("Devices falló: %v", err)
	}
	registro.Invalidate(vista.ID)

	// Tras invalidar, aunque el TTL no haya vencido, se vuelve a preguntar.
	if _, err := registro.Devices(context.Background(), vista.ID, false); err != nil {
		t.Fatalf("Devices falló: %v", err)
	}
	if got := atomic.LoadInt32(&peticiones); got != 2 {
		t.Errorf("peticiones = %d, se esperaban 2 tras invalidar", got)
	}
}

func TestRegistryServidorDesconocido(t *testing.T) {
	repo, _ := baseDePrueba(t)
	registro := NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	_, err := registro.Client("no-existe")
	if err == nil {
		t.Fatal("se esperaba un error")
	}
	if !strings.Contains(err.Error(), "servidor desconocido") {
		t.Errorf("error = %v, debería decir «servidor desconocido»", err)
	}
}

func TestRegistryUnFalloNoDejaLaEntradaEnVuelo(t *testing.T) {
	repo, _ := baseDePrueba(t)
	registro := NewRegistry(repo)
	t.Cleanup(registro.CloseAll)

	devices := []jasorc.DeviceView{{ID: "proyector"}}
	var peticiones int32
	mock := mockJasoRc(t, &devices, &peticiones, "token-bueno")
	// Token equivocado: el mock contesta 401.
	vista, _ := repo.Create(CreateInput{Name: "p", BaseURL: mock.URL, Token: "token-malo"}, 1)

	if _, err := registro.Devices(context.Background(), vista.ID, false); err == nil {
		t.Fatal("se esperaba un error con un token inválido")
	}

	// Un segundo intento debe volver a intentarlo de verdad (la entrada no quedó en vuelo).
	time.Sleep(5 * time.Millisecond)
	if _, err := registro.Devices(context.Background(), vista.ID, false); err == nil {
		t.Fatal("se esperaba que el segundo intento también fallara")
	}
	if got := atomic.LoadInt32(&peticiones); got != 2 {
		t.Errorf("peticiones = %d, se esperaban 2 (el fallo no debe dejar la entrada en vuelo)", got)
	}
}
