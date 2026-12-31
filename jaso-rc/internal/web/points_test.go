package web

import (
	"maps"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"jaso-rc/internal/config"
	_ "jaso-rc/internal/drivers/extron"
	_ "jaso-rc/internal/drivers/midasx32"
	_ "jaso-rc/internal/drivers/tesira"
)

func TestAltaDeUnaMesa(t *testing.T) {
	f := url.Values{"id": {"mesa"}, "driver": {"midas-x32"}, "host": {"h"}, "port": {"10023"}, "transport": {"udp"},
		"commands": {"mia: /x i:1\nch3_fader: /ch/09/mix/fader f:%v"}, "point": {"main", "ch3", "inventado"},
		"point_name_ch3": {" Atril "}, "point_name_ch4": {"sin marcar"}}
	r := httptest.NewRequest("POST", "/", strings.NewReader(f.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	d, _, err := parseDeviceForm(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Commands) != 7 || d.Commands["ch3_mute_on"] != "/ch/03/mix/on i:0" || d.Commands["ch3_fader"] != "/ch/09/mix/fader f:%v" {
		t.Errorf("comandos = %v", d.Commands)
	}
	if !maps.Equal(d.Labels, map[string]string{"ch3": "Atril"}) {
		t.Errorf("nombres = %v", d.Labels)
	}
	// Al editar vuelve lo mismo: lo marcado en la cuadrícula y lo escrito a mano en el texto.
	e, resto := separarElementos(d.Driver, d.Commands, d.Labels)
	if !maps.Equal(e.marcados, map[string]bool{"main": true, "ch3": true}) || len(resto) != 2 {
		t.Errorf("marcados = %v, resto = %v", e.marcados, resto)
	}
}

func alta(t *testing.T, f url.Values) (config.Device, error) {
	t.Helper()
	f.Set("id", "x")
	f.Set("host", "h")
	r := httptest.NewRequest("POST", "/", strings.NewReader(f.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	d, _, err := parseDeviceForm(r)
	return d, err
}

func TestAltaDeUnaMatriz(t *testing.T) {
	d, err := alta(t, url.Values{"driver": {"extron-sis"}, "password": {" clave "}, "point": {"in1", "in3", "out2", "blank2"}, "point_name_in3": {"Portátil"}})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(d.Commands, map[string]string{"out2_in1": "1*2!", "out2_in3": "3*2!", "blank2_on": "2*1B", "blank2_off": "2*0B"}) || d.Labels["in3"] != "Portátil" || d.Network.Password != "clave" {
		t.Errorf("matriz = %+v", d)
	}
	e, resto := separarElementos(d.Driver, d.Commands, d.Labels)
	if !maps.Equal(e.marcados, map[string]bool{"in1": true, "in3": true, "out2": true, "blank2": true}) || len(resto) != 0 {
		t.Errorf("al editar: %v, %v", e.marcados, resto)
	}
	if _, err := alta(t, url.Values{"driver": {"extron-sis"}, "point": {"in1"}}); err == nil {
		t.Error("entradas sin salidas no hacen ningún botón: hay que decirlo")
	}
}

func TestAltaDeUnDSP(t *testing.T) {
	def := "sala_1_fader: fader \"Sala\" 1 -100 12\nsala_1_mute_on: mute \"Sala\" 1 on\nsala_1_mute_off: mute \"Sala\" 1 off\n"
	d, err := alta(t, url.Values{"driver": {"biamp-tesira"}, "point": {"sala_1"}, "point_def_sala_1": {def}, "point_def_otro": {"otro_fader: fader \"O\" 1 0 1"}, "point_name_sala_1": {"Atril"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Commands) != 3 || d.Commands["sala_1_fader"] != `fader "Sala" 1 -100 12` || d.Labels["sala_1"] != "Atril" {
		t.Errorf("DSP = %+v", d)
	}
	e, resto := separarElementos(d.Driver, d.Commands, d.Labels)
	if !e.marcados["sala_1"] || len(resto) != 0 || len(e.encontrados[0].Points[0].Commands) != 3 {
		t.Errorf("al editar: %+v, %v", e, resto)
	}
}
