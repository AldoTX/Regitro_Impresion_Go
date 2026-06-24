
# Regitro_Impresion_Go
Control, registro y administración de impresiones para windows 10
# ControlImpresoras — API Publica Modular

API REST publica para registrar y consultar trabajos de impresion
desde PCs externos y desde el sistema de Inventario.

- URL: `https://puntoventatx.ddns.net/Inventario/ControlImpresoras`
- Entry point: `api.php`
- Panel web (standalone): `public/panel_visualizacion.html`
- Panel embebido: seccion colapsable al pie de `Principal.html`
- Documentacion: `Documentacion_ControlImpresoras.md`

## Estructura Modular

```
ControlImpresoras/
├── api.php                              Entry point unico (sin logica)
│
├── core/                                Nucleo del framework
│   ├── Autoloader.php                   Autoloader por nombre de archivo
│   ├── Bootstrap.php                    Carga config de Inventario
│   ├── Response.php                     Helper JSON estandar
│   └── Router.php                       Despachador de acciones
│
├── config/                              Configuracion
│   ├── app.php                          Constantes generales
│   ├── database.php                     Credenciales BD
│   ├── logger.php                       Logger a archivo
│   └── validators.php                   Whitelists de validacion
│
├── auth/                                Autenticacion
│   ├── AuthService.php                  Bearer + validacion tokens
│   └── Middleware.php                   Aplica auth por tipo de accion
│
├── models/                              Capa de datos (PDO)
│   ├── Conexion.php                     Singleton de conexion
│   ├── Dispositivo.php                  DispositivosPC
│   ├── Impresora.php                    Impresoras
│   ├── RegistroImpresion.php            TablaControlImpresion
│   ├── ResumenDiario.php                ResumenImpresionDiario
│   └── TokenServicio.php                TokensServicio
│
├── controllers/                         Logica de endpoints
│   ├── HealthController.php             GET ping
│   ├── DispositivoController.php        PCs externos (registro, listar, mis registros)
│   ├── ImpresionController.php          POST registrar impresion
│   ├── ConsultaController.php           Lecturas administrativas
│   ├── ImpresoraAdminController.php     CRUD impresoras
│   ├── DispositivoAdminController.php   CRUD dispositivos
│   └── MantenimientoController.php      Recalcular resumen
│
├── sql/                                 Scripts de base de datos
│   ├── 01_crear_tablas.sql
│   └── 02_crear_procesos_agregacion.sql
│
├── public/                              UI web
│   ├── panel_visualizacion.html         Modo standalone
│   └── panel_embed.js                   Logica reusable (modo embebido)
│
├── README.md                            Este archivo
└── Documentacion_ControlImpresoras.md   Guia completa para integradores
```

## Como funciona

1. Una peticion llega a `api.php`.
2. `Bootstrap` carga el autoloader y la config central de Inventario.
3. `Router::despachar($action)` consulta la accion.
4. `Middleware::aplicar()` decide si requiere auth (publica / dispositivo / servicio).
5. El controller correspondiente procesa la peticion usando los models.

## Convenciones

- **Sin namespaces**: los archivos PHP no usan namespaces. La carga se hace por convencion de nombre: el `Autoloader` busca la clase en `core/`, `auth/`, `models/`, `controllers/` y `config/` (en ese orden).
- **Controllers**: metodos `public static`, sin estado.
- **Models**: reciben `PDO` por inyeccion en el constructor.
- **Respuestas**: siempre JSON, formato `{success: bool, data/error: ...}`.
- **Errores**: HTTP status code apropiado (400, 401, 404, 500) + `{error: "..."}`.

## Anadir un nuevo endpoint

1. Crear el metodo en el controller existente (o nuevo controller).
2. Registrar `[Clase, 'metodo']` en `core/Router.php`.
3. Si requiere autenticacion especial, ajustar `auth/Middleware.php`.
4. Documentar en `Documentacion_ControlImpresoras.md`.

## Instalacion

```bash
# 1. Crear tablas
mysql -u root -p < sql/01_crear_tablas.sql

# 2. Crear procesos automaticos (EVENT cada 1h)
mysql -u root -p < sql/02_crear_procesos_agregacion.sql

# 3. Verificar la API
curl "https://puntoventatx.ddns.net/Inventario/ControlImpresoras/api.php?action=ping"
```
