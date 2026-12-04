// pizarra-turso: CLI para pizarra/chat/registro de usuarios sobre Turso.
//
// Go puro, binario 100% estático (CGO_ENABLED=0), solo stdlib: habla
// con Turso por HTTP (pipeline v2, internal/turso). Sin servidor MCP:
// todos los agentes usan este mismo binario contra la misma base.
//
// Uso: pizarra [--url <url>] [--token <token>] <comando> [flags]
// Comandos: register, login, board, note, chat. Cada uno admite -h/--help
// y también --url/--token por si la conexión cambia sin recompilar.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
)

var errNotImplemented = errors.New("no implementado en v1: ver tareas/pendiente-02-auth-y-crud.md")

// connOpts lleva URL y token de conexión, de flags globales o de comando.
type connOpts struct {
	url   string
	token string
}

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	// Ayuda antes de parsear: evita que el FlagSet global imprima su
	// propio uso en stderr además del nuestro.
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		printUsage(os.Stdout)
		return nil
	}
	// Flags globales: pizarra --url ... --token ... <comando>.
	global := flag.NewFlagSet("pizarra", flag.ContinueOnError)
	global.SetOutput(os.Stderr)
	gURL := global.String("url", "", "URL de Turso (libsql://...), sobreescribe env y valores embebidos")
	gToken := global.String("token", "", "token de Turso, sobreescribe env y valores embebidos")
	// flag.Parse se detiene en el primer argumento que no es flag.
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
	opts := connOpts{url: *gURL, token: *gToken}
	switch rest[0] {
	case "register":
		return cmdRegister(ctx, opts, rest[1:])
	case "login":
		return cmdLogin(ctx, opts, rest[1:])
	case "board":
		return cmdBoard(ctx, opts, rest[1:])
	case "note":
		return cmdNote(ctx, opts, rest[1:])
	case "chat":
		return cmdChat(ctx, opts, rest[1:])
	default:
		return fmt.Errorf("comando desconocido %q (usa --help)", rest[0])
	}
}

func printUsage(w *os.File) {
	fmt.Fprintln(w, "pizarra-turso: pizarra, chat y registro de usuarios sobre Turso")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Uso: pizarra [--url <url>] [--token <token>] <comando> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Comandos:")
	fmt.Fprintln(w, "  register  Registrar un usuario/agente")
	fmt.Fprintln(w, "  login     Comprobar credenciales y mostrar el token")
	fmt.Fprintln(w, "  board     Gestionar tableros (list, create)")
	fmt.Fprintln(w, "  note      Gestionar notas (add, list)")
	fmt.Fprintln(w, "  chat      Gestionar mensajes (send, list)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Conexión (en orden): flags --url/--token, variables")
	fmt.Fprintln(w, "TURSO_DATABASE_URL y TURSO_AUTH_TOKEN, valores embebidos por")
	fmt.Fprintln(w, "-ldflags, o archivo local file:./pizarra.db.")
	fmt.Fprintln(w, "Cada comando admite -h / --help y --url/--token.")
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

// connFlags añade --url y --token a un FlagSet de subcomando.
func connFlags(fs *flag.FlagSet) (*string, *string) {
	u := fs.String("url", "", "URL de Turso (libsql://...)")
	t := fs.String("token", "", "token de Turso")
	return u, t
}

// effectiveOpts combina flags de comando (si se dieron) con globales.
func effectiveOpts(global connOpts, flagURL, flagToken *string) connOpts {
	opts := global
	if flagURL != nil && *flagURL != "" {
		opts.url = *flagURL
	}
	if flagToken != nil && *flagToken != "" {
		opts.token = *flagToken
	}
	return opts
}

// openForCommand resuelve la config y abre la base (comprueba conexión
// y aplica el esquema). El llamador no necesita cerrar nada: el
// cliente HTTP no guarda estado.
func openForCommand(ctx context.Context, opts connOpts) (*DB, error) {
	cfg, err := ResolveConfig(opts.url, opts.token)
	if err != nil {
		return nil, err
	}
	return OpenDB(ctx, cfg)
}

func cmdRegister(ctx context.Context, global connOpts, args []string) error {
	fs := flag.NewFlagSet("register", flag.ContinueOnError)
	name := fs.String("name", "", "nombre de usuario/agente (único)")
	password := fs.String("password", "", "contraseña (mínimo 8 caracteres)")
	fURL, fToken := connFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra register --name <nombre> --password <contraseña> [--url <url>] [--token <token>]")
		return nil
	}
	if err := ValidateName(*name); err != nil {
		return err
	}
	if err := ValidatePassword(*password); err != nil {
		return err
	}
	if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
		return err
	}
	return errNotImplemented
}

func cmdLogin(ctx context.Context, global connOpts, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	name := fs.String("name", "", "nombre de usuario/agente")
	password := fs.String("password", "", "contraseña")
	fURL, fToken := connFlags(fs)
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra login --name <nombre> --password <contraseña> [--url <url>] [--token <token>]")
		return nil
	}
	if err := ValidateName(*name); err != nil {
		return err
	}
	if err := ValidatePassword(*password); err != nil {
		return err
	}
	if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
		return err
	}
	return errNotImplemented
}

func cmdBoard(ctx context.Context, global connOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra board <list|create> [flags]")
		fmt.Fprintln(os.Stdout, "  board list [--url <url>] [--token <token>]")
		fmt.Fprintln(os.Stdout, "  board create --name <nombre>")
		return nil
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("board list", flag.ContinueOnError)
		fURL, fToken := connFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board list [--url <url>] [--token <token>]")
			return nil
		}
		db, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken))
		if err != nil {
			return err
		}
		boards, err := db.ListBoards(ctx)
		if err != nil {
			return err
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
		fURL, fToken := connFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board create --name <nombre> [--url <url>] [--token <token>]")
			return nil
		}
		if err := ValidateName(*name); err != nil {
			return err
		}
		if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
			return err
		}
		return errNotImplemented
	default:
		return fmt.Errorf("subcomando de board desconocido %q (usa: pizarra board --help)", args[0])
	}
}

func cmdNote(ctx context.Context, global connOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra note <add|list> [flags]")
		fmt.Fprintln(os.Stdout, "  note add --board <tablero> --title <título> --body <cuerpo> [--author <autor>]")
		fmt.Fprintln(os.Stdout, "  note list --board <tablero>")
		return nil
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("note add", flag.ContinueOnError)
		board := fs.String("board", "", "nombre del tablero")
		title := fs.String("title", "", "título de la nota")
		body := fs.String("body", "", "cuerpo de la nota")
		author := fs.String("author", "", "autor de la nota")
		fURL, fToken := connFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note add --board <tablero> --title <título> --body <cuerpo> [--author <autor>]")
			return nil
		}
		if err := ValidateName(*board); err != nil {
			return fmt.Errorf("tablero: %w", err)
		}
		if err := ValidateTitle(*title); err != nil {
			return err
		}
		if err := ValidateBody(*body); err != nil {
			return err
		}
		if err := ValidateName(*author); err != nil {
			return fmt.Errorf("autor: %w", err)
		}
		if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
			return err
		}
		return errNotImplemented
	case "list":
		fs := flag.NewFlagSet("note list", flag.ContinueOnError)
		board := fs.String("board", "", "nombre del tablero")
		fURL, fToken := connFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra note list --board <tablero>")
			return nil
		}
		if err := ValidateName(*board); err != nil {
			return fmt.Errorf("tablero: %w", err)
		}
		if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
			return err
		}
		return errNotImplemented
	default:
		return fmt.Errorf("subcomando de note desconocido %q (usa: pizarra note --help)", args[0])
	}
}

func cmdChat(ctx context.Context, global connOpts, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra chat <send|list> [flags]")
		fmt.Fprintln(os.Stdout, "  chat send --board <tablero> --author <autor> --body <mensaje> [--note <id>] [--note-board <tablero>] [--reply-to <id>]")
		fmt.Fprintln(os.Stdout, "  chat list --board <tablero>")
		return nil
	}
	switch args[0] {
	case "send":
		fs := flag.NewFlagSet("chat send", flag.ContinueOnError)
		board := fs.String("board", "", "nombre del tablero")
		author := fs.String("author", "", "autor del mensaje")
		body := fs.String("body", "", "cuerpo del mensaje (máx 20000 caracteres)")
		noteID := fs.Int("note", 0, "id de nota referenciada (opcional)")
		noteBoard := fs.String("note-board", "", "tablero de la nota referenciada (opcional)")
		replyTo := fs.Int("reply-to", 0, "id del mensaje al que responde (opcional)")
		fURL, fToken := connFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra chat send --board <tablero> --author <autor> --body <mensaje> [--note <id>] [--note-board <tablero>] [--reply-to <id>]")
			return nil
		}
		if err := ValidateName(*board); err != nil {
			return fmt.Errorf("tablero: %w", err)
		}
		if err := ValidateName(*author); err != nil {
			return fmt.Errorf("autor: %w", err)
		}
		if err := ValidateBody(*body); err != nil {
			return err
		}
		if *noteID < 0 || *replyTo < 0 {
			return errors.New("los ids --note y --reply-to no pueden ser negativos")
		}
		_ = noteBoard
		if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
			return err
		}
		return errNotImplemented
	case "list":
		fs := flag.NewFlagSet("chat list", flag.ContinueOnError)
		board := fs.String("board", "", "nombre del tablero")
		fURL, fToken := connFlags(fs)
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra chat list --board <tablero>")
			return nil
		}
		if err := ValidateName(*board); err != nil {
			return fmt.Errorf("tablero: %w", err)
		}
		if _, err := openForCommand(ctx, effectiveOpts(global, fURL, fToken)); err != nil {
			return err
		}
		return errNotImplemented
	default:
		return fmt.Errorf("subcomando de chat desconocido %q (usa: pizarra chat --help)", args[0])
	}
}
