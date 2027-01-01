package layout

import (
	"encoding/json"
	"strings"
	"testing"
)

// La tablet recibe el mando tal como lo escribe Go: si aquí se perdiera la orientación, no llegaría.
func TestOrientacionDelFader(t *testing.T) {
	doc := func(o string) string {
		return `{"schemaVersion":2,"name":"Sala","pages":[{"id":"p","title":"P","canvas":{"w":1280,"h":800},"widgets":[{"id":"a","kind":"slider","label":"General","ref":{"serverId":"s","deviceId":"midas"},"command":"main_fader","param":"value","min":0,"max":1,"step":0.005,"display":"db","orientation":"` + o + `","x":0,"y":0,"w":92,"h":260}]}]}`
	}
	l, err := Parse([]byte(doc("vertical")))
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(l); !strings.Contains(string(out), `"orientation":"vertical"`) {
		t.Errorf("se ha perdido la orientación: %s", out)
	}
	if _, err := Parse([]byte(doc("torcido"))); err == nil {
		t.Error("ha aceptado una orientación que no existe")
	}
}
