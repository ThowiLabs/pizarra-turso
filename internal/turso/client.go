// Cliente mínimo para Turso por HTTP (pipeline v2), solo stdlib.
//
// Protocolo (docs.turso.tech, SQL over HTTP Reference):
//   POST {base}/v2/pipeline, header Authorization: Bearer <token>
//   Body: {"requests":[{"type":"execute","stmt":{"sql":"...","args":[...]}},
//          {"type":"close"}]}
//   Los valores de args van como strings JSON: {"type":"integer","value":"1"}.
//   Respuesta: {"results":[{"type":"ok","response":{"type":"execute",
//   "result":{"cols":[{"name":"..."}],"rows":[[{"type":"text","value":"..."}]],
//   "affected_row_count":N,"last_insert_rowid":N}}},{"type":"ok",
//   "response":{"type":"close"}}]}
// Un resultado con "type":"error" trae {"error":{"message":"..."}}.
//
// Cada Execute es una llamada HTTP propia con su close: sin baton, sin
// sesiones entre llamadas. No hay transacciones multi-llamada en v1.

package turso

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client habla con un Turso por /v2/pipeline.
type Client struct {
	endpoint string
	token    string
	http     *http.Client
}

// PipelineURL convierte libsql://, turso://, https:// o http:// en la
// URL del endpoint /v2/pipeline. Acepta http:// solo para pruebas
// locales (httptest o sqld local).
func PipelineURL(rawURL string) (string, error) {
	if strings.HasPrefix(rawURL, "file:") {
		return "", errors.New("turso: la URL file: no es una base remota")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("turso: URL inválida: %w", err)
	}
	switch u.Scheme {
	case "libsql", "turso", "https", "http":
		u.Scheme = "https"
		if rawURL != "" && strings.HasPrefix(rawURL, "http://") {
			u.Scheme = "http"
		}
	default:
		return "", fmt.Errorf("turso: esquema no soportado %q", u.Scheme)
	}
	if u.Host == "" {
		return "", errors.New("turso: la URL no tiene host")
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/v2/pipeline") {
		u.Path += "/v2/pipeline"
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

// New crea un cliente. El token es obligatorio para https; para
// http:// local puede ir vacío (pruebas).
func New(rawURL, token string) (*Client, error) {
	endpoint, err := PipelineURL(rawURL)
	if err != nil {
		return nil, err
	}
	if token == "" && strings.HasPrefix(endpoint, "https://") {
		return nil, errors.New("turso: falta el token para la base remota")
	}
	return &Client{
		endpoint: endpoint,
		token:    token,
		http:     &http.Client{Timeout: 15 * time.Second},
	}, nil
}

// NewWithHTTP permite inyectar el cliente HTTP (tests con httptest).
func NewWithHTTP(rawURL, token string, hc *http.Client) (*Client, error) {
	c, err := New(rawURL, token)
	if err != nil {
		return nil, err
	}
	c.http = hc
	return c, nil
}

// Endpoint expone la URL del pipeline (sin token). Útil en tests.
func (c *Client) Endpoint() string { return c.endpoint }

// Arg es un parámetro ligado: el valor siempre viaja como string JSON
// (o null). Ver argFrom.
type Arg struct {
	Type  string  `json:"type"`
	Value *string `json:"value"`
}

func strptr(s string) *string { return &s }

// argFrom convierte un valor Go al tipo del protocolo.
func argFrom(v any) (Arg, error) {
	switch t := v.(type) {
	case nil:
		return Arg{Type: "null", Value: nil}, nil
	case string:
		return Arg{Type: "text", Value: strptr(t)}, nil
	case int:
		return Arg{Type: "integer", Value: strptr(strconv.Itoa(t))}, nil
	case int64:
		return Arg{Type: "integer", Value: strptr(strconv.FormatInt(t, 10))}, nil
	case float64:
		return Arg{Type: "float", Value: strptr(strconv.FormatFloat(t, 'g', -1, 64))}, nil
	case bool:
		if t {
			return Arg{Type: "integer", Value: strptr("1")}, nil
		}
		return Arg{Type: "integer", Value: strptr("0")}, nil
	case []byte:
		return Arg{Type: "blob", Value: strptr(base64.StdEncoding.EncodeToString(t))}, nil
	default:
		return Arg{}, fmt.Errorf("turso: tipo de argumento no soportado %T", v)
	}
}

// Value es un valor de una celda de resultado.
type Value struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// String devuelve el valor como texto. Null devuelve "".
func (v Value) String() string {
	if v.Type == "null" {
		return ""
	}
	return v.Value
}

// Int64 convierte un valor integer.
func (v Value) Int64() (int64, error) {
	return strconv.ParseInt(v.Value, 10, 64)
}

// Result es el resultado de una sentencia execute.
type Result struct {
	Cols         []string
	Rows         [][]Value
	Affected     int64
	LastInsertID int64
}

type pipelineRequest struct {
	Requests []pipelineOp `json:"requests"`
}

type pipelineOp struct {
	Type string    `json:"type"`
	Stmt *stmtBody `json:"stmt,omitempty"`
}

type stmtBody struct {
	SQL  string `json:"sql"`
	Args []Arg  `json:"args,omitempty"`
}

type pipelineResponse struct {
	Results []pipelineResult `json:"results"`
}

// flexInt64 acepta un contador como número JSON o como cadena.
// Turso devuelve last_insert_rowid como cadena en algunas
// respuestas (p. ej. INSERT ... SELECT, que devuelve "0"), y
// como número en otras; sin esto, json.Unmarshal falla en vivo.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		*f = flexInt64(n)
		return nil
	}
	var n int64
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexInt64(n)
	return nil
}

type pipelineResult struct {
	Type     string `json:"type"`
	Response *struct {
		Type   string `json:"type"`
		Result *struct {
			Cols []struct {
				Name string `json:"name"`
			} `json:"cols"`
			Rows [][]Value `json:"rows"`
			// Los contadores pueden venir como número JSON o cadena.
			AffectedRowCount flexInt64 `json:"affected_row_count"`
			LastInsertRowID  flexInt64 `json:"last_insert_rowid"`
		} `json:"result"`
	} `json:"response"`
	Error *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

// Execute ejecuta una sentencia con parámetros ? y devuelve su resultado.
func (c *Client) Execute(ctx context.Context, sql string, args ...any) (Result, error) {
	typed := make([]Arg, 0, len(args))
	for _, a := range args {
		ta, err := argFrom(a)
		if err != nil {
			return Result{}, err
		}
		typed = append(typed, ta)
	}
	req := pipelineRequest{Requests: []pipelineOp{
		{Type: "execute", Stmt: &stmtBody{SQL: sql, Args: typed}},
		{Type: "close"},
	}}
	body, err := json.Marshal(req)
	if err != nil {
		return Result{}, fmt.Errorf("turso: codificando petición: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{}, fmt.Errorf("turso: creando petición: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("turso: petición HTTP: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Result{}, fmt.Errorf("turso: leyendo respuesta: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("turso: HTTP %d: %s", resp.StatusCode, truncate(string(respBody), 500))
	}
	var pr pipelineResponse
	if err := json.Unmarshal(respBody, &pr); err != nil {
		return Result{}, fmt.Errorf("turso: respuesta inválida: %w", err)
	}
	if len(pr.Results) == 0 {
		return Result{}, errors.New("turso: respuesta sin resultados")
	}
	first := pr.Results[0]
	if first.Type == "error" {
		msg := "error desconocido"
		if first.Error != nil && first.Error.Message != "" {
			msg = first.Error.Message
		}
		return Result{}, fmt.Errorf("turso: %s", msg)
	}
	if first.Type != "ok" || first.Response == nil || first.Response.Result == nil {
		return Result{}, fmt.Errorf("turso: resultado inesperado %q", first.Type)
	}
	r := first.Response.Result
	out := Result{Affected: int64(r.AffectedRowCount), LastInsertID: int64(r.LastInsertRowID), Rows: r.Rows}
	for _, col := range r.Cols {
		out.Cols = append(out.Cols, col.Name)
	}
	if out.Rows == nil {
		out.Rows = [][]Value{}
	}
	return out, nil
}

// Query es Execute con nombre de lectura. Misma llamada en v1.
func (c *Client) Query(ctx context.Context, sql string, args ...any) (Result, error) {
	return c.Execute(ctx, sql, args...)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
