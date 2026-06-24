# Como habilitar `registrar_impresora_cliente` en el PHP

## 1. Copiar el controller

El archivo `ImpresoraClienteController.php` (en la raiz de este repo)
implementa el endpoint. Copialo a tu servidor:

```
C:\xampp\htdocs\Inventario\ControlImpresoras\controllers\ImpresoraClienteController.php
```

## 2. Registrar la accion en el Router

Edita `core/Router.php` y agrega en la tabla de acciones:

```php
'registrar_impresora_cliente' => ['ImpresoraClienteController', 'registrar'],
```

(El formato exacto depende de como tu Router despacha: usualmente es
un array `[Clase, metodo]`.)

## 3. Verificar

Reinicia Apache (o lo que use XAMPP) y prueba con:

```bash
curl -X POST "https://puntoventatx.ddns.net/Inventario/ControlImpresoras/api.php?action=registrar_impresora_cliente" \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer <token_del_pc>" \
  -d '{"nombre":"HP Test","id_dispositivo":2}'
```

Debe devolver:

```json
{
  "success": true,
  "message": "Impresora registrada",
  "data": {
    "id_impresora": 7,
    "nombre": "HP Test",
    "api_key": "KEY-HP-TEST-XXXXXXXX",
    "existente": false,
    "activo": 1
  }
}
```

Segunda llamada con el mismo `nombre` debe devolver `existente: true`
y la misma `api_key`.

## 4. Re-ejecutar el cliente Go

Una vez que el endpoint funcione, en la PC:

```powershell
.\controlImpresoras_new.exe -bind -api-insecure
```

Las 10 impresoras Canon deberian aparecer con sus `api_key` y la
BD local `printer_api_keys` deberia tener 10 entradas.

## Comportamiento del endpoint

- Auth: `Authorization: Bearer <token>` valida contra
  `DispositivosPC.Token` (NO contra `TokensServicio`).
- El `id_dispositivo` del body es informativo; el del token es
  la verdad. Si no coincide -> 403.
- `nombre` es obligatorio y unico (es la clave del upsert).
- Si la impresora ya existe -> reutiliza `APIKey`, actualiza
  `Modelo`/`Ubicacion`/`MacAddress` si vienen en el body.
- Si esta en `Activo=0` -> la reactiva.
- `api_key` nueva tiene formato `KEY-<slug>-<rand6hex>`.
- No desactiva impresoras automaticamente (solo el operador puede
  hacerlo desde el Inventario).
