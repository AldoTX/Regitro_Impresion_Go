Proceso
	- Captar impresión
	(Tiene que pedir que es lo que se imprime desde la computadora y capturarlo dentro de la base de datos local y mandar lo capturado al servidor con el formato API)
	- Pedir que esta impresión corresponde con un servicio detro de https://puntoventatx.ddns.net/Inventario
	- Esperar confirmación:
		- Si esta crear un ticket que valide el servicio
		- No buscar una variante que concuerde con lo mandado
		> En caso:
			- No concuerde 'Tamaño': Mandar generico con una advertencia
			- Concuerde 'Impresiones' pero no estilo 'Color': Tomar la referencia de estilo de la impresión y mandar el preción de la impresión direro del Lick "htts://puntoventatx.ddns.net/Inventario/API" 
			- No concuerde 'Cantidad' con lo que se tomo: Mandar una advertencia de cantidad de impresiones no real, mandar la cantidad real, pero registrar la venta con lo que se mando en ticket
		- Dejar que usuario manipule la catidad deseada dentro del ticket
		- Mandar confirmación
	- Tomar los casos de advertencias en caso de que haya: Si hay casos de advertencia enviarlo con el comentario
	- Mandar Datos tomados