package drivers

import "math"

// Los faders se manejan todos con el mismo recorrido, de 0 a 1, que es el de las mesas M32/X32:
// 0 es −∞, 0,75 son 0 dB y 1 son +10 dB. Así un DSP se siente igual que una mesa, y no se va
// medio recorrido en niveles que no se oyen.

// FaderToDB da los decibelios de una posición. En 0 devuelve −infinito.
func FaderToDB(f float64) float64 {
	switch {
	case f <= 0:
		return math.Inf(-1)
	case f >= 1:
		return 10
	case f >= 0.5:
		return f*40 - 30
	case f >= 0.25:
		return f*80 - 50
	case f >= 0.0625:
		return f*160 - 70
	}
	return f*480 - 90
}

// DBToFader es la inversa.
func DBToFader(db float64) float64 {
	f := 0.0
	switch {
	case db >= 10:
		return 1
	case db >= -10:
		f = (db + 30) / 40
	case db >= -30:
		f = (db + 50) / 80
	case db >= -60:
		f = (db + 70) / 160
	case db > -90:
		f = (db + 90) / 480
	}
	return math.Round(f*1e4) / 1e4
}
