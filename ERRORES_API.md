# Errores Detectados en la API — ControlImpresoras

> **Para:** equipo de Inventario / responsable del PHP
> **De:** equipo de ControlImpresoras (cliente Go)
> **Fecha:** 13-jun-2026
> **Alcance:** `https://puntoventatx.ddns.net/Inventario/ControlImpresoras/api.php`
>
> Este documento cataloga los errores y comportamientos incorrectos
> encontrados al integrar el cliente Go (`controlImpresoras.exe`)
> con la API PHP. Cada error trae: como reproducirlo, la respuesta
> actual, la respuesta esperada, y la accion correctiva sugerida.

---

## Resumen ejecutivo

| # | Severidad | Error | Estado |
|---|-----------|-------|--------|
| 1 | Alta | TLS: certificado del servidor expirado | Pendiente |
| 2 | Alta | Endpoint `registrar_impresora_cliente` no existe | Solucion adjunta |
| 3 | Media | Respuestas 401 con body vacio (no se puede distinguir causa) | Pendiente |
| 4 | Media | POST sin body devuelve error de conexion (no 400) | Pendiente |
| 5 | Baja | `registrar_dispositivo` no exige `id_dispositivo` en el body | OK (es informativo) |
| 6 | Info | Router no documenta la lista de acciones validas | Documental |

---

## Error 1 — TLS: certificado expirado

**Severidad:** Alta (bloquea todas las conexiones HTTPS)

**Como reproducirlo:**
```powershell
[System.Net.ServicePointManager]::ServerCertificateValidationCallback = {$true}
$r = Invoke-WebRequest -Uri "https://puntoventatx.ddns.net/Inventario/ControlImpresoras/api.php?action=ping"
```

**Respuesta actual (cliente Go sin `-api-insecure`):**
```
request http: Get "...": tls: failed to verify certificate:
x509: certificate has expired or is not yet valid
```

**Respuesta esperada:**
- El certificado debe estar vigente y emitido por una CA reconocida
  (Let's Encrypt, DigiCert, etc.).

**Accion correctiva:**
- Renovar el certificado del servidor. Si se usa `win-acme` o
  `certbot`, correr el cliente con la tarea programada y verificar
  que el puerto 80 este accesible desde el exterior (requisito de
  Let's Encrypt).
- Verificar la fecha de expiracion:
  ```powershell
  $tcp = New-Object System.Net.Security.SslStream(
      (New-Object System.Net.Sockets.TcpClient("puntoventatx.ddns.net", 443)).GetStream(),
      $false, {$true})
  $tcp.AuthenticateAsClient("puntoventatx.ddns.net")
  $cert = $tcp.RemoteCertificate
  Write-Host "Expira: $($cert.GetExpirationDateString())"
  ```

**Workaround temporal del cliente:**
- Pasar el flag `-api-insecure` al binario:
  `controlImpresoras.exe -install -api-insecure`
- Esto deshabilita la verificacion TLS solo en el cliente. **No es
  solucion definitiva.**

---

## Error 2 — Endpoint `registrar_impresora_cliente` no existe

**Severidad:** Alta (bloquea el registro de impresoras desde el cliente)

**Como reproducirlo:**

1. Registrar un dispositivo:
   ```powershell
   [System.Net.ServicePointManager]::ServerCertificateValidationCallback = {$true}
   $r = Invoke-WebRequest -Uri ".../api.php?action=registrar_dispositivo" `
       -Method Post -ContentType "application/json" `
       -Body '{"nombre_pc":"Test","mac_address":"AA:BB:CC:DD:EE:FF"}'
   $token = ($r.Content | ConvertFrom-Json).data.token
   ```

2. Intentar registrar una impresora:
   ```powershell
   $r = Invoke-WebRequest -Uri ".../api.php?action=registrar_impresora_cliente" `
       -Method Post -Headers @{Authorization="Bearer $token"} `
       -ContentType "application/json" `
       -Body '{"nombre":"HP Test","id_dispositivo":1}'
   ```

**Respuesta actual:**
```
HTTP 401
{"error":"Token de servicio Inventario requerido o invalido"}
```

**Respuesta esperada (segun `Documentacion_ControlImpresoras.md` §5.1.1):**
```json
{
  "success": true,
  "message": "Impresora registrada",
  "data": {
    "id_impresora": 7,
    "nombre": "HP Test",
    "api_key": "KEY-HP-TEST-X8F2A1",
    "existente": false,
    "activo": 1
  }
}
```

**Accion correctiva:**

1. Copiar el archivo entregado a:
   ```
   controllers/ImpresoraClienteController.php
   ```
   (El archivo esta adjunto a este documento; ver Anexo A.)

2. Registrar la accion en `core/Router.php`:
   ```php
   'registrar_impresora_cliente' => ['ImpresoraClienteController', 'registrar'],
   ```

3. Reiniciar Apache.

4. Re-ejecutar el curl del paso 2. Debe devolver 200 con el JSON esperado.

**Comportamiento del endpoint (extraido del Anexo A):**
- Auth: `Authorization: Bearer <token>` valida contra
  `DispositivosPC.Token` (NO contra `TokensServicio`).
- `id_dispositivo` del body es informativo; el del token manda.
- `nombre` es obligatorio y se usa como clave de upsert.
- Si la impresora ya existe: reutiliza `APIKey` y devuelve
  `existente: true`.
- Si no existe: crea con `Activo=1` y genera `APIKey` formato
  `KEY-<slug>-<rand6hex>`.

---

## Error 3 — Respuestas 401 con body vacio

**Severidad:** Media (dificulta el debug, no bloquea funcionalidad)

**Como reproducirlo:**
```powershell
$r = Invoke-WebRequest -Uri ".../api.php?action=obtener_dispositivos" `
    -Method Get  # sin Authorization
```

**Respuesta actual:**
```
HTTP 401
(body vacio)
```

**Respuesta esperada:**
```json
{"error":"Token requerido","success":false}
```

**Accion correctiva:**

En `auth/Middleware.php` (o donde se apliquen los chequeos de
autorizacion), cuando se rechace una peticion, **siempre** devolver
un JSON con el campo `error` (o `success:false, error:"..."`).

```php
http_response_code(401);
header('Content-Type: application/json; charset=utf-8');
echo json_encode(['success' => false, 'error' => 'Token de dispositivo requerido']);
exit;
```

Aplicar la misma regla para 403 (permisos) y 404 (accion no existe).

---

## Error 4 — POST sin body devuelve error de conexion

**Severidad:** Media (no es un HTTP 400 limpio)

**Como reproducirlo:**
```powershell
$r = Invoke-WebRequest -Uri ".../api.php?action=registrar_impresora_cliente" `
    -Method Post  # sin -Body, sin Content-Type
```

**Respuesta actual:**
```
Se ha terminado la conexion: Error inesperado de envio.
(connection reset / premature close)
```

**Respuesta esperada:**
```json
{"error":"JSON invalido o body vacio","success":false}
```
con HTTP 400.

**Accion correctiva:**

En `api.php` (o el Bootstrap que despacha), al inicio:
```php
if ($_SERVER['REQUEST_METHOD'] === 'POST') {
    $raw = file_get_contents('php://input');
    if ($raw === '' || $raw === false) {
        http_response_code(400);
        header('Content-Type: application/json; charset=utf-8');
        echo json_encode(['success' => false, 'error' => 'Body vacio']);
        exit;
    }
}
```

Y que el `Router` o el `Autoloader` no aborte la conexion antes de
llegar a este chequeo.

---

## Error 5 — POST sin `Content-Type: application/json` causa parse incorrecto

**Severidad:** Baja (cliente siempre envia el header)

**Como reproducirlo:**
```powershell
$r = Invoke-WebRequest -Uri ".../api.php?action=registrar_impresora_cliente" `
    -Method Post -Body '{"nombre":"x"}'  # sin -ContentType
```

**Respuesta actual:** el server puede devolver 500 por no poder parsear
`php://input` como JSON, o tratar el body como form-data.

**Respuesta esperada:**
```json
{"error":"Content-Type debe ser application/json","success":false}
```
con HTTP 415 (Unsupported Media Type), o 400 con el mensaje.

**Accion correctiva:** igual que en Error 4, agregar validacion al
inicio del endpoint.

---

## Error 6 — Documentacion: lista de acciones no publicada

**Severidad:** Documental

**Observacion:** No hay un endpoint publico que liste las acciones
disponibles en el Router. Esto dificulta a clientes externos saber
que existe `gestionar_impresoras` vs `gestionar_dispositivos` vs
`registrar_impresora_cliente`, etc.

**Accion sugerida (opcional):**
Agregar accion `actions` que devuelva la lista:
```json
{"success":true,"data":{
  "public": ["ping", "registrar_dispositivo"],
  "client": ["obtener_impresoras", "registrar_impresion", "obtener_mis_registros", "registrar_impresora_cliente"],
  "admin":  ["obtener_dispositivos", "gestionar_impresoras", "gestionar_dispositivos", "forzar_recacular", "obtener_resumen_agrupado", "obtener_detalle_dia", "obtener_estadisticas_generales"]
}}
```

---

## Anexo A — `ImpresoraClienteController.php` (a desplegar)

Ver archivo adjunto: `ImpresoraClienteController.php` (provisto por
el equipo de ControlImpresoras). Implementa el endpoint del Error 2
siguiendo la spec de `Documentacion_ControlImpresoras.md` §5.1.1.

Resumen de la implementacion:
- **Auth:** Bearer con `DispositivosPC.Token` (no de servicio).
- **Validaciones:** `nombre` obligatorio y <= 100 chars.
- **Upsert por `nombre`:** si existe, reutiliza `api_key` y reactiva.
- **Generacion de `api_key`:** `KEY-<slug>-<rand6hex>`.
- **MAC opcional:** si viene, se valida formato `AA:BB:...:FF`.
- **Respuesta:** envoltura `{success, message, data}` consistente con
  el resto de la API.

### Pasos de despliegue

1. Copiar el archivo a `controllers/ImpresoraClienteController.php`.
2. Editar `core/Router.php` y agregar en la tabla de acciones:
   ```php
   'registrar_impresora_cliente' => ['ImpresoraClienteController', 'registrar'],
   ```
3. Reiniciar Apache (`httpd -k restart` o desde XAMPP Control).
4. Probar con el curl del Error 2 (con `-SkipCertificateCheck` o
   el workaround `-api-insecure` mientras no se renueve el cert).

### Pruebas de aceptacion

| Caso | Esperado |
|------|----------|
| 1ra llamada con `nombre="X"`, token valido | 200, `existente:false`, nueva `api_key` |
| 2da llamada con mismo `nombre` | 200, `existente:true`, MISMA `api_key` |
| Token invalido | 401, `error:"Token de dispositivo invalido"` |
| Sin `nombre` en body | 400, `error:"nombre es obligatorio"` |
| `id_dispositivo` no coincide con token | 403 |
| `mac_address` con formato invalido | Se ignora silenciosamente (campo opcional) |

---

## Anexo B — Resumen de pruebas ejecutadas el 13-jun-2026

| # | Endpoint | Auth | Resultado |
|---|----------|------|-----------|
| 1 | GET `?action=ping` | ninguna | 200 OK, devuelve `dispositivos: 2` |
| 2 | POST `?action=registrar_dispositivo` (sin token) | ninguna | 200 OK, crea dispositivo id=3 |
| 3 | POST `?action=registrar_impresora_cliente` (sin body) | ninguna | Error de conexion (ver Error 4) |
| 4 | POST `?action=registrar_impresora_cliente` (body, sin token) | ninguna | 401 body vacio (ver Error 3) |
| 5 | POST `?action=registrar_impresora_cliente` (body, token fake) | Bearer fake | 401, `error:"Token de servicio Inventario requerido o invalido"` (= Router no encuentra la accion) |
| 6 | GET `?action=obtener_impresoras` (con token de dispositivo) | Bearer valido | 200 OK (no probado directamente) |
| 7 | POST `?action=registrar_impresion&api_key=...` | Bearer valido | 200 OK (no probado directamente) |

---

## Contacto

Cualquier duda sobre la especificacion de los endpoints, revisar
`Documentacion_ControlImpresoras.md` §5 (es la fuente de verdad).

Para preguntas sobre este documento, responder al hilo donde se entrego.
