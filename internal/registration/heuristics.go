package registration

import "strings"

// InferTamImprescion devuelve un codigo de tamano de papel aceptado por
// el servidor PHP (A4, A3, Carta, Oficio) basandose en el nombre de la
// impresora. Devuelve string vacio si no puede inferir; el operador
// podra corregir desde el dashboard.
func InferTamImprescion(printerName string) string {
	n := strings.ToLower(printerName)
	switch {
	case strings.Contains(n, "plotter"),
		strings.Contains(n, "a3"),
		strings.Contains(n, "42"),
		strings.Contains(n, "44"):
		return "A3"
	case strings.Contains(n, "oficio"),
		strings.Contains(n, "legal"),
		strings.Contains(n, "ofic"):
		return "Oficio"
	case strings.Contains(n, "carta"),
		strings.Contains(n, "letter"):
		return "Carta"
	case strings.Contains(n, "hp"),
		strings.Contains(n, "xerox"),
		strings.Contains(n, "canon"),
		strings.Contains(n, "epson"),
		strings.Contains(n, "brother"),
		strings.Contains(n, "laserjet"),
		strings.Contains(n, "deskjet"),
		strings.Contains(n, "pixma"):
		return "A4"
	}
	return ""
}

// InferTamBits mapea el data_type del spooler de Windows a la whitelist
// del PHP: 1-bit, 8-bit, 24-bit. Devuelve string vacio si no reconoce.
func InferTamBits(dataType string) string {
	switch strings.ToUpper(strings.TrimSpace(dataType)) {
	case "RAW":
		return "24-bit"
	case "XPS", "EMF", "TEXT", "NT EMF 1.003", "NT EMF 1.006":
		return "8-bit"
	case "":
		return ""
	}
	return "8-bit"
}

// InferTipoColorBN devuelve "BN" o "Color" para el payload del PHP.
func InferTipoColorBN(isColor bool) string {
	if isColor {
		return "Color"
	}
	return "BN"
}
