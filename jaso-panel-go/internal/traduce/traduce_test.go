package traduce

import "testing"

func TestJSON(t *testing.T) {
	for es, en := range map[string]string{
		`{"error":"servidor no encontrado"}`: `{"error":"server not found"}`,
		// Los nombres que pone el programa, sí; los que ha puesto alguien, no.
		`[{"controls":[{"command":"power_on","group":"Salida 2","kind":"button","label":"Encender"},{"command":"a","kind":"button","label":"Atril"}],"id":"Encender"}]`: `[{"controls":[{"command":"power_on","group":"Output 2","kind":"button","label":"Turn on"},{"command":"a","kind":"button","label":"Atril"}],"id":"Encender"}]`,
		`{"layout":{"widgets":[{"command":"power_on","kind":"button","label":"Encender"}]},"message":"El equipo no respondió."}`:                                        `{"layout":{"widgets":[{"command":"power_on","kind":"button","label":"Encender"}]},"message":"The device did not respond."}`,
		`{"at":1767301234567,"status":{"error":"sin respuesta","reachable":false}}`:                                                                                     `{"at":1767301234567,"status":{"error":"no answer","reachable":false}}`,
		`no es JSON`: `no es JSON`,
	} {
		if got := string(JSON([]byte(es))); got != en {
			t.Errorf("JSON(%s) = %s, y no %s", es, got, en)
		}
	}
}
