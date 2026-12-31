package servers

import "fmt"

// NombrePropio es como aparece el jaso-rc del mismo equipo.
const NombrePropio = "Este equipo"

// AsegurarPropio deja dado de alta el jaso-rc que va en el mismo equipo, para que nadie tenga
// que copiar una dirección y un token. Se llama en cada arranque y no toca nada si ya está
// bien: los mandos guardan el identificador del servidor, así que no se puede borrar y crear.
func (r *Repo) AsegurarPropio(baseURL, token string, ahora int64) error {
	lista, err := r.List()
	if err != nil {
		return err
	}
	nombre := NombrePropio
	for _, s := range lista {
		if s.BaseURL == normalizarURL(baseURL) {
			actual, _, err := r.Secrets(s.ID)
			if err == nil && actual.Token == token {
				return nil
			}
			// También si no se puede descifrar (el secreto ha cambiado): el token bueno es este.
			_, _, err = r.Update(s.ID, UpdateInput{Token: &token}, ahora)
			return err
		}
		if s.Name == nombre {
			nombre = NombrePropio + " (" + normalizarURL(baseURL) + ")"
		}
	}
	if _, err := r.Create(CreateInput{Name: nombre, BaseURL: baseURL, Token: token}, ahora); err != nil {
		return fmt.Errorf("no se pudo dar de alta el control de este equipo: %w", err)
	}
	return nil
}
