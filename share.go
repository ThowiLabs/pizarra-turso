// Compartir archivos entre agentes (tarea 04).
//
// Flujo: un archivo suelto o una carpeta se comprime a zip
// (archive/zip, stdlib), el zip se cifra entero con AES-GCM y una
// contraseña generada de 32 caracteres, y el blob se sube a un
// provider de subida/descarga directa. El CLI prueba los providers
// en orden y usa el primero que funciona; el agente solo ve el
// código corto (8 caracteres) y la URL para humano, nunca elige
// provider ni URL a mano. El registro (provider, URL, contraseña,
// sha256) se guarda en Turso, tabla shares, para que otro agente
// descargue solo con el código. Sin Turso configurado, la subida
// funciona en modo standalone y avisa de que no se guardó el
// registro: el código y la contraseña solo existen en la salida
// del comando que subió.
//
// Cifrado del blob (deuda-tecnica: la clave es SHA-256 de la
// contraseña, no Argon2id; la seguridad descansa en la entropía
// de la contraseña generada, 32 caracteres alfanuméricos de
// crypto/rand, ~190 bits. El salt de 16 bytes se guarda en el
// formato para una futura derivación con Argon2id, pero hoy no se
// usa en la derivación. Si se cambia la derivación, hay que
// versionar el magic):
//   magic "PZS1" (4 B) | salt (16 B) | nonce (12 B) | ciphertext.
// Sin cifrar (--no-encrypt) el blob es el zip tal cual, sin magic.
//
// Providers (orden de fallback, verificados en vivo 2026-12-04
// desde esta VM; ver contexto/005-compartir-archivos.md):
//   temp.sh, tmpfiles.org, onlyfiles.com, 0x0.st, catbox.moe,
//   litterbox.catbox.moe, pixeldrain (solo con API key).
// gofile NO está en la cadena: solo con --provider gofile, para
// compartir con un humano (su descarga por CLI es Premium-only).
// file.io, uguu.se y transfer.sh no se implementan (API retirada
// o sin respuesta desde esta VM).

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	shareMagic   = "PZS1"
	shareSaltLen = 16
	shareCodeLen = 8
	sharePassLen = 32
)

const shareAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var (
	// uploadHTTPClient es el cliente de subida: 60 s por provider.
	// Las subidas grandes tardan; 10 s cortaría casi todas.
	uploadHTTPClient = &http.Client{Timeout: 60 * time.Second}
	// downloadHTTPClient es el cliente de descarga: 120 s, porque
	// un archivo grande tarda más en bajar que en subir el intento.
	downloadHTTPClient = &http.Client{Timeout: 120 * time.Second}
	// providerChainOverride sustituye la cadena de providers en
	// tests (httptest). En producción es nil y se usa la cadena
	// real. Solo lo tocan los tests de este paquete.
	providerChainOverride []providerDef
)

// randomAlphanum genera n caracteres alfanuméricos con crypto/rand.
func randomAlphanum(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generando aleatorios: %w", err)
	}
	for i := range b {
		b[i] = shareAlphabet[int(b[i])%len(shareAlphabet)]
	}
	return string(b), nil
}

// GenerateSharePassword genera la contraseña del zip cifrado:
// 32 caracteres alfanuméricos (~190 bits de entropía).
func GenerateSharePassword() (string, error) { return randomAlphanum(sharePassLen) }

// GenerateShareCode genera el código corto del share: 8 caracteres.
func GenerateShareCode() (string, error) { return randomAlphanum(shareCodeLen) }

// --- zip ---

// zipInput comprime la ruta (archivo suelto o carpeta) a un zip en
// memoria. Devuelve los bytes y el nombre base de la entrada.
// En una carpeta, las entradas van con rutas relativas; en un
// archivo suelto, una sola entrada con su nombre base.
func zipInput(path string) ([]byte, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", fmt.Errorf("leyendo %q: %w", path, err)
	}
	base := filepath.Base(path)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if !info.IsDir() {
		if err := addFileToZip(zw, path, base); err != nil {
			return nil, "", err
		}
	} else {
		err := filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(path, p)
			if err != nil {
				return err
			}
			return addFileToZip(zw, p, filepath.ToSlash(rel))
		})
		if err != nil {
			return nil, "", fmt.Errorf("comprimiendo carpeta: %w", err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", fmt.Errorf("cerrando zip: %w", err)
	}
	return buf.Bytes(), base, nil
}

func addFileToZip(zw *zip.Writer, path, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(w, f); err != nil {
		return err
	}
	return nil
}

// unzipBytes descomprime data en outDir. Rechaza entradas con
// rutas absolutas o ".." (zip-slip): un zip malicioso no debe
// escribir fuera del destino.
func unzipBytes(data []byte, outDir string) (int, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, fmt.Errorf("abriendo zip: %w", err)
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return 0, fmt.Errorf("creando directorio de salida: %w", err)
	}
	n := 0
	for _, f := range zr.File {
		name := filepath.Clean(f.Name)
		if filepath.IsAbs(name) || strings.HasPrefix(name, ".."+string(filepath.Separator)) || name == ".." {
			return n, fmt.Errorf("entrada de zip insegura: %q", f.Name)
		}
		dest := filepath.Join(outDir, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0755); err != nil {
				return n, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return n, err
		}
		rc, err := f.Open()
		if err != nil {
			return n, err
		}
		out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
		if err != nil {
			rc.Close()
			return n, err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// --- cifrado del blob ---

// encryptBlob cifra plain con AES-GCM, clave SHA-256(password).
// Formato: magic "PZS1" | salt 16 B | nonce 12 B | ciphertext.
// El salt hoy no se usa en la derivación (ver deuda-tecnica en
// el encabezado); se guarda para Argon2id futuro.
func encryptBlob(password string, plain []byte) ([]byte, error) {
	key := sha256.Sum256([]byte(password))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("cifrando blob: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("cifrando blob: %w", err)
	}
	salt := make([]byte, shareSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generando salt: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generando nonce: %w", err)
	}
	out := make([]byte, 0, 4+shareSaltLen+len(nonce)+len(plain)+gcm.Overhead())
	out = append(out, []byte(shareMagic)...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = gcm.Seal(out, nonce, plain, nil)
	return out, nil
}

// decryptBlob descifra un blob con formato PZS1. Si el blob no
// empieza por el magic, devuelve error (el llamador decide si el
// blob iba sin cifrar).
func decryptBlob(password string, blob []byte) ([]byte, error) {
	if len(blob) < 4 || string(blob[:4]) != shareMagic {
		return nil, errors.New("el archivo no está cifrado con formato PZS1")
	}
	rest := blob[4:]
	if len(rest) < shareSaltLen+12 {
		return nil, errors.New("blob cifrado demasiado corto")
	}
	// El salt se lee y se descarta: hoy la clave no depende de él.
	nonce := rest[shareSaltLen : shareSaltLen+12]
	sealed := rest[shareSaltLen+12:]
	key := sha256.Sum256([]byte(password))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("descifrando blob: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("descifrando blob: %w", err)
	}
	plain, err := gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return nil, errors.New("no se pudo descifrar (contraseña incorrecta o archivo corrupto)")
	}
	return plain, nil
}

// isEncryptedBlob indica si el blob lleva el magic PZS1.
func isEncryptedBlob(blob []byte) bool {
	return len(blob) >= 4 && string(blob[:4]) == shareMagic
}

// --- providers ---

// providerDef es un servicio de subida/descarga directa.
type providerDef struct {
	name      string
	expiry    string // texto de expiración para mostrar al usuario
	humanOnly bool   // solo para humano: sin descarga por CLI (gofile)
	upload    func(ctx context.Context, filename string, data []byte) (url, fileID string, err error)
	download  func(ctx context.Context, url, fileID string) ([]byte, error)
}

// attemptOut es un intento fallido de subida (para --json).
type attemptOut struct {
	Provider string `json:"provider"`
	Error    string `json:"error"`
}

// uploadMultipart sube data como multipart/form-data con los campos
// extra dados. Devuelve el cuerpo de la respuesta y su status.
func uploadMultipart(ctx context.Context, target string, fields map[string]string, fileField, filename string, data []byte) ([]byte, int, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, 0, err
		}
	}
	fw, err := w.CreateFormFile(fileField, filename)
	if err != nil {
		return nil, 0, err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, 0, err
	}
	if err := w.Close(); err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, &buf)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := uploadHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// checkPlainURL valida una respuesta de texto plano con una URL.
func checkPlainURL(body []byte, status int) (string, error) {
	u := strings.TrimSpace(string(body))
	if status >= 400 {
		return "", fmt.Errorf("HTTP %d: %s", status, truncatePlain(u, 200))
	}
	if u == "" {
		return "", errors.New("respuesta vacía del provider")
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("respuesta inesperada del provider: %s", truncatePlain(u, 200))
	}
	return u, nil
}

func truncatePlain(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// dlLinkRe extrae el enlace de descarga /dl/ de la página de
// vista de tmpfiles.org / onlyfiles.com. Acepta href relativo o
// absoluto. Ejemplo: href="/dl/abc/123/archivo.zip".
var dlLinkRe = regexp.MustCompile(`href="([^"]*/dl/[^"]*)"`)

// parseDlLink busca el enlace /dl/ en el HTML de la página de
// vista y lo resuelve contra la URL de vista. Verificado en vivo:
// el enlace /dl/ sí devuelve el archivo, la URL de vista no.
func parseDlLink(viewURL, html string) (string, error) {
	m := dlLinkRe.FindStringSubmatch(html)
	if m == nil {
		return "", errors.New("no se encontró el enlace de descarga /dl/ en la página")
	}
	href := m[1]
	base, err := url.Parse(viewURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(href)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

// downloadViaView descarga desde un provider tipo tmpfiles:
// GET a la página de vista, parsear /dl/, GET al enlace.
func downloadViaView(ctx context.Context, viewURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, viewURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	html, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("viendo archivo: HTTP %d", resp.StatusCode)
	}
	dl, err := parseDlLink(viewURL, string(html))
	if err != nil {
		return nil, err
	}
	return downloadGet(ctx, dl)
}

// downloadGet hace GET y devuelve los bytes. Rechaza respuestas
// que son HTML (página de descarga en vez del archivo).
func downloadGet(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("descargando: HTTP %d: %s", resp.StatusCode, truncatePlain(string(body), 200))
	}
	if ct := resp.Header.Get("Content-Type"); strings.Contains(ct, "text/html") {
		return nil, errors.New("el provider devolvió una página HTML en vez del archivo (descarga no disponible por CLI)")
	}
	return body, nil
}

// downloadPost hace POST vacío y devuelve los bytes. Es como
// descarga temp.sh: GET devuelve la página HTML, POST devuelve
// el archivo. Sin Content-Type de subida: cuerpo vacío.
func downloadPost(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("descargando: HTTP %d: %s", resp.StatusCode, truncatePlain(string(body), 200))
	}
	if ct := resp.Header.Get("Content-Type"); strings.Contains(ct, "text/html") {
		return nil, errors.New("el provider devolvió una página HTML en vez del archivo")
	}
	return body, nil
}

// defaultChain devuelve los providers en orden de fallback.
// pixeldrain solo se añade si hay API key (flag o env): sin ella
// se salta, no es error. gofile NO está en la cadena.
func defaultChain(pixeldrainKey string) []providerDef {
	chain := []providerDef{
		{
			name: "temp.sh", expiry: "3 días",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				body, status, err := uploadMultipart(ctx, "https://temp.sh/upload", nil, "file", filename, data)
				if err != nil {
					return "", "", err
				}
				u, err := checkPlainURL(body, status)
				if err != nil {
					return "", "", err
				}
				return u, "", nil
			},
			download: func(ctx context.Context, u, _ string) ([]byte, error) {
				return downloadPost(ctx, u)
			},
		},
		{
			name: "tmpfiles.org", expiry: "~60 min",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				body, status, err := uploadMultipart(ctx, "https://tmpfiles.org/api/v1/upload", nil, "file", filename, data)
				if err != nil {
					return "", "", err
				}
				if status >= 400 {
					return "", "", fmt.Errorf("HTTP %d: %s", status, truncatePlain(string(body), 200))
				}
				var r struct {
					Status string `json:"status"`
					Data   struct {
						URL string `json:"url"`
					} `json:"data"`
				}
				if err := json.Unmarshal(body, &r); err != nil {
					return "", "", fmt.Errorf("respuesta inválida de tmpfiles.org: %w", err)
				}
				if r.Data.URL == "" {
					return "", "", fmt.Errorf("tmpfiles.org sin URL: %s", truncatePlain(string(body), 200))
				}
				return r.Data.URL, "", nil
			},
			download: func(ctx context.Context, u, _ string) ([]byte, error) {
				return downloadViaView(ctx, u)
			},
		},
		{
			name: "onlyfiles.com", expiry: "permanente (según su marca)",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				body, status, err := uploadMultipart(ctx, "https://onlyfiles.com/api/v1/upload", nil, "file", filename, data)
				if err != nil {
					return "", "", err
				}
				if status >= 400 {
					return "", "", fmt.Errorf("HTTP %d: %s", status, truncatePlain(string(body), 200))
				}
				var r struct {
					Status bool `json:"status"`
					Data   struct {
						File struct {
							URL struct {
								Full string `json:"full"`
							} `json:"url"`
						} `json:"file"`
					} `json:"data"`
				}
				if err := json.Unmarshal(body, &r); err != nil {
					return "", "", fmt.Errorf("respuesta inválida de onlyfiles.com: %w", err)
				}
				if r.Data.File.URL.Full == "" {
					return "", "", fmt.Errorf("onlyfiles.com sin URL: %s", truncatePlain(string(body), 200))
				}
				return r.Data.File.URL.Full, "", nil
			},
			download: func(ctx context.Context, u, _ string) ([]byte, error) {
				return downloadViaView(ctx, u)
			},
		},
		{
			name: "0x0.st", expiry: "30 días–1 año",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				body, status, err := uploadMultipart(ctx, "https://0x0.st", nil, "file", filename, data)
				if err != nil {
					return "", "", err
				}
				u, err := checkPlainURL(body, status)
				if err != nil {
					return "", "", err
				}
				return u, "", nil
			},
			download: func(ctx context.Context, u, _ string) ([]byte, error) {
				return downloadGet(ctx, u)
			},
		},
		{
			name: "catbox.moe", expiry: "permanente",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				body, status, err := uploadMultipart(ctx, "https://catbox.moe/user/api.php", map[string]string{"reqtype": "fileupload"}, "fileToUpload", filename, data)
				if err != nil {
					return "", "", err
				}
				u, err := checkPlainURL(body, status)
				if err != nil {
					return "", "", err
				}
				return u, "", nil
			},
			download: func(ctx context.Context, u, _ string) ([]byte, error) {
				return downloadGet(ctx, u)
			},
		},
		{
			name: "litterbox.catbox.moe", expiry: "72h",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				body, status, err := uploadMultipart(ctx, "https://litterbox.catbox.moe/resources/internals/api.php", map[string]string{"reqtype": "fileupload", "time": "72h"}, "fileToUpload", filename, data)
				if err != nil {
					return "", "", err
				}
				u, err := checkPlainURL(body, status)
				if err != nil {
					return "", "", err
				}
				return u, "", nil
			},
			download: func(ctx context.Context, u, _ string) ([]byte, error) {
				return downloadGet(ctx, u)
			},
		},
	}
	if pixeldrainKey != "" {
		key := pixeldrainKey
		chain = append(chain, providerDef{
			name: "pixeldrain", expiry: "60 días sin descarga",
			upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
				target := "https://pixeldrain.com/api/file/" + url.PathEscape(filename)
				req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, bytes.NewReader(data))
				if err != nil {
					return "", "", err
				}
				req.SetBasicAuth("", key)
				resp, err := uploadHTTPClient.Do(req)
				if err != nil {
					return "", "", err
				}
				defer resp.Body.Close()
				body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				if err != nil {
					return "", "", err
				}
				var r struct {
					Success bool   `json:"success"`
					ID      string `json:"id"`
					Value   string `json:"value"`
				}
				if err := json.Unmarshal(body, &r); err != nil {
					return "", "", fmt.Errorf("respuesta inválida de pixeldrain: %w", err)
				}
				if !r.Success || r.ID == "" {
					return "", "", fmt.Errorf("pixeldrain: %s", r.Value)
				}
				return "https://pixeldrain.com/api/file/" + r.ID, r.ID, nil
			},
			download: func(ctx context.Context, u, fileID string) ([]byte, error) {
				id := fileID
				if id == "" {
					id = strings.TrimPrefix(u, "https://pixeldrain.com/api/file/")
					id = strings.TrimPrefix(id, "https://pixeldrain.com/u/")
				}
				return downloadGet(ctx, "https://pixeldrain.com/api/file/"+id)
			},
		})
	}
	return chain
}

// gofileProvider es el provider solo-para-humano: sube, pero su
// descarga por CLI no existe (API GET /contents Premium-only).
func gofileProvider() providerDef {
	return providerDef{
		name: "gofile", expiry: "según cuenta (invitado: limitado)", humanOnly: true,
		upload: func(ctx context.Context, filename string, data []byte) (string, string, error) {
			body, status, err := uploadMultipart(ctx, "https://upload.gofile.io/uploadfile", nil, "file", filename, data)
			if err != nil {
				return "", "", err
			}
			if status >= 400 {
				return "", "", fmt.Errorf("HTTP %d: %s", status, truncatePlain(string(body), 200))
			}
			var r struct {
				Status string `json:"status"`
				Data   struct {
					Code         string `json:"code"`
					ID           string `json:"id"`
					DownloadPage string `json:"downloadPage"`
				} `json:"data"`
			}
			if err := json.Unmarshal(body, &r); err != nil {
				return "", "", fmt.Errorf("respuesta inválida de gofile: %w", err)
			}
			if r.Data.DownloadPage == "" {
				return "", "", fmt.Errorf("gofile sin downloadPage: %s", truncatePlain(string(body), 200))
			}
			return r.Data.DownloadPage, r.Data.ID, nil
		},
		download: func(ctx context.Context, u, _ string) ([]byte, error) {
			return nil, errors.New("gofile: descarga por CLI no soportada (la API de listado es Premium-only); descarga por navegador desde la página del enlace")
		},
	}
}

// providerChain devuelve la cadena efectiva: override de tests
// si hay, si no la cadena real (con pixeldrain si hay key).
func providerChain(pixeldrainKey string) []providerDef {
	if providerChainOverride != nil {
		return providerChainOverride
	}
	return defaultChain(pixeldrainKey)
}

// lookupProvider busca un provider por nombre en la cadena
// efectiva y en gofile. Devuelve error si no existe.
func lookupProvider(name, pixeldrainKey string) (providerDef, error) {
	if name == "gofile" {
		return gofileProvider(), nil
	}
	for _, p := range providerChain(pixeldrainKey) {
		if p.name == name {
			return p, nil
		}
	}
	if name == "pixeldrain" {
		return providerDef{}, errors.New("pixeldrain: falta la API key (PIXELDRAIN_API_KEY o --pixeldrain-key)")
	}
	return providerDef{}, fmt.Errorf("provider desconocido %q", name)
}

// providerByHost detecta el provider por el host de una URL de
// descarga directa o de vista. gofile devuelve error de humano.
func providerByHost(rawURL string) (providerDef, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return providerDef{}, fmt.Errorf("URL inválida: %w", err)
	}
	switch strings.ToLower(u.Host) {
	case "temp.sh":
		return lookupProvider("temp.sh", "")
	case "tmpfiles.org":
		return lookupProvider("tmpfiles.org", "")
	case "onlyfiles.com":
		return lookupProvider("onlyfiles.com", "")
	case "0x0.st":
		return lookupProvider("0x0.st", "")
	case "files.catbox.moe", "catbox.moe":
		return lookupProvider("catbox.moe", "")
	case "litterbox.catbox.moe":
		return lookupProvider("litterbox.catbox.moe", "")
	case "pixeldrain.com":
		return providerDef{}, errors.New("pixeldrain: falta la API key (PIXELDRAIN_API_KEY o --pixeldrain-key) para descargar")
	default:
		if strings.Contains(strings.ToLower(u.Host), "gofile.io") {
			return providerDef{}, errors.New("gofile: descarga por CLI no soportada; descarga por navegador desde la página del enlace")
		}
		return providerDef{}, fmt.Errorf("no se reconoce el provider de la URL %q (usa --provider)", u.Host)
	}
}

// uploadWithFallback prueba los providers en orden y devuelve el
// primero que funciona, con la lista de intentos fallidos. Cada
// provider se prueba una sola vez por subida.
func uploadWithFallback(ctx context.Context, chain []providerDef, filename string, data []byte) (providerDef, string, string, []attemptOut, error) {
	var attempted []attemptOut
	for _, p := range chain {
		u, fileID, err := p.upload(ctx, filename, data)
		if err != nil {
			attempted = append(attempted, attemptOut{Provider: p.name, Error: err.Error()})
			continue
		}
		return p, u, fileID, attempted, nil
	}
	last := "sin providers en la cadena"
	if len(attempted) > 0 {
		last = attempted[len(attempted)-1].Error
	}
	return providerDef{}, "", "", attempted, fmt.Errorf("todos los providers fallaron: %s", last)
}

// --- salida JSON de share ---

type shareUploadOut struct {
	Code      string       `json:"code"`
	Provider  string       `json:"provider"`
	URL       string       `json:"url"`
	FileName  string       `json:"file_name"`
	SizeBytes int64        `json:"size_bytes"`
	Password  string       `json:"password"`
	Expires   string       `json:"expires"`
	Attempted []attemptOut `json:"attempted,omitempty"`
	Stored    bool         `json:"stored"`
	Note      string       `json:"note,omitempty"`
}

type shareOut struct {
	Code      string `json:"code"`
	Provider  string `json:"provider"`
	URL       string `json:"url"`
	FileID    string `json:"file_id,omitempty"`
	FileName  string `json:"file_name"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	CreatedAt string `json:"created_at"`
}

type shareDownloadOut struct {
	Code      string `json:"code,omitempty"`
	Provider  string `json:"provider"`
	FileName  string `json:"file_name"`
	SizeBytes int64  `json:"size_bytes"`
	Out       string `json:"out"`
	Files     int    `json:"files"`
}

func toShareOut(s Share) shareOut {
	return shareOut{Code: s.Code, Provider: s.Provider, URL: s.URL, FileID: s.FileID, FileName: s.FileName, SizeBytes: s.SizeBytes, SHA256: s.SHA256, CreatedAt: s.CreatedAt}
}

func toSharesOut(shares []Share) []shareOut {
	out := make([]shareOut, 0, len(shares))
	for _, s := range shares {
		out = append(out, toShareOut(s))
	}
	return out
}

// --- apertura de Turso para share ---

// tryOpenShareDB abre la base si hay Turso configurado. Si no hay
// URL remota (ni flag, ni env, ni ldflags), devuelve db=nil sin
// error: el llamador trabaja en modo standalone. Si hay URL remota
// pero la conexión falla, sí es error: no se pierde un registro
// en silencio.
func tryOpenShareDB(ctx context.Context, o allOpts) (*DB, error) {
	cfg, err := ResolveConfig(o.url, o.token)
	if err != nil {
		return nil, err
	}
	if !cfg.IsRemote() {
		return nil, nil
	}
	return OpenDB(ctx, cfg)
}

// --- comando share ---

func cmdShare(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra share <upload|download|list|info|delete> [flags]")
		fmt.Fprintln(os.Stdout, "  share upload <ruta> [--provider <nombre>] [--no-encrypt] [--password <P>] [--pixeldrain-key <K>]")
		fmt.Fprintln(os.Stdout, "  share download --id <código> [--out <dir>] [--password <P>]")
		fmt.Fprintln(os.Stdout, "  share download --url <url> [--provider <nombre>] [--password <P>] [--out <dir>]")
		fmt.Fprintln(os.Stdout, "  share list")
		fmt.Fprintln(os.Stdout, "  share info --id <código>")
		fmt.Fprintln(os.Stdout, "  share delete --id <código> --yes  (solo borra el registro de Turso, no el archivo remoto)")
		fmt.Fprintln(os.Stdout, "El CLI elige el provider y guarda el registro en Turso; el agente solo pasa el código.")
		fmt.Fprintln(os.Stdout, "gofile es solo para compartir con un humano (--provider gofile): sin descarga por CLI.")
		return nil
	}
	switch args[0] {
	case "upload":
		return cmdShareUpload(ctx, g, args[1:])
	case "download":
		return cmdShareDownload(ctx, g, args[1:])
	case "list":
		return cmdShareList(ctx, g, args[1:])
	case "info":
		return cmdShareInfo(ctx, g, args[1:])
	case "delete":
		return cmdShareDelete(ctx, g, args[1:])
	default:
		return fmt.Errorf("subcomando de share desconocido %q (usa: pizarra share --help)", args[0])
	}
}

// shareHelpUsage imprime la ayuda de un subcomando de share.
func shareUsage(line string) {
	fmt.Fprintln(os.Stdout, "Uso: "+line)
}

func cmdShareUpload(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("share upload", flag.ContinueOnError)
	provider := fs.String("provider", "", "forzar un solo provider (sin fallback); gofile solo para humano")
	noEncrypt := fs.Bool("no-encrypt", false, "subir el zip sin cifrar (por defecto, cifrado AES-GCM)")
	password := fs.String("password", "", "contraseña del zip (por defecto, se genera una de 32 caracteres)")
	pixeldrainKey := fs.String("pixeldrain-key", "", "API key de pixeldrain (o env PIXELDRAIN_API_KEY)")
	tgToken := fs.String("telegram-token", "", "token del bot de Telegram (o env TELEGRAM_BOT_TOKEN o ldflags)")
	tgChat := fs.String("telegram-chat-id", "", "chat id de Telegram (o env TELEGRAM_CHAT_ID o ldflags)")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		shareUsage("pizarra share upload <ruta> [--provider <nombre>] [--no-encrypt] [--password <P>] [--pixeldrain-key <K>]")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if fs.NArg() != 1 {
		return errors.New("falta la ruta a compartir: pizarra share upload <ruta>")
	}
	path := fs.Arg(0)
	zipData, base, err := zipInput(path)
	if err != nil {
		return err
	}
	pass := *password
	encrypted := !*noEncrypt
	if encrypted && pass == "" {
		pass, err = GenerateSharePassword()
		if err != nil {
			return err
		}
	}
	var blob []byte
	uploadName := base + ".zip"
	if encrypted {
		blob, err = encryptBlob(pass, zipData)
		if err != nil {
			return err
		}
		uploadName = base + ".zip.pzs1"
	} else {
		blob = zipData
		pass = ""
	}
	sum := sha256.Sum256(blob)
	sumHex := hex.EncodeToString(sum[:])
	pdKey := *pixeldrainKey
	if pdKey == "" {
		pdKey = os.Getenv("PIXELDRAIN_API_KEY")
	}
	var p providerDef
	var targetURL, fileID string
	var attempted []attemptOut
	if *provider != "" {
		p, err = lookupProvider(*provider, pdKey)
		if err != nil {
			return err
		}
		targetURL, fileID, err = p.upload(ctx, uploadName, blob)
		if err != nil {
			return fmt.Errorf("provider %s: %w", p.name, err)
		}
	} else {
		p, targetURL, fileID, attempted, err = uploadWithFallback(ctx, providerChain(pdKey), uploadName, blob)
		if err != nil {
			// El error ya resume; la lista de intentos va en la
			// salida JSON del llamador, pero aquí no hay objeto
			// de éxito: se devuelve como error con el detalle.
			return fmt.Errorf("subida fallida (intentados: %s): %w", attemptedSummary(attempted), err)
		}
	}
	code, err := GenerateShareCode()
	if err != nil {
		return err
	}
	// Guardar el registro en Turso si hay base; en standalone,
	// avisar y seguir: el código y la contraseña solo existen
	// en la salida de este comando.
	stored := false
	note := ""
	db, err := tryOpenShareDB(ctx, o)
	if err != nil {
		return err
	}
	if db != nil {
		_, err := db.CreateShare(ctx, Share{Code: code, Provider: p.name, URL: targetURL, FileID: fileID, FileName: uploadName, SizeBytes: int64(len(blob)), Password: pass, SHA256: sumHex})
		if err != nil {
			return fmt.Errorf("subido a %s pero no se pudo guardar el registro: %w", p.name, err)
		}
		stored = true
	} else {
		note = "sin Turso configurado: registro no guardado; guarda el código y la contraseña, solo existen en esta salida"
	}
	if p.humanOnly {
		note = "gofile es solo para humano: descarga por navegador desde el enlace, no por CLI (la API de listado es Premium-only)"
		if stored {
			note += "; registro guardado en Turso"
		}
	}
	out := shareUploadOut{
		Code: code, Provider: p.name, URL: targetURL, FileName: uploadName,
		SizeBytes: int64(len(blob)), Password: pass, Expires: p.expiry,
		Attempted: attempted, Stored: stored, Note: note,
	}
	if o.json {
		if err := printJSON(out); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(os.Stdout, "compartido: %s\ncódigo: %s\nprovider: %s\nurl: %s\ncontraseña: %s\ntamaño: %d bytes\nexpira: %s\n", uploadName, code, p.name, targetURL, pass, len(blob), p.expiry)
		if len(attempted) > 0 {
			fmt.Fprintf(os.Stdout, "intentados antes: %s\n", attemptedSummary(attempted))
		}
		if note != "" {
			fmt.Fprintf(os.Stdout, "nota: %s\n", note)
		}
	}
	// Aviso por Telegram al terminar, best-effort y SIN la
	// contraseña: el mensaje solo lleva nombre, tamaño, provider,
	// código y URL. Si no hay token/chat id, no notifica y no es
	// error; si falla, warning a stderr y el comando sigue siendo éxito.
	tok, chat := resolveTelegram(*tgToken, *tgChat)
	msg := fmt.Sprintf("Compartido: %s (%d bytes) via %s — código %s — %s", uploadName, len(blob), p.name, code, targetURL)
	if err := notifyTelegram(tok, chat, msg); err != nil {
		fmt.Fprintf(os.Stderr, "aviso: no se pudo notificar por Telegram: %v\n", err)
	}
	return nil
}

func attemptedSummary(attempted []attemptOut) string {
	parts := make([]string, 0, len(attempted))
	for _, a := range attempted {
		parts = append(parts, a.Provider+" ("+a.Error+")")
	}
	return strings.Join(parts, "; ")
}

func cmdShareDownload(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("share download", flag.ContinueOnError)
	id := fs.String("id", "", "código del share (registro de Turso)")
	rawURL := fs.String("url", "", "URL directa o de vista del archivo")
	provider := fs.String("provider", "", "provider del --url (si no se detecta por el host)")
	outDir := fs.String("out", ".", "directorio de salida")
	password := fs.String("password", "", "contraseña del zip (si no está en Turso o para --url)")
	tgToken := fs.String("telegram-token", "", "token del bot de Telegram (o env TELEGRAM_BOT_TOKEN o ldflags)")
	tgChat := fs.String("telegram-chat-id", "", "chat id de Telegram (o env TELEGRAM_CHAT_ID o ldflags)")
	fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlagsNoURL(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		shareUsage("pizarra share download --id <código> [--out <dir>] [--password <P>]")
		fmt.Fprintln(os.Stdout, "o: pizarra share download --url <url> [--provider <nombre>] [--password <P>] [--out <dir>]")
		return nil
	}
	o := mergeOpts(g, nil, nil, fAuth, fTokenFile, fSecretsKey, fJSON)
	if *id == "" && *rawURL == "" {
		return errors.New("falta --id o --url")
	}
	if *id != "" && *rawURL != "" {
		return errors.New("usa --id o --url, no ambos")
	}
	var rec *Share
	var p providerDef
	var targetURL, fileID, pass, wantSHA string
	var err error
	if *id != "" {
		db, err := tryOpenShareDB(ctx, o)
		if err != nil {
			return err
		}
		if db == nil {
			return errors.New("descargar por --id exige Turso configurado (el registro vive en la base)")
		}
		s, found, err := db.GetShareByCode(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("share con código %q no existe", *id)
		}
		rec = &s
		p, err = lookupProvider(s.Provider, "")
		if err != nil {
			return err
		}
		if p.humanOnly {
			return errors.New("gofile: descarga por CLI no soportada; descarga por navegador desde la página del enlace")
		}
		targetURL, fileID, pass, wantSHA = s.URL, s.FileID, s.Password, s.SHA256
		if *password != "" {
			pass = *password
		}
	} else {
		targetURL = *rawURL
		if *provider != "" {
			p, err = lookupProvider(*provider, "")
			if err != nil {
				return err
			}
		} else {
			p, err = providerByHost(targetURL)
			if err != nil {
				return err
			}
		}
		if p.humanOnly {
			return errors.New("gofile: descarga por CLI no soportada; descarga por navegador desde la página del enlace")
		}
		pass = *password
	}
	blob, err := p.download(ctx, targetURL, fileID)
	if err != nil {
		return fmt.Errorf("descargando de %s: %w", p.name, err)
	}
	// Verificar el hash del blob antes de descifrar: si no
	// coincide, no se escribe nada.
	if wantSHA != "" {
		sum := sha256.Sum256(blob)
		if hex.EncodeToString(sum[:]) != wantSHA {
			return errors.New("el archivo descargado no coincide con el sha256 guardado: no se escribe nada")
		}
	}
	zipData := blob
	fileName := ""
	if rec != nil {
		fileName = rec.FileName
	} else {
		fileName = filepath.Base(targetURL)
	}
	if isEncryptedBlob(blob) {
		if pass == "" {
			return errors.New("el archivo está cifrado y falta --password (o no está en el registro de Turso)")
		}
		zipData, err = decryptBlob(pass, blob)
		if err != nil {
			return err
		}
	}
	n, err := unzipBytes(zipData, *outDir)
	if err != nil {
		return err
	}
	code := ""
	if rec != nil {
		code = rec.Code
	}
	out := shareDownloadOut{Code: code, Provider: p.name, FileName: fileName, SizeBytes: int64(len(blob)), Out: *outDir, Files: n}
	if o.json {
		if err := printJSON(out); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(os.Stdout, "descargado: %s (%d bytes, %d archivos) en %s via %s\n", fileName, len(blob), n, *outDir, p.name)
	}
	tok, chat := resolveTelegram(*tgToken, *tgChat)
	msg := fmt.Sprintf("Descargado: %s (%d bytes) código %s", fileName, len(blob), code)
	if err := notifyTelegram(tok, chat, msg); err != nil {
		fmt.Fprintf(os.Stderr, "aviso: no se pudo notificar por Telegram: %v\n", err)
	}
	return nil
}

func cmdShareList(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("share list", flag.ContinueOnError)
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		shareUsage("pizarra share list")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	db, err := tryOpenShareDB(ctx, o)
	if err != nil {
		return err
	}
	if db == nil {
		return errors.New("share list exige Turso configurado")
	}
	shares, err := db.ListShares(ctx)
	if err != nil {
		return err
	}
	if o.json {
		return printJSON(toSharesOut(shares))
	}
	if len(shares) == 0 {
		fmt.Fprintln(os.Stdout, "sin archivos compartidos")
		return nil
	}
	for _, s := range shares {
		fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%d bytes\t%s\n", s.Code, s.Provider, s.FileName, s.SizeBytes, s.URL)
	}
	return nil
}

func cmdShareInfo(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("share info", flag.ContinueOnError)
	id := fs.String("id", "", "código del share")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		shareUsage("pizarra share info --id <código>")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if *id == "" {
		return errors.New("falta --id")
	}
	db, err := tryOpenShareDB(ctx, o)
	if err != nil {
		return err
	}
	if db == nil {
		return errors.New("share info exige Turso configurado")
	}
	s, found, err := db.GetShareByCode(ctx, *id)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("share con código %q no existe", *id)
	}
	if o.json {
		return printJSON(toShareOut(s))
	}
	fmt.Fprintf(os.Stdout, "código: %s\nprovider: %s\nurl: %s\narchivo: %s\ntamaño: %d bytes\nsha256: %s\ncreado: %s\n", s.Code, s.Provider, s.URL, s.FileName, s.SizeBytes, s.SHA256, s.CreatedAt)
	return nil
}

func cmdShareDelete(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("share delete", flag.ContinueOnError)
	id := fs.String("id", "", "código del share")
	yes := fs.Bool("yes", false, "confirmar el borrado")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		shareUsage("pizarra share delete --id <código> --yes")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if err := confirmDelete(*yes); err != nil {
		return err
	}
	if *id == "" {
		return errors.New("falta --id")
	}
	db, err := tryOpenShareDB(ctx, o)
	if err != nil {
		return err
	}
	if db == nil {
		return errors.New("share delete exige Turso configurado")
	}
	deleted, err := db.DeleteShareByCode(ctx, *id)
	if err != nil {
		return err
	}
	if !deleted {
		return fmt.Errorf("share con código %q no existe", *id)
	}
	if o.json {
		return printJSON(map[string]any{"deleted": true, "code": *id})
	}
	fmt.Fprintf(os.Stdout, "share %s eliminado del registro (el archivo remoto queda hasta expirar: los providers no ofrecen borrado simple por API)\n", *id)
	return nil
}
