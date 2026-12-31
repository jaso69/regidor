package api

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"jaso-panel/internal/assets"
)

// tiposAdmitidos son las imágenes que se aceptan, con la extensión para el nombre por defecto.
var tiposAdmitidos = map[string]string{
	"image/png":     "png",
	"image/jpeg":    "jpg",
	"image/webp":    "webp",
	"image/gif":     "gif",
	"image/svg+xml": "svg",
}

// MaxAssetBytes es el tope por imagen. Se puede cambiar con el entorno sin tocar `Config`:
// es un límite de borde, no de dominio.
var MaxAssetBytes = calcularTopeDeAsset()

func calcularTopeDeAsset() int64 {
	megas := int64(5)
	if crudo := strings.TrimSpace(os.Getenv("JASO_PANEL_MAX_ASSET_MB")); crudo != "" {
		if valor, err := strconv.ParseInt(crudo, 10, 64); err == nil {
			megas = valor
		}
	}
	if megas < 1 {
		megas = 1
	}
	return megas * 1_000_000
}

func (a *App) listarAssets(w http.ResponseWriter, _ *http.Request) {
	lista, err := a.deps.Assets.List()
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"assets": lista})
}

// subirAsset recibe la imagen como cuerpo BINARIO crudo, no multipart: menos superficie y
// cero dependencias nuevas. El front sube con `fetch(url, {method:"POST", headers:{"content-type": file.type}, body: file})`.
func (a *App) subirAsset(w http.ResponseWriter, r *http.Request) {
	mime := tipoBase(r.Header.Get("Content-Type"))
	if _, admitido := tiposAdmitidos[mime]; !admitido {
		escribirError(w, http.StatusUnsupportedMediaType, "tipo de imagen no admitido")
		return
	}

	// El tope se aplica al leer, no después: así una subida enorme no llena la memoria del
	// aparato antes de ser rechazada.
	datos, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxAssetBytes))
	if err != nil {
		escribirError(w, http.StatusRequestEntityTooLarge, "la imagen es demasiado grande")
		return
	}
	if len(datos) == 0 {
		escribirError(w, http.StatusBadRequest, "cuerpo vacío")
		return
	}

	nombre := strings.TrimSpace(r.URL.Query().Get("name"))
	if len(nombre) > 200 {
		escribirError(w, http.StatusBadRequest, "el nombre no puede pasar de 200 caracteres")
		return
	}
	if nombre == "" {
		nombre = "imagen." + tiposAdmitidos[mime]
	}

	asset, err := a.deps.Assets.Create(nombre, mime, datos, a.ahora())
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, asset)
}

// servirAsset es PÚBLICO: un `<img src="/api/assets/:id">` de la tablet no puede adjuntar su
// credencial Bearer, y una imagen de fondo no es un secreto. La frontera que importa —qué
// comandos ejecuta un panel— no pasa por aquí. Subir, listar y borrar sí son de administración.
func (a *App) servirAsset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	vista, existe, err := a.deps.Assets.Get(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !existe {
		escribirError(w, http.StatusNotFound, "asset no encontrado")
		return
	}
	datos, hay, err := a.deps.Assets.Read(id)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !hay {
		escribirError(w, http.StatusNotFound, "asset no encontrado")
		return
	}

	w.Header().Set("Content-Type", vista.Mime)
	// Un SVG subido podría llevar script; con estas cabeceras no se ejecuta ni aunque se
	// navegue directo a él. `nosniff` impide además que el navegador reinterprete el tipo.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	// El contenido es su propio hash (por la deduplicación): un id nunca cambia de bytes.
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(datos)
}

func (a *App) borrarAsset(w http.ResponseWriter, r *http.Request) {
	borrado, err := a.deps.Assets.Delete(r.PathValue("id"))
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	if !borrado {
		escribirError(w, http.StatusNotFound, "asset no encontrado")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recogerBasura borra los huérfanos bajo demanda: el editor la llama tras limpiar un layout.
func (a *App) recogerBasura(w http.ResponseWriter, _ *http.Request) {
	referenciados, err := assets.ReferencedIDs(a.deps.Layouts)
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	quitados, err := a.deps.Assets.CollectGarbage(referenciados, assets.GraceMs, a.ahora())
	if err != nil {
		a.errorInterno(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"removed": quitados})
}

// tipoBase quita el `; charset=…` del Content-Type y lo normaliza a minúsculas.
func tipoBase(cabecera string) string {
	if cabecera == "" {
		return ""
	}
	parte := strings.SplitN(cabecera, ";", 2)[0]
	return strings.ToLower(strings.TrimSpace(parte))
}
