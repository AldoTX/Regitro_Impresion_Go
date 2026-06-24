package registration

import "testing"

func TestInferTamImprescion(t *testing.T) {
	cases := []struct {
		name    string
		printer string
		want    string
	}{
		// Casos positivos
		{"HP LaserJet", "HP LaserJet Pro M404", "A4"},
		{"HP mayusculas", "HP LASERJET 4350", "A4"},
		{"Xerox", "Xerox Phaser 3020", "A4"},
		{"Canon generico", "Canon PIXMA G3110", "A4"},
		{"Epson", "Epson L3110", "A4"},
		{"Brother", "Brother HL-1212W", "A4"},
		{"HP DeskJet", "HP DeskJet 2700", "A4"},
		{"Plotter generico", "Plotter HP DesignJet", "A3"},
		{"A3 explicito", "HP DesignJet A3", "A3"},
		{"Carta explicito", "HP LaserJet Carta", "Carta"},
		{"Letter en ingles", "HP LaserJet Letter", "Carta"},
		{"Oficio", "HP LaserJet Oficio", "Oficio"},
		{"Legal en ingles", "HP LaserJet Legal", "Oficio"},
		// Casos negativos
		{"Desconocido", "ImpresoraGenerica 1234", ""},
		{"Vacio", "", ""},
		{"Solo espacios", "   ", ""},
		{"Numeros random", "Modelo XYZ-9999", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := InferTamImprescion(tc.printer)
			if got != tc.want {
				t.Errorf("InferTamImprescion(%q) = %q; want %q", tc.printer, got, tc.want)
			}
		})
	}
}

func TestInferTamBits(t *testing.T) {
	cases := []struct {
		name     string
		dataType string
		want     string
	}{
		{"RAW", "RAW", "24-bit"},
		{"RAW mayusculas", "raw", "24-bit"},
		{"RAW con espacios", "  RAW  ", "24-bit"},
		{"XPS", "XPS", "8-bit"},
		{"EMF", "EMF", "8-bit"},
		{"TEXT", "TEXT", "8-bit"},
		{"NT EMF 1.003", "NT EMF 1.003", "8-bit"},
		{"Vacio", "", ""},
		{"Desconocido pero no vacio", "PCL", "8-bit"},
		{"Desconocido raro", "FORMATO-NUEVO", "8-bit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := InferTamBits(tc.dataType)
			if got != tc.want {
				t.Errorf("InferTamBits(%q) = %q; want %q", tc.dataType, got, tc.want)
			}
		})
	}
}

func TestInferTipoColorBN(t *testing.T) {
	if InferTipoColorBN(true) != "Color" {
		t.Errorf("InferTipoColorBN(true) = %q; want Color", InferTipoColorBN(true))
	}
	if InferTipoColorBN(false) != "BN" {
		t.Errorf("InferTipoColorBN(false) = %q; want BN", InferTipoColorBN(false))
	}
}
