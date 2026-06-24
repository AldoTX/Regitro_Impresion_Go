// Package client implementa el cliente HTTP hacia la API PHP
// `https://puntoventatx.ddns.net/Inventario/ControlImpresoras/api.php`.
//
// Los endpoints usan el patron `?action=...` y autenticacion
// `Authorization: Bearer <token>` (devuelto por registrar_dispositivo)
// o `?api_key=<key>` (devuelto por registrar_impresora_cliente).
package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const defaultTimeout = 30 * time.Second

// Client es el cliente HTTP hacia la API de ControlImpresoras.
type Client struct {
	mu                sync.RWMutex
	BaseURL           string
	APIToken          string
	InsecureSkipVerify bool
	HTTPClient        *http.Client
	maxRetries        int
}

// NewClient crea un cliente con la URL base y token dados.
// Por defecto verifica el certificado TLS; pasar
// insecureSkipVerify=true solo cuando el servidor use un certificado
// auto-firmado o expirado (workaround).
func NewClient(baseURL, apiToken string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIToken:   apiToken,
		HTTPClient: &http.Client{Timeout: defaultTimeout},
		maxRetries: 3,
	}
}

// NewClientInsecure crea un cliente que NO verifica el certificado TLS.
// Usar solo como workaround temporal (ej. certificado expirado del
// servidor). Imprime una advertencia en logs.
func NewClientInsecure(baseURL, apiToken string) *Client {
	c := NewClient(baseURL, apiToken)
	c.InsecureSkipVerify = true
	c.HTTPClient.Transport = &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	log.Printf("ADVERTENCIA: verificacion TLS deshabilitada para %s. Usar solo como workaround temporal.", c.BaseURL)
	return c
}

// SetInsecureSkipVerify activa o desactiva la verificacion TLS en
// tiempo de ejecucion.
func (c *Client) SetInsecureSkipVerify(skip bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.InsecureSkipVerify = skip
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: defaultTimeout}
	}
	tr, ok := c.HTTPClient.Transport.(*http.Transport)
	if !ok || tr == nil {
		tr = &http.Transport{}
	}
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.InsecureSkipVerify = skip
	c.HTTPClient.Transport = tr
	if skip {
		log.Printf("ADVERTENCIA: verificacion TLS deshabilitada para %s. Usar solo como workaround temporal.", c.BaseURL)
	}
}

func (c *Client) SetBaseURL(u string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.BaseURL = strings.TrimRight(u, "/")
}

func (c *Client) SetAPIToken(t string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.APIToken = t
}

// SetMaxRetries ajusta el numero de reintentos para errores 5xx/red.
// Pensado principalmente para tests.
func (c *Client) SetMaxRetries(n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n < 1 {
		n = 1
	}
	c.maxRetries = n
}

// -------- Tipos del payload (alineados con la API PHP) --------

// RegistrarDispositivoRequest es el body de `?action=registrar_dispositivo`.
type RegistrarDispositivoRequest struct {
	NombrePC        string `json:"nombre_pc"`
	UsuarioSO       string `json:"usuario_so"`
	MacAddress      string `json:"mac_address,omitempty"`
	IPLocal         string `json:"ip_local,omitempty"`
	SistemaOperativo string `json:"sistema_operativo,omitempty"`
}

// Dispositivo es la respuesta del registro (o lookup).
type Dispositivo struct {
	IDDispositivo int    `json:"id_dispositivo"`
	Token         string `json:"token"`
	MacAddress    string `json:"mac_address"`
	Existente     bool   `json:"existente"`
}

// Impresora representa una impresora de la API.
type Impresora struct {
	IDImpresora int    `json:"id_impresora"`
	Nombre      string `json:"nombre"`
	Modelo      string `json:"modelo,omitempty"`
	Ubicacion   string `json:"ubicacion,omitempty"`
	IPLocal     string `json:"ip_local,omitempty"`
	MacAddress  string `json:"mac_address,omitempty"`
	APIKey      string `json:"api_key"`
	Activo      int    `json:"activo"`
	Existente   bool   `json:"existente,omitempty"`
}

// RegistrarImpresoraRequest es el body de `?action=registrar_impresora_cliente`.
type RegistrarImpresoraRequest struct {
	Nombre        string `json:"nombre"`
	MacAddress    string `json:"mac_address,omitempty"`
	Modelo        string `json:"modelo,omitempty"`
	Ubicacion     string `json:"ubicacion,omitempty"`
	IDDispositivo int    `json:"id_dispositivo"`
}

// ImpresionRequest es el body de `?action=registrar_impresion`.
type ImpresionRequest struct {
	CantidadCopias int    `json:"cantidad_copias"`
	TamBits        string `json:"tam_bits,omitempty"`
	TamImprescion  string `json:"tam_imprescion,omitempty"`
	TipoColorBN    string `json:"tipo_color_bn"`
}

// ImpresionResponse es la respuesta exitosa de registrar_impresion.
type ImpresionResponse struct {
	IDRegistro    int    `json:"id_registro"`
	IDDispositivo int    `json:"id_dispositivo"`
	IDImpresora   int    `json:"id_impresora"`
	Impresora     string `json:"impresora"`
	CantidadCopias int   `json:"cantidad_copias"`
	FechaRegistro string `json:"fecha_registro"`
}

// APIError es un error devuelto por la API con codigo HTTP y mensaje.
type APIError struct {
	StatusCode int
	Message    string
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
}

// -------- Respuesta generica (el PHP envuelve todo en {success,...}) --------

type apiResponse struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Error   string          `json:"error"`
}

func (r *apiResponse) unwrap(v interface{}) error {
	if !r.Success {
		msg := r.Message
		if msg == "" {
			msg = r.Error
		}
		return &APIError{StatusCode: 0, Message: msg}
	}
	if r.Data == nil || len(r.Data) == 0 || string(r.Data) == "null" {
		return nil
	}
	return json.Unmarshal(r.Data, v)
}

// -------- Endpoints --------

// Ping hace `GET ?action=ping`.
func (c *Client) Ping(ctx context.Context) error {
	u, err := c.buildURL("ping", nil, "")
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	return c.do(req, nil)
}

// RegistrarDispositivo hace `POST ?action=registrar_dispositivo` y
// devuelve el dispositivo creado (o el existente si la MAC coincide).
func (c *Client) RegistrarDispositivo(ctx context.Context, req RegistrarDispositivoRequest) (*Dispositivo, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal registrar_dispositivo: %w", err)
	}
	u, err := c.buildURL("registrar_dispositivo", nil, "")
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	var out Dispositivo
	if err := c.do(httpReq, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ObtenerImpresoras hace `GET ?action=obtener_impresoras` (requiere
// `Authorization: Bearer <token>`).
func (c *Client) ObtenerImpresoras(ctx context.Context) ([]Impresora, error) {
	u, err := c.buildURL("obtener_impresoras", nil, "")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	var out []Impresora
	if err := c.do(req, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RegistrarImpresoraCliente hace `POST ?action=registrar_impresora_cliente`.
// El servidor hace upsert por `nombre`: si ya existe devuelve la misma
// `api_key` (no duplica).
func (c *Client) RegistrarImpresoraCliente(ctx context.Context, req RegistrarImpresoraRequest) (*Impresora, error) {
	if req.IDDispositivo == 0 {
		return nil, fmt.Errorf("id_dispositivo es obligatorio")
	}
	if strings.TrimSpace(req.Nombre) == "" {
		return nil, fmt.Errorf("nombre es obligatorio")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal registrar_impresora_cliente: %w", err)
	}
	u, err := c.buildURL("registrar_impresora_cliente", nil, "")
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	var out Impresora
	if err := c.do(httpReq, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RegistrarImpresion hace `POST ?action=registrar_impresion&api_key=<key>`.
// Reintenta hasta `maxRetries` veces con backoff lineal; en caso de
// fallo definitivo devuelve el ultimo error.
func (c *Client) RegistrarImpresion(ctx context.Context, apiKey string, req ImpresionRequest) (*ImpresionResponse, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("api_key vacia")
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal registrar_impresion: %w", err)
	}

	var lastErr error
	for attempt := 1; attempt <= c.maxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		u, err := c.buildURL("registrar_impresion", nil, apiKey)
		if err != nil {
			return nil, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")

		var out ImpresionResponse
		err = c.do(httpReq, &out)
		if err == nil {
			return &out, nil
		}
		lastErr = err
		if apiErr, ok := err.(*APIError); ok && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
			// 4xx no se reintenta
			return nil, err
		}
		log.Printf("API: registrar_impresion intento %d/%d fallo: %v", attempt, c.maxRetries, err)
		if attempt < c.maxRetries {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
	}
	return nil, lastErr
}

// -------- Helpers internos --------

func (c *Client) buildURL(action string, query url.Values, apiKey string) (string, error) {
	c.mu.RLock()
	base := c.BaseURL
	c.mu.RUnlock()
	if base == "" {
		return "", fmt.Errorf("base URL no configurada")
	}
	q := url.Values{}
	q.Set("action", action)
	if apiKey != "" {
		q.Set("api_key", apiKey)
	}
	for k, vs := range query {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	return base + "?" + q.Encode(), nil
}

func (c *Client) do(req *http.Request, out interface{}) error {
	c.mu.RLock()
	token := c.APIToken
	httpClient := c.HTTPClient
	c.mu.RUnlock()

	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request HTTP: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("leer respuesta: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{
			StatusCode: resp.StatusCode,
			Message:    extractErrorMessage(bodyBytes),
			Body:       string(bodyBytes),
		}
	}

	// Si out es nil, solo verificar status.
	if out == nil {
		return nil
	}

	// Si el PHP responde con un objeto {success, data, ...} lo respetamos.
	bodyStr := strings.TrimSpace(string(bodyBytes))
	if strings.HasPrefix(bodyStr, "{") {
		var wrapper apiResponse
		if err := json.Unmarshal(bodyBytes, &wrapper); err == nil &&
			(wrapper.Success || wrapper.Message != "" || wrapper.Error != "" || len(wrapper.Data) > 0) {
			return wrapper.unwrap(out)
		}
	}

	// Si el PHP devuelve un array directo (como en obtener_impresoras).
	if err := json.Unmarshal(bodyBytes, out); err != nil {
		return fmt.Errorf("decodificar respuesta: %w (body: %s)", err, truncate(string(bodyBytes), 200))
	}
	return nil
}

func extractErrorMessage(b []byte) string {
	var wrapper apiResponse
	if err := json.Unmarshal(b, &wrapper); err == nil {
		if wrapper.Message != "" {
			return wrapper.Message
		}
		if wrapper.Error != "" {
			return wrapper.Error
		}
	}
	return truncate(string(b), 200)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
