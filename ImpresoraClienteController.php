<?php
/**
 * ImpresoraClienteController.php
 *
 * Endpoint para que las PCs clientes (autenticadas con su token de
 * dispositivo) registren impresoras que detectan localmente. Hace
 * upsert por nombre: si la impresora ya existe en la tabla Impresoras,
 * devuelve la misma APIKey sin crear duplicado.
 *
 * Accion: ?action=registrar_impresora_cliente
 * Auth:   Authorization: Bearer <token_del_pc>
 * Body:   {nombre, mac_address?, modelo?, ubicacion?, id_dispositivo}
 *
 * Colocar en:  controllers/ImpresoraClienteController.php
 * Registrar en core/Router.php -> tabla de acciones.
 */

require_once __DIR__ . '/../auth/AuthService.php';
require_once __DIR__ . '/../core/Response.php';
require_once __DIR__ . '/../models/Impresora.php';

class ImpresoraClienteController
{
    /**
     * POST ?action=registrar_impresora_cliente
     * Auth: Bearer <token_del_pc> (de DispositivosPC.Token, NO de TokensServicio).
     */
    public static function registrar($pdo)
    {
        // 1) Autenticacion por token de dispositivo
        $headers = self::getAuthHeaders();
        $token   = self::extractBearer($headers);
        if ($token === null || $token === '') {
            return Response::error('Token de dispositivo requerido', 401);
        }

        $stmt = $pdo->prepare(
            'SELECT ID_Dispositivo, Activo FROM DispositivosPC WHERE Token = ? LIMIT 1'
        );
        $stmt->execute([$token]);
        $disp = $stmt->fetch(PDO::FETCH_ASSOC);
        if (!$disp) {
            return Response::error('Token de dispositivo invalido', 401);
        }
        if ((int)$disp['Activo'] !== 1) {
            return Response::error('Dispositivo deshabilitado', 403);
        }
        $idDispositivo = (int)$disp['ID_Dispositivo'];

        // 2) Validar body
        $body = json_decode(file_get_contents('php://input'), true);
        if (!is_array($body)) {
            return Response::error('JSON invalido', 400);
        }

        $nombre = isset($body['nombre']) ? trim((string)$body['nombre']) : '';
        if ($nombre === '') {
            return Response::error('nombre es obligatorio', 400);
        }
        if (strlen($nombre) > 100) {
            return Response::error('nombre demasiado largo (max 100)', 400);
        }

        $macAddress = isset($body['mac_address']) ? trim((string)$body['mac_address']) : null;
        $modelo     = isset($body['modelo']) ? trim((string)$body['modelo']) : null;
        $ubicacion  = isset($body['ubicacion']) ? trim((string)$body['ubicacion']) : null;

        // id_dispositivo del body es OPCIONAL; el del token es la fuente
        // de verdad. Si viene en el body debe coincidir.
        $bodyIdDisp = isset($body['id_dispositivo']) ? (int)$body['id_dispositivo'] : 0;
        if ($bodyIdDisp !== 0 && $bodyIdDisp !== $idDispositivo) {
            return Response::error('id_dispositivo no coincide con el token', 403);
        }

        // 3) Upsert por nombre
        $stmt = $pdo->prepare('SELECT ID_Impresora, APIKey, Activo FROM Impresoras WHERE Nombre = ? LIMIT 1');
        $stmt->execute([$nombre]);
        $existing = $stmt->fetch(PDO::FETCH_ASSOC);

        if ($existing) {
            // Reusar; opcionalmente actualizar modelo/ubicacion si vienen
            $updates = [];
            $params  = [];
            if ($modelo !== null && $modelo !== '') {
                $updates[] = 'Modelo = ?';
                $params[]  = $modelo;
            }
            if ($ubicacion !== null && $ubicacion !== '') {
                $updates[] = 'Ubicacion = ?';
                $params[]  = $ubicacion;
            }
            if ($macAddress !== null && $macAddress !== '' && self::isValidMac($macAddress)) {
                $updates[] = 'MacAddress = ?';
                $params[]  = strtoupper($macAddress);
            }
            if (!empty($updates)) {
                $params[] = (int)$existing['ID_Impresora'];
                $sql = 'UPDATE Impresoras SET ' . implode(', ', $updates) . ' WHERE ID_Impresora = ?';
                $upd = $pdo->prepare($sql);
                $upd->execute($params);
            }
            // Reactivar si estaba en 0
            if ((int)$existing['Activo'] !== 1) {
                $act = $pdo->prepare('UPDATE Impresoras SET Activo = 1 WHERE ID_Impresora = ?');
                $act->execute([(int)$existing['ID_Impresora']]);
            }

            return Response::success('Impresora existente reutilizada', [
                'id_impresora' => (int)$existing['ID_Impresora'],
                'nombre'       => $nombre,
                'api_key'      => $existing['APIKey'],
                'existente'    => true,
                'activo'       => 1,
            ]);
        }

        // 4) Crear nueva
        $apiKey = self::generarAPIKey($nombre);
        $ins = $pdo->prepare('
            INSERT INTO Impresoras (Nombre, Modelo, Ubicacion, MacAddress, APIKey, Activo)
            VALUES (?, ?, ?, ?, ?, 1)
        ');
        $ins->execute([
            $nombre,
            $modelo,
            $ubicacion,
            ($macAddress && self::isValidMac($macAddress)) ? strtoupper($macAddress) : null,
            $apiKey,
        ]);
        $idImpresora = (int)$pdo->lastInsertId();

        return Response::success('Impresora registrada', [
            'id_impresora' => $idImpresora,
            'nombre'       => $nombre,
            'api_key'      => $apiKey,
            'existente'    => false,
            'activo'       => 1,
        ]);
    }

    // -------- helpers --------

    private static function getAuthHeaders()
    {
        if (function_exists('getallheaders')) {
            return getallheaders();
        }
        $headers = [];
        foreach ($_SERVER as $k => $v) {
            if (strpos($k, 'HTTP_') === 0) {
                $name = str_replace('_', '-', substr($k, 5));
                $headers[$name] = $v;
            }
        }
        if (isset($_SERVER['PHP_AUTH_USER'])) {
            $headers['AUTHORIZATION'] = 'Basic ' . base64_encode(
                $_SERVER['PHP_AUTH_USER'] . ':' . ($_SERVER['PHP_AUTH_PW'] ?? '')
            );
        }
        return $headers;
    }

    private static function extractBearer(array $headers)
    {
        $candidates = ['Authorization', 'AUTHORIZATION', 'authorization', 'Http_Authorization'];
        foreach ($candidates as $k) {
            if (isset($headers[$k]) && stripos($headers[$k], 'Bearer ') === 0) {
                return trim(substr($headers[$k], 7));
            }
        }
        return null;
    }

    private static function isValidMac($mac)
    {
        return (bool)preg_match('/^[0-9A-Fa-f]{2}([:-][0-9A-Fa-f]{2}){5}$/', $mac);
    }

    private static function generarAPIKey($nombre)
    {
        $slug = strtoupper(preg_replace('/[^A-Z0-9]+/i', '-', $nombre));
        $slug = trim($slug, '-');
        if (strlen($slug) > 20) {
            $slug = substr($slug, 0, 20);
        }
        return 'KEY-' . $slug . '-' . strtoupper(bin2hex(random_bytes(4)));
    }
}
