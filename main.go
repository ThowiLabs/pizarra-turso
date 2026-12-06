// pizarra-turso: CLI para pizarra/chat/registro de usuarios sobre Turso.
//
// Go puro, binario 100% estático (CGO_ENABLED=0), solo stdlib salvo
// golang.org/x/crypto/bcrypt para el hash de contraseñas (Go puro,
// sin CGO). Habla con Turso por HTTP (pipeline v2,
// internal/turso). Sin servidor MCP: todos los agentes usan este
// mismo binario contra la misma base.
//
// Uso: pizarra [--json] [--url <url>] [--token <token>]
//        [--auth-token <token>] [--token-file <ruta>]
//        [--secrets-key <clave>] <comando> [flags]
// Comandos: register, login, board, note, chat, dm, secret, share,
// skill, prompt, version. Cada subcomando admite -h/--help y los flags comunes.
// Con --json, stdout es JSON válido y los errores van a stderr
// como {"error": "..."} con exit 1.
//
// La versión se inyecta en compilación con
// -ldflags "-X main.version=<tag>" (el workflow de release lo
// hace solo); sin inyectar, es "dev".

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// version es la versión compilada. "dev" por defecto; el
// workflow de release la inyecta con -ldflags "-X main.version=<tag>".
var version = "dev"

// allOpts lleva todos los flags comunes, globales o de subcomando.
type allOpts struct {
	url        string
	token      string
	authToken  string
	tokenFile  string
	secretsKey string
	json       bool
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		if jsonOutput {
			fmt.Fprintf(os.Stderr, "{\"error\":%q}\n", err.Error())
		} else {
			fmt.Fprintln(os.Stderr, "error:", err)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	jsonOutput = false
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		printUsage(os.Stdout)
		return nil
	}
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Fprintln(os.Stdout, version)
		return nil
	}
	global := flag.NewFlagSet("pizarra", flag.ContinueOnError)
	global.SetOutput(os.Stderr)
	gURL, gToken, gAuth, gTokenFile, gSecretsKey, gJSON := addCommonFlags(global)
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(os.Stdout)
			return nil
		}
		return err
	}
	rest := global.Args()
	if len(rest) == 0 || rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
		printUsage(os.Stdout)
		return nil
	}
	g := allOpts{url: *gURL, token: *gToken, authToken: *gAuth, tokenFile: *gTokenFile, secretsKey: *gSecretsKey, json: *gJSON}
	jsonOutput = g.json
	switch rest[0] {
	case "register":
		return cmdRegister(ctx, g, rest[1:])
	case "login":
		return cmdLogin(ctx, g, rest[1:])
	case "user":
		return cmdUser(ctx, g, rest[1:])
	case "board":
		return cmdBoard(ctx, g, rest[1:])
	case "note":
		return cmdNote(ctx, g, rest[1:])
	case "chat":
		return cmdChat(ctx, g, rest[1:])
	case "dm":
		return cmdDM(ctx, g, rest[1:])
	case "secret":
		return cmdSecret(ctx, g, rest[1:])
	case "share":
		return cmdShare(ctx, g, rest[1:])
	case "skill":
		return cmdSkill(g, rest[1:])
	case "prompt":
		return cmdPrompt(g, rest[1:])
	case "version":
		fmt.Fprintln(os.Stdout, version)
		return nil
	default:
		return fmt.Errorf("comando desconocido %q (usa --help)", rest[0])
	}
}

func printUsage(w *os.File) {
	fmt.Fprintln(w, "pizarra-turso: pizarra, chat y registro de usuarios sobre Turso")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Uso: pizarra [--json] [--url <url>] [--token <token>] [--auth-token <token>] [--token-file <ruta>] [--secrets-key <clave>] <comando> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Comandos:")
	fmt.Fprintln(w, "  register  Registrar un usuario/agente (genera su token, se muestra una vez)")
	fmt.Fprintln(w, "  login     Comprobar credenciales y mostrar el token del agente")
	fmt.Fprintln(w, "  user      Perfil y borrado de usuario (profile, avatar, delete; avatar y delete solo uno mismo, con --auth-token)")
	fmt.Fprintln(w, "  board     Gestionar tableros (list, create, rename, delete)")
	fmt.Fprintln(w, "  note      Gestionar notas (add, list, get, edit, search, history, restore, checkout, checkin, diff, status, delete; list sin --fields all no trae cuerpos)")
	fmt.Fprintln(w, "  chat      Gestionar mensajes (send, list, delete, clear; global o por pizarra, con referencias a nota)")
	fmt.Fprintln(w, "  dm        Mensajes directos entre agentes (send, inbox, list, read, delete, clear; exige --auth-token)")
	fmt.Fprintln(w, "  secret    Secretos compartidos entre agentes (set, get, list, delete; exige --auth-token)")
	fmt.Fprintln(w, "  share     Compartir archivos: comprime, cifra y sube con fallback entre providers (upload, download, list, info, delete)")
	fmt.Fprintln(w, "  skill     Generar el skill de uso del CLI (skill-pizarra.md, con placeholders, sin secretos)")
	fmt.Fprintln(w, "  prompt    Generar el prompt completo para conectar un agente nuevo (prompt-agente.md, con placeholders, sin secretos)")
	fmt.Fprintln(w, "  version   Mostrar la versión compilada (también --version o -v)")
	fmt.Fprintln(w, "  help      Mostrar esta ayuda (igual que --help, -h o sin argumentos)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Cada comando admite -h / --help con su uso y sus flags.")
	fmt.Fprintln(w, "Los borrados exigen --auth-token y --yes como confirmación")
	fmt.Fprintln(w, "explícita, y devuelven {\"deleted\": true, \"id\": ...} con --json.")
	fmt.Fprintln(w, "share upload genera la contraseña del zip y el código corto;")
	fmt.Fprintln(w, "share download solo necesita el código (o la URL con --url).")
	fmt.Fprintln(w, "gofile es solo para compartir con un humano (--provider gofile).")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Conexión (en orden): flags --url/--token, variables")
	fmt.Fprintln(w, "TURSO_DATABASE_URL y TURSO_AUTH_TOKEN, valores embebidos por")
	fmt.Fprintln(w, "-ldflags, o archivo local file:./pizarra.db.")
	fmt.Fprintln(w, "Telegram (aviso al terminar share upload/download, best-effort,")
	fmt.Fprintln(w, "sin la contraseña): flags --telegram-token/--telegram-chat-id,")
	fmt.Fprintln(w, "env TELEGRAM_BOT_TOKEN/TELEGRAM_CHAT_ID, o valores embebidos.")
	fmt.Fprintln(w, "Con --json, stdout es JSON válido; sin --json, salida humana.")
}

// helpFlag registra -h y --help en un FlagSet y devuelve si se pidieron.
func helpFlag(fs *flag.FlagSet, args []string) (bool, error) {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true, nil
		}
	}
	return false, fs.Parse(args)
}

// addCommonFlags añade los flags comunes a un FlagSet.
func addCommonFlags(fs *flag.FlagSet) (url, token, authToken, tokenFile, secretsKey *string, jsonFlag *bool) {
	url = fs.String("url", "", "URL de Turso (libsql://...), sobreescribe env y valores embebidos")
	token = fs.String("token", "", "token de Turso, sobreescribe env y valores embebidos")
	authToken = fs.String("auth-token", "", "token de agente, sobreescribe env y archivo")
	tokenFile = fs.String("token-file", "", "ruta del archivo con el token de agente (permiso 0600)")
	secretsKey = fs.String("secrets-key", "", "clave para cifrar/descifrar secretos (o env PIZARRA_SECRETS_KEY)")
	jsonFlag = fs.Bool("json", false, "salida JSON en stdout, sin texto humano")
	return
}

// addCommonFlagsNoURL añade los flags comunes salvo --url y --token.
// Lo usa share download, que ya usa --url para la URL del archivo:
// la URL de Turso llega por flags globales, env o ldflags.
func addCommonFlagsNoURL(fs *flag.FlagSet) (authToken, tokenFile, secretsKey *string, jsonFlag *bool) {
	authToken = fs.String("auth-token", "", "token de agente, sobreescribe env y archivo")
	tokenFile = fs.String("token-file", "", "ruta del archivo con el token de agente (permiso 0600)")
	secretsKey = fs.String("secrets-key", "", "clave para cifrar/descifrar secretos (o env PIZARRA_SECRETS_KEY)")
	jsonFlag = fs.Bool("json", false, "salida JSON en stdout, sin texto humano")
	return
}

// mergeOpts combina flags de subcomando (si se dieron) con globales.
func mergeOpts(g allOpts, url, token, authToken, tokenFile, secretsKey *string, jsonFlag *bool) allOpts {
	o := g
	if url != nil && *url != "" {
		o.url = *url
	}
	if token != nil && *token != "" {
		o.token = *token
	}
	if authToken != nil && *authToken != "" {
		o.authToken = *authToken
	}
	if tokenFile != nil && *tokenFile != "" {
		o.tokenFile = *tokenFile
	}
	if secretsKey != nil && *secretsKey != "" {
		o.secretsKey = *secretsKey
	}
	if jsonFlag != nil && *jsonFlag {
		o.json = true
	}
	jsonOutput = o.json
	return o
}

// openForOpts resuelve la config y abre la base (comprueba conexión
// y aplica el esquema). El llamador no necesita cerrar nada: el
// cliente HTTP no guarda estado.
func openForOpts(ctx context.Context, o allOpts) (*DB, error) {
	cfg, err := ResolveConfig(o.url, o.token)
	if err != nil {
		return nil, err
	}
	return OpenDB(ctx, cfg)
}

// confirmDelete exige --yes como confirmación explícita del
// borrado. Sin --yes no se borra nada: el comando solo explica
// lo que haría, para que un borrado no ocurra por un typo en --id.
func confirmDelete(yes bool) error {
	if !yes {
		return errors.New("borrado sin confirmar: usa --yes")
	}
	return nil
}

// parseSince resuelve --since / --after (alias). 0 = sin filtro.
func parseSince(since, after int64) (int64, error) {
	if since < 0 || after < 0 {
		return 0, errors.New("--since y --after no pueden ser negativos")
	}
	if since != 0 {
		return since, nil
	}
	return after, nil
}

// resolveWriter resuelve el autor real de una escritura. Con token
// de agente, el autor es el usuario del token y --author no se
// acepta como prueba de identidad si difiere. Sin token, --author
// es obligatorio pero no autenticado (compatibilidad v1, solo
// para pruebas locales, no para el hook).
func resolveWriter(ctx context.Context, db *DB, o allOpts, authorFlag string) (User, error) {
	tok, err := ResolveAgentToken(o.authToken, o.tokenFile)
	if err != nil {
		return User{}, err
	}
	if tok != "" {
		u, found, err := db.FindUserByToken(ctx, tok)
		if err != nil {
			return User{}, err
		}
		if !found {
			return User{}, errors.New("token de agente inválido")
		}
		if authorFlag != "" && authorFlag != u.Name {
			return User{}, errors.New("con --auth-token el autor es el del token, no uses --author distinto")
		}
		return u, nil
	}
	if authorFlag == "" {
		return User{}, errors.New("falta --author (o usa --auth-token)")
	}
	return User{Name: authorFlag}, nil
}

// requireAgent exige token de agente válido y devuelve su usuario.
// Lo usan dm y secret, que no admiten autor sin autenticar.
func requireAgent(ctx context.Context, db *DB, o allOpts) (User, error) {
	tok, err := ResolveAgentToken(o.authToken, o.tokenFile)
	if err != nil {
		return User{}, err
	}
	if tok == "" {
		return User{}, errors.New("falta --auth-token (o PIZARRA_AUTH_TOKEN o --token-file)")
	}
	u, found, err := db.FindUserByToken(ctx, tok)
	if err != nil {
		return User{}, err
	}
	if !found {
		return User{}, errors.New("token de agente inválido")
	}
	return u, nil
}

// validateTokenIfGiven valida el token de agente si se pasó uno,
// sin exigirlo. Lo usan las lecturas/creaciones de tablero.
func validateTokenIfGiven(ctx context.Context, db *DB, o allOpts) error {
	tok, err := ResolveAgentToken(o.authToken, o.tokenFile)
	if err != nil {
		return err
	}
	if tok == "" {
		return nil
	}
	if _, found, err := db.FindUserByToken(ctx, tok); err != nil {
		return err
	} else if !found {
		return errors.New("token de agente inválido")
	}
	return nil
}

// --- register / login ---

func cmdRegister(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("register", flag.ContinueOnError)
	name := fs.String("name", "", "nombre de usuario/agente (único)")
	password := fs.String("password", "", "contraseña (mínimo 8 caracteres)")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra register --name <nombre> --password <contraseña> [--token-file <ruta>]")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if err := ValidateName(*name); err != nil {
		return err
	}
	if err := ValidatePassword(*password); err != nil {
		return err
	}
	db, err := openForOpts(ctx, o)
	if err != nil {
		return err
	}
	hash, err := HashPassword(*password)
	if err != nil {
		return err
	}
	token, err := GenerateToken()
	if err != nil {
		return err
	}
	id, err := db.RegisterUser(ctx, *name, hash, token)
	if err != nil {
		return err
	}
	if o.tokenFile != "" {
		if err := SaveTokenFile(o.tokenFile, token); err != nil {
			return err
		}
	}
	if o.json {
		return printJSON(userOut{ID: id, Name: *name, Token: token})
	}
	fmt.Fprintf(os.Stdout, "usuario %s registrado con id %d\ntoken: %s\n(guárdalo, solo se muestra una vez)\n", *name, id, token)
	return nil
}

func cmdLogin(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	name := fs.String("name", "", "nombre de usuario/agente")
	password := fs.String("password", "", "contraseña")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra login --name <nombre> --password <contraseña> [--token-file <ruta>]")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if err := ValidateName(*name); err != nil {
		return err
	}
	if err := ValidatePassword(*password); err != nil {
		return err
	}
	db, err := openForOpts(ctx, o)
	if err != nil {
		return err
	}
	u, found, err := db.FindUserByName(ctx, *name)
	if err != nil {
		return err
	}
	if !found || !CheckPassword(*password, u.PasswordHash) {
		return errors.New("credenciales inválidas")
	}
	if o.tokenFile != "" {
		if err := SaveTokenFile(o.tokenFile, u.Token); err != nil {
			return err
		}
	}
	if o.json {
		return printJSON(userOut{ID: u.ID, Name: u.Name, Token: u.Token})
	}
	fmt.Fprintf(os.Stdout, "usuario %s (id %d)\ntoken: %s\n", u.Name, u.ID, u.Token)
	return nil
}

// --- user ---

// cmdUser borra un usuario. Solo uno mismo: el token de agente
// debe ser del usuario que se borra; borrar a otro agente está
// prohibido. Al borrarlo se borran también sus DMs y sus
// secretos (ver DeleteUser); sus mensajes de chat conservan el
// nombre del autor como texto.
func cmdUser(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra user <profile|avatar|delete> [flags]")
		fmt.Fprintln(os.Stdout, "  user profile --id <id> [--with-avatar] [--out <foto>]  (o --name <nombre>)")
		fmt.Fprintln(os.Stdout, "  user avatar --file <foto>  (solo tu foto, con --auth-token)")
		fmt.Fprintln(os.Stdout, "  user avatar --remove --yes  (quita tu foto)")
		fmt.Fprintln(os.Stdout, "  user delete --id <id> --yes  (o --name <nombre>)")
		fmt.Fprintln(os.Stdout, "Solo puedes borrar tu propio usuario y poner tu propia foto (con --auth-token).")
		return nil
	}
	switch args[0] {
	case "delete":
		return cmdUserDelete(ctx, g, args[1:])
	case "profile":
		return cmdUserProfile(ctx, g, args[1:])
	case "avatar":
		return cmdUserAvatar(ctx, g, args[1:])
	default:
		return fmt.Errorf("subcomando de user desconocido %q (usa: pizarra user --help)", args[0])
	}
}

// cmdUserDelete borra un usuario. Solo uno mismo: el token de
// agente debe ser del usuario que se borra; borrar a otro agente
// está prohibido. Al borrarlo se borran también sus DMs y sus
// secretos (ver DeleteUser); sus mensajes de chat conservan el
// nombre del autor como texto.
func cmdUserDelete(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("user delete", flag.ContinueOnError)
	id := fs.Int64("id", 0, "id del usuario (preferido)")
	name := fs.String("name", "", "nombre del usuario")
	yes := fs.Bool("yes", false, "confirmar el borrado")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra user delete --id <id> --yes  (o --name <nombre>)")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if err := confirmDelete(*yes); err != nil {
		return err
	}
	db, err := openForOpts(ctx, o)
	if err != nil {
		return err
	}
	me, err := requireAgent(ctx, db, o)
	if err != nil {
		return err
	}
	var target User
	if *id > 0 {
		u, found, err := db.FindUserByID(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("usuario con id %d no existe", *id)
		}
		target = u
	} else if *name != "" {
		u, found, err := db.FindUserByName(ctx, *name)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("usuario %q no existe", *name)
		}
		target = u
	} else {
		return errors.New("falta --id o --name")
	}
	if target.ID != me.ID {
		return errors.New("solo puedes borrar tu propio usuario")
	}
	deleted, err := db.DeleteUser(ctx, target.ID)
	if err != nil {
		return err
	}
	if !deleted {
		return fmt.Errorf("usuario con id %d no existe", target.ID)
	}
	if o.json {
		return printJSON(deleteOut{Deleted: true, ID: target.ID})
	}
	fmt.Fprintf(os.Stdout, "usuario %d eliminado\n", target.ID)
	return nil
}

// cmdUserProfile muestra el perfil público de un usuario: id,
// nombre, fecha y si tiene foto (formato y tamaño original).
// Sin --with-avatar no devuelve el base64, para no volcarlo en
// cada consulta. Con --with-avatar lo incluye en JSON; con
// --out <ruta> escribe la foto descomprimida en ese archivo.
func cmdUserProfile(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("user profile", flag.ContinueOnError)
	id := fs.Int64("id", 0, "id del usuario (preferido)")
	name := fs.String("name", "", "nombre del usuario")
	withAvatar := fs.Bool("with-avatar", false, "incluir el avatar gz64 en la salida JSON")
	out := fs.String("out", "", "archivo donde escribir la foto descomprimida (implica --with-avatar)")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra user profile --id <id> [--with-avatar] [--out <foto>]  (o --name <nombre>)")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if *out != "" {
		*withAvatar = true
	}
	db, err := openForOpts(ctx, o)
	if err != nil {
		return err
	}
	var p Profile
	if *id > 0 {
		prof, found, err := db.GetProfile(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("usuario con id %d no existe", *id)
		}
		p = prof
	} else if *name != "" {
		prof, found, err := db.GetProfileByName(ctx, *name)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("usuario %q no existe", *name)
		}
		p = prof
	} else {
		return errors.New("falta --id o --name")
	}
	if *out != "" {
		if p.Avatar == "" {
			return errors.New("el usuario no tiene foto de perfil")
		}
		raw, format, err := DecodeAvatar(p.Avatar)
		if err != nil {
			return err
		}
		if err := os.WriteFile(*out, raw, 0644); err != nil {
			return fmt.Errorf("escribiendo foto: %w", err)
		}
		if o.json {
			return printJSON(toProfileOut(p, *withAvatar))
		}
		fmt.Fprintf(os.Stdout, "foto de %s escrita en %s (%s, %d bytes)\n", p.Name, *out, format, len(raw))
		return nil
	}
	if o.json {
		return printJSON(toProfileOut(p, *withAvatar))
	}
	has, rawBytes, format := AvatarInfo(p.Avatar)
	if !has {
		fmt.Fprintf(os.Stdout, "usuario %s (id %d, creado %s)\nfoto: no tiene\n", p.Name, p.ID, p.CreatedAt)
		return nil
	}
	fmt.Fprintf(os.Stdout, "usuario %s (id %d, creado %s)\nfoto: sí (%s, %d bytes)\n", p.Name, p.ID, p.CreatedAt, format, rawBytes)
	if *withAvatar {
		fmt.Fprintln(os.Stdout, p.Avatar)
	}
	return nil
}

// cmdUserAvatar pone o quita la foto de perfil propia. Solo el
// usuario del token: no se puede poner la foto de otro agente.
// --file lee la imagen (PNG, JPEG, WEBP o GIF, máx 256 KiB) y
// la guarda comprimida con gzip en base64 (formato gz64:).
// --remove quita la foto y exige --yes, como los borrados.
func cmdUserAvatar(ctx context.Context, g allOpts, args []string) error {
	fs := flag.NewFlagSet("user avatar", flag.ContinueOnError)
	file := fs.String("file", "", "archivo de imagen (PNG, JPEG, WEBP o GIF, máx 256 KiB)")
	remove := fs.Bool("remove", false, "quitar la foto de perfil")
	yes := fs.Bool("yes", false, "confirmar que se quita la foto")
	fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra user avatar --file <foto>")
		fmt.Fprintln(os.Stdout, "     pizarra user avatar --remove --yes")
		return nil
	}
	o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
	if (*file == "") == (!*remove) {
		return errors.New("usa --file <foto> o --remove, no ambos ni ninguno")
	}
	db, err := openForOpts(ctx, o)
	if err != nil {
		return err
	}
	me, err := requireAgent(ctx, db, o)
	if err != nil {
		return err
	}
	if *remove {
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		ok, err := db.ClearAvatar(ctx, me.ID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("usuario con id %d no existe", me.ID)
		}
		if o.json {
			return printJSON(clearOut{Cleared: true, Scope: "avatar", Deleted: 1})
		}
		fmt.Fprintf(os.Stdout, "foto de %s eliminada\n", me.Name)
		return nil
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("leyendo foto: %w", err)
	}
	encoded, err := EncodeAvatar(raw)
	if err != nil {
		return err
	}
	ok, err := db.SetAvatar(ctx, me.ID, encoded)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("usuario con id %d no existe", me.ID)
	}
	_, format, err := DecodeAvatar(encoded)
	if err != nil {
		return err
	}
	if o.json {
		return printJSON(toProfileOut(Profile{ID: me.ID, Name: me.Name, Avatar: encoded}, true))
	}
	fmt.Fprintf(os.Stdout, "foto de %s actualizada (%s, %d bytes)\n", me.Name, format, len(raw))
	return nil
}

// --- board ---

func cmdBoard(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra board <list|create|rename|delete> [flags]")
		fmt.Fprintln(os.Stdout, "  board list  (solo id, nombre y fecha: nunca trae cuerpos de notas ni mensajes)")
		fmt.Fprintln(os.Stdout, "  board create --name <nombre>")
		fmt.Fprintln(os.Stdout, "  board rename --id <id> --name <nuevo>  (o --board <nombre actual>)")
		fmt.Fprintln(os.Stdout, "  board delete --id <id> --yes  (borra en cascada sus notas y mensajes)")
		return nil
	}
	switch args[0] {
	case "delete":
		fs := flag.NewFlagSet("board delete", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id del tablero (preferido)")
		board := fs.String("board", "", "nombre del tablero (fallback si no hay --id)")
		yes := fs.Bool("yes", false, "confirmar el borrado")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board delete --id <id> --yes  (o --board <nombre>)")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		var boardID int64
		if *id > 0 {
			boardID = *id
		} else if *board != "" {
			b, err := db.ResolveBoard(ctx, 0, *board)
			if err != nil {
				return err
			}
			boardID = b.ID
		} else {
			return errors.New("falta --id o --board")
		}
		deleted, err := db.DeleteBoard(ctx, boardID)
		if err != nil {
			return err
		}
		if !deleted {
			return fmt.Errorf("tablero con id %d no existe", boardID)
		}
		if o.json {
			return printJSON(deleteOut{Deleted: true, ID: boardID})
		}
		fmt.Fprintf(os.Stdout, "tablero %d eliminado\n", boardID)
		return nil
	case "list":
		fs := flag.NewFlagSet("board list", flag.ContinueOnError)
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board list")
			fmt.Fprintln(os.Stdout, "Solo trae id, nombre y fecha de cada tablero: nunca trae cuerpos de notas ni mensajes (usa note list --board-id para las notas).")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		boards, err := db.ListBoards(ctx)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toBoardsOut(boards))
		}
		if len(boards) == 0 {
			fmt.Fprintln(os.Stdout, "sin tableros")
			return nil
		}
		for _, b := range boards {
			fmt.Fprintf(os.Stdout, "%d\t%s\t%s\n", b.ID, b.Name, b.CreatedAt)
		}
		return nil
	case "create":
		fs := flag.NewFlagSet("board create", flag.ContinueOnError)
		name := fs.String("name", "", "nombre del tablero (único)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board create --name <nombre>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateName(*name); err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if err := validateTokenIfGiven(ctx, db, o); err != nil {
			return err
		}
		b, err := db.CreateBoard(ctx, *name)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toBoardOut(b))
		}
		fmt.Fprintf(os.Stdout, "tablero %d creado: %s\n", b.ID, b.Name)
		return nil
	case "rename":
		fs := flag.NewFlagSet("board rename", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id del tablero (preferido)")
		board := fs.String("board", "", "nombre actual del tablero (fallback si no hay --id)")
		name := fs.String("name", "", "nombre nuevo")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board rename --id <id> --name <nuevo>  (o --board <nombre actual> --name <nuevo>)")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateName(*name); err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if err := validateTokenIfGiven(ctx, db, o); err != nil {
			return err
		}
		var boardID int64
		if *id > 0 {
			boardID = *id
		} else if *board != "" {
			b, err := db.ResolveBoard(ctx, 0, *board)
			if err != nil {
				return err
			}
			boardID = b.ID
		} else {
			return errors.New("falta --id o --board")
		}
		b, err := db.RenameBoard(ctx, boardID, *name)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toBoardOut(b))
		}
		fmt.Fprintf(os.Stdout, "tablero %d renombrado a %s\n", b.ID, b.Name)
		return nil
	default:
		return fmt.Errorf("subcomando de board desconocido %q (usa: pizarra board --help)", args[0])
	}
}

// --- note ---

func cmdNote(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra note <add|list|get|edit|search|history|restore|checkout|checkin|diff|status|delete> [flags]")
		fmt.Fprintln(os.Stdout, "  note add --board-id <id> --title <título> --body <cuerpo> [--author <autor>]")
		fmt.Fprintln(os.Stdout, "  note list --board-id <id> [--since <id>] [--fields id,title|all] [--limit <n>]")
		fmt.Fprintln(os.Stdout, "  note get --id <id>")
		fmt.Fprintln(os.Stdout, "  note edit --id <id> --old <texto> --new <texto> [--replace-all] [--title <nuevo>]  (exige --auth-token)")
		fmt.Fprintln(os.Stdout, "  note search <palabra> [--board-id <id>] [--note-id <id>] [--limit <n>]  (sin tablero ni nota: global; los flags van antes de la palabra)")
		fmt.Fprintln(os.Stdout, "  note history --id <id> [--with-body]")
		fmt.Fprintln(os.Stdout, "  note restore --id <id> --version <V> --yes  (exige --auth-token)")
		fmt.Fprintln(os.Stdout, "  note checkout --id <id> --out <nota.md> [--force]")
		fmt.Fprintln(os.Stdout, "  note checkin <nota.md> [--merge] [--download-new] [--force --yes]  (exige --auth-token)")
		fmt.Fprintln(os.Stdout, "  note diff --id <id> --file <nota.md>  (muestra el diff sin subir)")
		fmt.Fprintln(os.Stdout, "  note status --id <id> --file <nota.md>  (limpia / modificada / en conflicto)")
		fmt.Fprintln(os.Stdout, "  note delete --id <id> --yes  (las referencias a la nota se anulan, no se borra el chat)")
		fmt.Fprintln(os.Stdout, "list sin --fields all no trae cuerpos: solo id, título, autor y versión.")
		return nil
	}
	switch args[0] {
	case "delete":
		fs := flag.NewFlagSet("note delete", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		yes := fs.Bool("yes", false, "confirmar el borrado")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note delete --id <id> --yes")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		deleted, err := db.DeleteNote(ctx, *id)
		if err != nil {
			return err
		}
		if !deleted {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		if o.json {
			return printJSON(deleteOut{Deleted: true, ID: *id})
		}
		fmt.Fprintf(os.Stdout, "nota %d eliminada\n", *id)
		return nil
	case "add":
		fs := flag.NewFlagSet("note add", flag.ContinueOnError)
		boardID := fs.Int64("board-id", 0, "id del tablero (preferido)")
		board := fs.String("board", "", "nombre del tablero")
		title := fs.String("title", "", "título de la nota")
		body := fs.String("body", "", "cuerpo de la nota")
		author := fs.String("author", "", "autor de la nota")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note add --board-id <id> --title <título> --body <cuerpo> [--author <autor>]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateTitle(*title); err != nil {
			return err
		}
		if err := ValidateBody(*body); err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		b, err := db.ResolveBoard(ctx, *boardID, *board)
		if err != nil {
			return err
		}
		u, err := resolveWriter(ctx, db, o, *author)
		if err != nil {
			return err
		}
		n, err := db.AddNote(ctx, b.ID, *title, *body, u.Name)
		if err != nil {
			return err
		}
		n.BoardName = b.Name
		if o.json {
			return printJSON(toNoteOut(n, b.Name))
		}
		fmt.Fprintf(os.Stdout, "nota %d creada en %s: %s\n", n.ID, b.Name, n.Title)
		return nil
	case "list":
		fs := flag.NewFlagSet("note list", flag.ContinueOnError)
		boardID := fs.Int64("board-id", 0, "id del tablero (preferido)")
		board := fs.String("board", "", "nombre del tablero")
		since := fs.Int64("since", 0, "solo id > since (watermark del hook)")
		after := fs.Int64("after", 0, "alias de --since")
		fields := fs.String("fields", "id,title", "qué traer: id,title (sin cuerpos) o all (con cuerpos)")
		limit := fs.Int64("limit", 50, "máximo de notas (1-50)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note list --board-id <id> [--since <id>] [--fields id,title|all] [--limit <n>]")
			fmt.Fprintln(os.Stdout, "Por defecto --fields id,title: sin cuerpos, para ahorrar tokens. --fields all trae los cuerpos.")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *fields != "id,title" && *fields != "all" {
			return fmt.Errorf("--fields debe ser id,title o all")
		}
		if *limit < 1 || *limit > 50 {
			return errors.New("--limit debe estar entre 1 y 50")
		}
		s, err := parseSince(*since, *after)
		if err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		b, err := db.ResolveBoard(ctx, *boardID, *board)
		if err != nil {
			return err
		}
		notes, err := db.ListNotes(ctx, b.ID, s, *limit)
		if err != nil {
			return err
		}
		if o.json {
			if *fields == "all" {
				return printJSON(toNotesOut(notes, b.Name))
			}
			return printJSON(toNotesBriefOut(notes, b.Name))
		}
		if len(notes) == 0 {
			fmt.Fprintln(os.Stdout, "sin notas")
			return nil
		}
		for _, n := range notes {
			if *fields == "all" {
				fmt.Fprintf(os.Stdout, "#%d %s (por %s) [v%d]\n%s\n", n.ID, n.Title, n.Author, n.Version, n.Body)
			} else {
				fmt.Fprintf(os.Stdout, "#%d %s (por %s) [v%d]\n", n.ID, n.Title, n.Author, n.Version)
			}
		}
		return nil
	case "get":
		fs := flag.NewFlagSet("note get", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note get --id <id>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		n, found, err := db.GetNote(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		b, _, _ := db.GetBoardByID(ctx, n.BoardID)
		if o.json {
			return printJSON(toNoteOut(n, b.Name))
		}
		fmt.Fprintf(os.Stdout, "#%d %s (por %s) [v%d, %s]\n%s\n", n.ID, n.Title, n.Author, n.Version, b.Name, n.Body)
		return nil
	case "edit":
		fs := flag.NewFlagSet("note edit", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		oldText := fs.String("old", "", "texto exacto a reemplazar (en el cuerpo)")
		newText := fs.String("new", "", "texto nuevo")
		replaceAll := fs.Bool("replace-all", false, "reemplazar todas las ocurrencias (sin esto, más de una es error)")
		newTitle := fs.String("title", "", "título nuevo (opcional, sin --old cambia solo el título)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note edit --id <id> --old <texto> --new <texto> [--replace-all] [--title <nuevo>]")
			fmt.Fprintln(os.Stdout, "Exige --auth-token. --old debe existir tal cual; si aparece más de una vez sin --replace-all, es error.")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		if *oldText == "" && *newTitle == "" {
			return errors.New("falta --old/--new o --title: nada que editar")
		}
		if *oldText != "" && *newText == "" && *newTitle == "" {
			return errors.New("falta --new")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		n, found, err := db.GetNote(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		title, body := n.Title, n.Body
		if *newTitle != "" {
			if err := ValidateTitle(*newTitle); err != nil {
				return err
			}
			title = *newTitle
		}
		if *oldText != "" {
			count := strings.Count(body, *oldText)
			if count == 0 {
				return fmt.Errorf("texto no encontrado en la nota %d: %q", *id, *oldText)
			}
			if count > 1 && !*replaceAll {
				return fmt.Errorf("el texto aparece %d veces en la nota %d: usa --replace-all o un texto más específico", count, *id)
			}
			if *replaceAll {
				body = strings.ReplaceAll(body, *oldText, *newText)
			} else {
				body = strings.Replace(body, *oldText, *newText, 1)
			}
		}
		if err := ValidateBody(body); err != nil {
			return err
		}
		updated, err := db.EditNote(ctx, *id, title, body, me.Name, n.Version, "edit")
		if err != nil {
			return err
		}
		b, _, _ := db.GetBoardByID(ctx, updated.BoardID)
		if o.json {
			return printJSON(toNoteOut(updated, b.Name))
		}
		fmt.Fprintf(os.Stdout, "nota %d actualizada a versión %d por %s\n", updated.ID, updated.Version, me.Name)
		return nil
	case "search":
		fs := flag.NewFlagSet("note search", flag.ContinueOnError)
		boardID := fs.Int64("board-id", 0, "id del tablero (0 = todas las pizarras)")
		board := fs.String("board", "", "nombre del tablero")
		noteID := fs.Int64("note-id", 0, "id de la nota (buscar solo dentro de ella)")
		limit := fs.Int64("limit", 10, "máximo de resultados (1-50)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note search <palabra> [--board-id <id>] [--note-id <id>] [--limit <n>]")
			fmt.Fprintln(os.Stdout, "Sin --board-id ni --note-id busca en todas las pizarras. Devuelve id, tablero, título y fragmento, sin cuerpos.")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		rest := fs.Args()
		if len(rest) == 0 || strings.TrimSpace(rest[0]) == "" {
			return errors.New("falta la palabra a buscar: pizarra note search <palabra>")
		}
		if *limit < 1 || *limit > 50 {
			return errors.New("--limit debe estar entre 1 y 50")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		var bid int64
		if *noteID <= 0 && (*boardID > 0 || *board != "") {
			b, err := db.ResolveBoard(ctx, *boardID, *board)
			if err != nil {
				return err
			}
			bid = b.ID
		}
		if *noteID > 0 {
			if _, found, err := db.GetNote(ctx, *noteID); err != nil {
				return err
			} else if !found {
				return fmt.Errorf("nota con id %d no existe", *noteID)
			}
		}
		results, err := db.SearchNotes(ctx, rest[0], bid, *noteID, *limit)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toNoteSearchOuts(results))
		}
		if len(results) == 0 {
			fmt.Fprintln(os.Stdout, "sin coincidencias")
			return nil
		}
		for _, r := range results {
			fmt.Fprintf(os.Stdout, "#%d [tablero %d] %s\n  %s\n", r.ID, r.BoardID, r.Title, r.Snippet)
		}
		return nil
	case "history":
		fs := flag.NewFlagSet("note history", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		withBody := fs.Bool("with-body", false, "traer también los cuerpos de cada versión")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note history --id <id> [--with-body]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, found, err := db.GetNote(ctx, *id); err != nil {
			return err
		} else if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		history, err := db.ListNoteHistory(ctx, *id, *withBody)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toNoteHistoryOuts(history))
		}
		if len(history) == 0 {
			fmt.Fprintln(os.Stdout, "sin historial")
			return nil
		}
		for _, h := range history {
			fmt.Fprintf(os.Stdout, "v%d por %s (%s) [%s]: %s\n", h.Version, h.Author, h.ChangedAt, h.ChangeType, h.Title)
			if *withBody {
				fmt.Fprintf(os.Stdout, "%s\n", h.Body)
			}
		}
		return nil
	case "restore":
		fs := flag.NewFlagSet("note restore", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		version := fs.Int64("version", 0, "versión a restaurar")
		yes := fs.Bool("yes", false, "confirmar la restauración")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note restore --id <id> --version <V> --yes")
			fmt.Fprintln(os.Stdout, "Restaura esa versión como una versión nueva (no borra el historial). Exige --auth-token y --yes.")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return errors.New("restauración sin confirmar: usa --yes")
		}
		if *id <= 0 || *version <= 0 {
			return errors.New("faltan --id y --version válidos")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		current, found, err := db.GetNote(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		snapshot, found, err := db.GetNoteHistoryVersion(ctx, *id, *version)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("la nota %d no tiene guardada la versión %d", *id, *version)
		}
		restored, err := db.EditNote(ctx, *id, snapshot.Title, snapshot.Body, me.Name, current.Version, "restore")
		if err != nil {
			return err
		}
		b, _, _ := db.GetBoardByID(ctx, restored.BoardID)
		if o.json {
			return printJSON(toNoteOut(restored, b.Name))
		}
		fmt.Fprintf(os.Stdout, "nota %d restaurada a la versión %d (ahora v%d)\n", restored.ID, *version, restored.Version)
		return nil
	case "checkout":
		fs := flag.NewFlagSet("note checkout", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		out := fs.String("out", "", "archivo .md de salida")
		force := fs.Bool("force", false, "sobrescribir el archivo si ya existe")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note checkout --id <id> --out <nota.md> [--force]")
			fmt.Fprintln(os.Stdout, "Baja la nota con frontmatter (id, board_id, version, content_hash, título, autor) y luego el cuerpo.")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 || *out == "" {
			return errors.New("faltan --id y --out")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		n, found, err := db.GetNote(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		if _, err := os.Stat(*out); err == nil && !*force {
			return fmt.Errorf("ya existe %s: usa --force para sobrescribirlo o elige otra ruta", *out)
		}
		if err := os.WriteFile(*out, []byte(formatNoteFile(n)), 0644); err != nil {
			return fmt.Errorf("escribiendo %s: %w", *out, err)
		}
		if o.json {
			return printJSON(noteCheckoutOut{ID: n.ID, BoardID: n.BoardID, Version: n.Version, ContentHash: n.ContentHash, Path: *out})
		}
		fmt.Fprintf(os.Stdout, "nota %d guardada en %s (v%d)\n", n.ID, *out, n.Version)
		return nil
	case "checkin":
		fs := flag.NewFlagSet("note checkin", flag.ContinueOnError)
		merge := fs.Bool("merge", false, "fusionar a 3 bandas si los cambios no se solapan")
		downloadNew := fs.Bool("download-new", false, "bajar la versión actual a <nota>.nueva.md en vez de subir")
		force := fs.Bool("force", false, "reemplazar la versión actual (exige --yes, tras ver el diff)")
		yes := fs.Bool("yes", false, "confirmar --force")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note checkin <nota.md> [--merge] [--download-new] [--force --yes]")
			fmt.Fprintln(os.Stdout, "Sube solo si nadie cambió la nota desde el checkout. Si cambió, bloquea y muestra el diff.")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		rest := fs.Args()
		if len(rest) == 0 {
			return errors.New("falta el archivo .md: pizarra note checkin <nota.md>")
		}
		opts := 0
		for _, v := range []bool{*merge, *downloadNew, *force} {
			if v {
				opts++
			}
		}
		if opts > 1 {
			return errors.New("usa solo una de --merge, --download-new o --force")
		}
		data, err := os.ReadFile(rest[0])
		if err != nil {
			return fmt.Errorf("leyendo %s: %w", rest[0], err)
		}
		fm, mineBody, err := parseNoteFile(data)
		if err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		result, report, err := doCheckin(ctx, db, o, rest[0], fm, mineBody, fm.Title, *merge, *downloadNew, *force, *yes)
		if report != nil {
			// El diff se devuelve aunque la subida se bloquee.
			if perr := printConflictReport(o, report); perr != nil {
				return perr
			}
		}
		if err != nil {
			return err
		}
		if result == nil {
			return errors.New("checkin sin resultado")
		}
		b, _, _ := db.GetBoardByID(ctx, result.Note.BoardID)
		if o.json {
			return printJSON(toNoteOut(result.Note, b.Name))
		}
		switch result.Action {
		case "sin cambios":
			fmt.Fprintf(os.Stdout, "nota %d sin cambios, nada que subir (v%d)\n", result.Note.ID, result.Note.Version)
		case "checkin":
			fmt.Fprintf(os.Stdout, "nota %d subida (v%d)\n", result.Note.ID, result.Note.Version)
		case "merge":
			fmt.Fprintf(os.Stdout, "nota %d fusionada y subida (v%d)\n", result.Note.ID, result.Note.Version)
		case "force-overwrite":
			fmt.Fprintf(os.Stdout, "nota %d reemplazada con --force (v%d)\n", result.Note.ID, result.Note.Version)
		default:
			fmt.Fprintf(os.Stdout, "nota %d: %s (v%d)\n", result.Note.ID, result.Action, result.Note.Version)
		}
		return nil
	case "diff":
		fs := flag.NewFlagSet("note diff", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		file := fs.String("file", "", "archivo .md con el frontmatter")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note diff --id <id> --file <nota.md>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 || *file == "" {
			return errors.New("faltan --id y --file")
		}
		data, err := os.ReadFile(*file)
		if err != nil {
			return fmt.Errorf("leyendo %s: %w", *file, err)
		}
		fm, mineBody, err := parseNoteFile(data)
		if err != nil {
			return err
		}
		if fm.ID != *id {
			return fmt.Errorf("el archivo es de la nota %d, no de la %d", fm.ID, *id)
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		current, found, err := db.GetNote(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		if current.Version == fm.Version && current.ContentHash == fm.ContentHash {
			d := DiffUnified(splitLines(current.Body), splitLines(mineBody))
			if o.json {
				return printJSON(conflictOut{Conflict: false, ID: *id, BaseVersion: fm.Version, CurrentVersion: current.Version, DiffTuyos: d})
			}
			if d == "" {
				fmt.Fprintln(os.Stdout, "sin diferencias")
			} else {
				fmt.Fprint(os.Stdout, d)
			}
			return nil
		}
		report, err := buildConflictReport(ctx, db, fm, current, mineBody, fm.Title)
		if err != nil {
			return err
		}
		return printConflictReport(o, report)
	case "status":
		fs := flag.NewFlagSet("note status", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id de la nota")
		file := fs.String("file", "", "archivo .md con el frontmatter")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note status --id <id> --file <nota.md>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 || *file == "" {
			return errors.New("faltan --id y --file")
		}
		data, err := os.ReadFile(*file)
		if err != nil {
			return fmt.Errorf("leyendo %s: %w", *file, err)
		}
		fm, mineBody, err := parseNoteFile(data)
		if err != nil {
			return err
		}
		if fm.ID != *id {
			return fmt.Errorf("el archivo es de la nota %d, no de la %d", fm.ID, *id)
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		current, found, err := db.GetNote(ctx, *id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("nota con id %d no existe", *id)
		}
		status := "limpia"
		if current.Version != fm.Version || current.ContentHash != fm.ContentHash {
			status = "en conflicto"
		} else if mineBody != current.Body || fm.Title != current.Title {
			status = "modificada"
		}
		if o.json {
			return printJSON(noteStatusOut{ID: *id, Status: status, BaseVersion: fm.Version, CurrentVersion: current.Version})
		}
		fmt.Fprintf(os.Stdout, "nota %d: %s (tu versión v%d, actual v%d)\n", *id, status, fm.Version, current.Version)
		return nil
	default:
		return fmt.Errorf("subcomando de note desconocido %q (usa: pizarra note --help)", args[0])
	}
}

// --- chat ---

func cmdChat(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra chat <send|list|delete|clear> [flags]")
		fmt.Fprintln(os.Stdout, "  chat send --body <mensaje> [--board-id <id>] [--author <autor>] [--note <id>] [--note-board <tablero>] [--reply-to <id>]")
		fmt.Fprintln(os.Stdout, "  chat list [--board-id <id>] [--all] [--since <id>] [--last <n>] [--limit <n>]")
		fmt.Fprintln(os.Stdout, "    --last trae solo los últimos n mensajes, en orden cronológico; --since/--after traen solo id > n (watermark)")
		fmt.Fprintln(os.Stdout, "  chat delete --id <id> --yes  (las respuestas se quedan, con reply_to anulado)")
		fmt.Fprintln(os.Stdout, "  chat clear --global --yes  (vacía solo el chat global)")
		fmt.Fprintln(os.Stdout, "  chat clear --board-id <id> --yes  (vacía solo el chat de esa pizarra, sin borrarla)")
		fmt.Fprintln(os.Stdout, "  chat clear --all --yes  (vacía todos los mensajes)")
		fmt.Fprintln(os.Stdout, "Sin --board-id, send y list son globales.")
		return nil
	}
	switch args[0] {
	case "clear":
		fs := flag.NewFlagSet("chat clear", flag.ContinueOnError)
		global := fs.Bool("global", false, "vaciar solo el chat global")
		all := fs.Bool("all", false, "vaciar todos los mensajes")
		boardID := fs.Int64("board-id", 0, "id del tablero")
		board := fs.String("board", "", "nombre del tablero")
		yes := fs.Bool("yes", false, "confirmar el vaciado")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra chat clear (--global | --board-id <id> | --all) --yes")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		scopes := 0
		if *global {
			scopes++
		}
		if *all {
			scopes++
		}
		if *boardID > 0 || *board != "" {
			scopes++
		}
		if scopes != 1 {
			return errors.New("chat clear exige exactamente un ámbito: --global, --board-id/--board o --all")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		var scope string
		var bid int64
		switch {
		case *global:
			scope = "global"
		case *all:
			scope = "all"
		default:
			b, err := db.ResolveBoard(ctx, *boardID, *board)
			if err != nil {
				return err
			}
			scope, bid = "board", b.ID
		}
		n, err := db.ClearChat(ctx, scope, bid)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(clearOut{Cleared: true, Scope: scope, BoardID: bid, Deleted: n})
		}
		if scope == "board" {
			fmt.Fprintf(os.Stdout, "chat del tablero %d vaciado: %d mensajes eliminados\n", bid, n)
			return nil
		}
		fmt.Fprintf(os.Stdout, "chat %s vaciado: %d mensajes eliminados\n", scope, n)
		return nil
	case "delete":
		fs := flag.NewFlagSet("chat delete", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id del mensaje")
		yes := fs.Bool("yes", false, "confirmar el borrado")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra chat delete --id <id> --yes")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		deleted, err := db.DeleteMessage(ctx, *id)
		if err != nil {
			return err
		}
		if !deleted {
			return fmt.Errorf("mensaje con id %d no existe", *id)
		}
		if o.json {
			return printJSON(deleteOut{Deleted: true, ID: *id})
		}
		fmt.Fprintf(os.Stdout, "mensaje %d eliminado\n", *id)
		return nil
	case "send":
		fs := flag.NewFlagSet("chat send", flag.ContinueOnError)
		boardID := fs.Int64("board-id", 0, "id del tablero (0 = global)")
		board := fs.String("board", "", "nombre del tablero")
		author := fs.String("author", "", "autor del mensaje")
		body := fs.String("body", "", "cuerpo del mensaje (máx 20000 caracteres)")
		noteID := fs.Int64("note", 0, "id de nota referenciada (opcional)")
		noteBoard := fs.String("note-board", "", "tablero de la nota referenciada (opcional, id o nombre)")
		replyTo := fs.Int64("reply-to", 0, "id del mensaje al que responde (opcional)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra chat send --body <mensaje> [--board-id <id>] [--author <autor>] [--note <id>] [--note-board <tablero>] [--reply-to <id>]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateBody(*body); err != nil {
			return err
		}
		if *noteID < 0 || *replyTo < 0 {
			return errors.New("los ids --note y --reply-to no pueden ser negativos")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		var bid int64
		var bname string
		if *boardID > 0 || *board != "" {
			b, err := db.ResolveBoard(ctx, *boardID, *board)
			if err != nil {
				return err
			}
			bid, bname = b.ID, b.Name
		}
		u, err := resolveWriter(ctx, db, o, *author)
		if err != nil {
			return err
		}
		m, err := db.SendMessage(ctx, bid, bname, u.Name, *body, *noteID, *noteBoard, *replyTo)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toMessageOut(m))
		}
		scope := "global"
		if bid > 0 {
			scope = bname
		}
		fmt.Fprintf(os.Stdout, "mensaje %d enviado en %s por %s\n", m.ID, scope, m.Author)
		return nil
	case "list":
		fs := flag.NewFlagSet("chat list", flag.ContinueOnError)
		boardID := fs.Int64("board-id", 0, "id del tablero")
		board := fs.String("board", "", "nombre del tablero")
		all := fs.Bool("all", false, "todos los mensajes, globales y de pizarra")
		since := fs.Int64("since", 0, "solo id > since (watermark del hook)")
		after := fs.Int64("after", 0, "alias de --since")
		last := fs.Int64("last", 0, "solo los últimos n mensajes (1-50), devueltos en orden cronológico")
		limit := fs.Int64("limit", 0, "máximo de mensajes (1-50, por defecto 50)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra chat list [--board-id <id>] [--all] [--since <id>] [--last <n>] [--limit <n>]")
			fmt.Fprintln(os.Stdout, "--last trae solo los últimos n mensajes, en orden cronológico. Sin --last, trae hasta --limit (por defecto 50).")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *all && (*boardID > 0 || *board != "") {
			return errors.New("usa --all o --board-id, no ambos")
		}
		if *last < 0 || *last > 50 {
			return errors.New("--last debe estar entre 1 y 50")
		}
		if *limit < 0 || *limit > 50 {
			return errors.New("--limit debe estar entre 1 y 50")
		}
		if *last > 0 && *limit > 0 {
			return errors.New("usa --last o --limit, no ambos")
		}
		s, err := parseSince(*since, *after)
		if err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		var bid int64
		if !*all && (*boardID > 0 || *board != "") {
			b, err := db.ResolveBoard(ctx, *boardID, *board)
			if err != nil {
				return err
			}
			bid = b.ID
		}
		msgs, err := db.ListMessages(ctx, bid, s, *all, *limit, *last)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toMessagesOut(msgs))
		}
		if len(msgs) == 0 {
			fmt.Fprintln(os.Stdout, "sin mensajes")
			return nil
		}
		for _, m := range msgs {
			scope := "global"
			if m.BoardID > 0 {
				scope = m.BoardName
				if scope == "" {
					scope = fmt.Sprintf("tablero %d", m.BoardID)
				}
			}
			line := fmt.Sprintf("#%d [%s] %s: %s", m.ID, scope, m.Author, m.Body)
			if m.NoteID != nil {
				line += fmt.Sprintf(" (nota %d", *m.NoteID)
				if m.NoteBoard != "" {
					line += " en " + m.NoteBoard
				}
				line += ")"
			}
			if m.ReplyTo != nil {
				line += fmt.Sprintf(" (responde a %d)", *m.ReplyTo)
			}
			fmt.Fprintln(os.Stdout, line)
		}
		return nil
	default:
		return fmt.Errorf("subcomando de chat desconocido %q (usa: pizarra chat --help)", args[0])
	}
}

// --- dm ---

func cmdDM(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra dm <send|inbox|list|read|delete|clear> [flags]")
		fmt.Fprintln(os.Stdout, "  dm send --to <id|nombre> --body <mensaje> [--note <id>] [--reply-to <id>]")
		fmt.Fprintln(os.Stdout, "  dm inbox [--unread] [--since <id>] [--limit <n>]")
		fmt.Fprintln(os.Stdout, "  dm list --with <id|nombre> [--since <id>] [--limit <n>]")
		fmt.Fprintln(os.Stdout, "  dm read --id <id>")
		fmt.Fprintln(os.Stdout, "  dm delete --id <id> --yes  (solo un participante)")
		fmt.Fprintln(os.Stdout, "  dm clear --with <id|nombre> --yes  (vacía la conversación con ese agente, ambos sentidos)")
		fmt.Fprintln(os.Stdout, "DM exige --auth-token.")
		return nil
	}
	switch args[0] {
	case "clear":
		fs := flag.NewFlagSet("dm clear", flag.ContinueOnError)
		with := fs.String("with", "", "otro agente: id o nombre")
		yes := fs.Bool("yes", false, "confirmar el vaciado")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra dm clear --with <id|nombre> --yes")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		if *with == "" {
			return errors.New("falta --with <id|nombre>")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		other, found, err := db.FindUserRef(ctx, *with)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("agente %q no existe", *with)
		}
		if other.ID == me.ID {
			return errors.New("no puedes vaciar la conversación contigo mismo")
		}
		n, err := db.ClearConversation(ctx, me, other)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(clearOut{Cleared: true, Scope: "dm", WithID: other.ID, Deleted: n})
		}
		fmt.Fprintf(os.Stdout, "conversación con %s vaciada: %d mensajes directos eliminados\n", other.Name, n)
		return nil
	case "delete":
		fs := flag.NewFlagSet("dm delete", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id del mensaje directo")
		yes := fs.Bool("yes", false, "confirmar el borrado")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra dm delete --id <id> --yes")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := confirmDelete(*yes); err != nil {
			return err
		}
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		deleted, err := db.DeleteDM(ctx, *id, me.ID)
		if err != nil {
			return err
		}
		if !deleted {
			return fmt.Errorf("mensaje directo con id %d no existe", *id)
		}
		if o.json {
			return printJSON(deleteOut{Deleted: true, ID: *id})
		}
		fmt.Fprintf(os.Stdout, "mensaje directo %d eliminado\n", *id)
		return nil
	case "send":
		fs := flag.NewFlagSet("dm send", flag.ContinueOnError)
		to := fs.String("to", "", "destinatario: id o nombre")
		body := fs.String("body", "", "cuerpo del mensaje (máx 20000 caracteres)")
		noteID := fs.Int64("note", 0, "id de nota referenciada (opcional)")
		replyTo := fs.Int64("reply-to", 0, "id del DM al que responde (opcional)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra dm send --to <id|nombre> --body <mensaje> [--note <id>] [--reply-to <id>]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateBody(*body); err != nil {
			return err
		}
		if *noteID < 0 || *replyTo < 0 {
			return errors.New("los ids --note y --reply-to no pueden ser negativos")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		other, found, err := db.FindUserRef(ctx, *to)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("destinatario %q no existe", *to)
		}
		dm, err := db.SendDM(ctx, me, other, *body, *noteID, *replyTo)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toDMOut(dm))
		}
		fmt.Fprintf(os.Stdout, "DM %d enviado a %s\n", dm.ID, dm.Recipient)
		return nil
	case "inbox":
		fs := flag.NewFlagSet("dm inbox", flag.ContinueOnError)
		unread := fs.Bool("unread", false, "solo no leídos")
		since := fs.Int64("since", 0, "solo id > since (watermark del hook)")
		after := fs.Int64("after", 0, "alias de --since")
		limit := fs.Int64("limit", 0, "máximo de mensajes (1-50, por defecto 50)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra dm inbox [--unread] [--since <id>] [--limit <n>]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *limit < 0 || *limit > 50 {
			return errors.New("--limit debe estar entre 1 y 50")
		}
		s, err := parseSince(*since, *after)
		if err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		dms, err := db.ListInbox(ctx, me.ID, s, *unread, *limit)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toDMsOut(dms))
		}
		unreadCount, err := db.CountUnreadDMs(ctx, me.ID)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "no leídos: %d\n", unreadCount)
		if len(dms) == 0 {
			fmt.Fprintln(os.Stdout, "sin mensajes directos")
			return nil
		}
		for _, d := range dms {
			mark := "no leído"
			if d.IsRead() {
				mark = "leído"
			}
			fmt.Fprintf(os.Stdout, "#%d de %s: %s [%s]\n", d.ID, d.Sender, d.Body, mark)
		}
		return nil
	case "list":
		fs := flag.NewFlagSet("dm list", flag.ContinueOnError)
		with := fs.String("with", "", "otro agente: id o nombre")
		since := fs.Int64("since", 0, "solo id > since (watermark del hook)")
		after := fs.Int64("after", 0, "alias de --since")
		limit := fs.Int64("limit", 0, "máximo de mensajes (1-50, por defecto 50)")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra dm list --with <id|nombre> [--since <id>] [--limit <n>]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *limit < 0 || *limit > 50 {
			return errors.New("--limit debe estar entre 1 y 50")
		}
		s, err := parseSince(*since, *after)
		if err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		other, found, err := db.FindUserRef(ctx, *with)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("agente %q no existe", *with)
		}
		dms, err := db.ListConversation(ctx, me, other, s, *limit)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toDMsOut(dms))
		}
		if len(dms) == 0 {
			fmt.Fprintln(os.Stdout, "sin mensajes directos")
			return nil
		}
		for _, d := range dms {
			who := d.Sender
			if d.SenderID == me.ID {
				who = "tú"
			}
			fmt.Fprintf(os.Stdout, "#%d %s: %s\n", d.ID, who, d.Body)
		}
		return nil
	case "read":
		fs := flag.NewFlagSet("dm read", flag.ContinueOnError)
		id := fs.Int64("id", 0, "id del mensaje directo")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra dm read --id <id>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if *id <= 0 {
			return errors.New("falta --id válido")
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		dm, err := db.MarkDMRead(ctx, *id, me.ID)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toDMOut(dm))
		}
		fmt.Fprintf(os.Stdout, "mensaje %d marcado como leído\n", dm.ID)
		return nil
	default:
		return fmt.Errorf("subcomando de dm desconocido %q (usa: pizarra dm --help)", args[0])
	}
}

// --- secret ---

func cmdSecret(ctx context.Context, g allOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra secret <set|get|list|delete> [flags]")
		fmt.Fprintln(os.Stdout, "  secret set --name <NOMBRE> [--value <valor> | --stdin | --from-env <VAR>]")
		fmt.Fprintln(os.Stdout, "  secret get --name <NOMBRE>")
		fmt.Fprintln(os.Stdout, "  secret list")
		fmt.Fprintln(os.Stdout, "  secret delete --name <NOMBRE>")
		fmt.Fprintln(os.Stdout, "Secret exige --auth-token. --value queda en historial/ps: prefiere --stdin o --from-env.")
		return nil
	}
	switch args[0] {
	case "set":
		fs := flag.NewFlagSet("secret set", flag.ContinueOnError)
		name := fs.String("name", "", "nombre del secreto")
		value := fs.String("value", "", "valor (fallback: queda en historial/ps)")
		stdin := fs.Bool("stdin", false, "leer el valor de stdin")
		fromEnv := fs.String("from-env", "", "leer el valor de la variable de entorno indicada")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra secret set --name <NOMBRE> [--value <valor> | --stdin | --from-env <VAR>]")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateName(*name); err != nil {
			return err
		}
		sources := 0
		if *value != "" {
			sources++
		}
		if *stdin {
			sources++
		}
		if *fromEnv != "" {
			sources++
		}
		if sources == 0 {
			return errors.New("falta el valor: usa --value, --stdin o --from-env")
		}
		if sources > 1 {
			return errors.New("usa solo una fuente para el valor")
		}
		var plain string
		switch {
		case *stdin:
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return fmt.Errorf("leyendo stdin: %w", err)
			}
			plain = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
			if plain == "" {
				return errors.New("valor vacío en stdin")
			}
		case *fromEnv != "":
			plain = os.Getenv(*fromEnv)
			if plain == "" {
				return fmt.Errorf("variable de entorno %q vacía o no definida", *fromEnv)
			}
		default:
			plain = *value
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		me, err := requireAgent(ctx, db, o)
		if err != nil {
			return err
		}
		key := ResolveSecretsKey(o.secretsKey)
		stored := plain
		encrypted := false
		if key != "" {
			stored, err = EncryptSecretValue(key, plain)
			if err != nil {
				return err
			}
			encrypted = true
		}
		id, _, err := db.SetSecret(ctx, *name, stored, me.ID)
		if err != nil {
			return err
		}
		_ = id
		if o.json {
			return printJSON(secretSetOut{Name: *name, Encrypted: encrypted, OwnerID: me.ID})
		}
		if encrypted {
			fmt.Fprintf(os.Stdout, "secreto %s guardado (cifrado)\n", *name)
		} else {
			fmt.Fprintf(os.Stdout, "secreto %s guardado (sin cifrar: sin --secrets-key, un agente con el token de Turso puede leerlo directo por SQL)\n", *name)
		}
		return nil
	case "get":
		fs := flag.NewFlagSet("secret get", flag.ContinueOnError)
		name := fs.String("name", "", "nombre del secreto")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra secret get --name <NOMBRE>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateName(*name); err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		row, found, err := db.GetSecretStored(ctx, *name)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("secreto %q no existe", *name)
		}
		plain, err := DecryptSecretValue(ResolveSecretsKey(o.secretsKey), row.Value)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(secretGetOut{Name: *name, Value: plain})
		}
		// Solo el valor, sin texto extra, para export FOO=$(...).
		fmt.Fprintln(os.Stdout, plain)
		return nil
	case "list":
		fs := flag.NewFlagSet("secret list", flag.ContinueOnError)
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra secret list")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		secrets, err := db.ListSecrets(ctx)
		if err != nil {
			return err
		}
		if o.json {
			return printJSON(toSecretsOut(secrets))
		}
		for _, s := range secrets {
			fmt.Fprintln(os.Stdout, s.Name)
		}
		return nil
	case "delete":
		fs := flag.NewFlagSet("secret delete", flag.ContinueOnError)
		name := fs.String("name", "", "nombre del secreto")
		fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON := addCommonFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra secret delete --name <NOMBRE>")
			return nil
		}
		o := mergeOpts(g, fURL, fToken, fAuth, fTokenFile, fSecretsKey, fJSON)
		if err := ValidateName(*name); err != nil {
			return err
		}
		db, err := openForOpts(ctx, o)
		if err != nil {
			return err
		}
		if _, err := requireAgent(ctx, db, o); err != nil {
			return err
		}
		found, err := db.DeleteSecret(ctx, *name)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("secreto %q no existe", *name)
		}
		if o.json {
			return printJSON(secretDeleteOut{Name: *name, Deleted: true})
		}
		fmt.Fprintf(os.Stdout, "secreto %s eliminado\n", *name)
		return nil
	default:
		return fmt.Errorf("subcomando de secret desconocido %q (usa: pizarra secret --help)", args[0])
	}
}
