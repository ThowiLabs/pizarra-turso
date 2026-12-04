// Aviso por Telegram al terminar share upload / download.
//
// El token del bot y el chat id se embeben en compilación con
// -ldflags, con precedencia: flags --telegram-token /
// --telegram-chat-id > env TELEGRAM_BOT_TOKEN / TELEGRAM_CHAT_ID
// > valores embebidos por -ldflags. Sin token o sin chat id, no
// se notifica y NO es error: el comando sigue siendo éxito.
// Si la notificación falla, el llamador imprime un warning a
// stderr y el comando sigue siendo éxito (best-effort).
//
// El mensaje NUNCA lleva la contraseña del zip: solo nombre,
// tamaño, provider, código y URL. La contraseña solo existe en
// la salida del CLI que subió y en la base (tabla shares).
//
// Compilar con Telegram embebido (el usuario da el token y el
// chat id después de esta tarea):
//   go build -ldflags "-X main.telegramBotToken=TU-TOKEN -X main.telegramChatID=TU-CHAT-ID"

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"
)

// Valores embebidos por -ldflags en compilación. Vacíos por defecto.
var (
	telegramBotToken string
	telegramChatID   string
)

var telegramHTTPClient = &http.Client{Timeout: 10 * time.Second}

// resolveTelegram aplica la precedencia flag > env > ldflags.
func resolveTelegram(flagToken, flagChatID string) (string, string) {
	token := firstNonEmpty(flagToken, os.Getenv("TELEGRAM_BOT_TOKEN"), telegramBotToken)
	chatID := firstNonEmpty(flagChatID, os.Getenv("TELEGRAM_CHAT_ID"), telegramChatID)
	return token, chatID
}

// notifyTelegram envía msg al chat. Sin token o sin chat id no
// hace nada y devuelve nil. Con ambos, POST a sendMessage con
// timeout de 10 s; un fallo de red o de la API es error para el
// llamador (que lo convierte en warning, no en fallo del comando).
func notifyTelegram(token, chatID, msg string) error {
	if token == "" || chatID == "" {
		return nil
	}
	if telegramHTTPClient == nil {
		telegramHTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	body, err := json.Marshal(map[string]string{"chat_id": chatID, "text": msg})
	if err != nil {
		return fmt.Errorf("telegram: codificando mensaje: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram: creando petición: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := telegramHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("telegram: petición: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("telegram: HTTP %d", resp.StatusCode)
	}
	var r struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return fmt.Errorf("telegram: respuesta inválida: %w", err)
	}
	if !r.OK {
		return errors.New("telegram: la API devolvió ok=false")
	}
	return nil
}
