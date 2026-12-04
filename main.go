// pizarra-turso: CLI para pizarra/chat/registro de usuarios sobre Turso.
//
// Esqueleto v1: el cableado (config, apertura de base, esquema,
// validaciones) funciona; los subcomandos de datos devuelven
// "no implementado en v1" hasta la tarea 02. Sin servidor MCP:
// todos los agentes usan este mismo binario contra la misma base.
//
// Uso: pizarra <comando> [flags]
// Comandos: register, login, board, note, chat. Cada uno admite -h/--help.

package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
)

var errNotImplemented = errors.New("no implementado en v1: ver tareas/pendiente-02-auth-y-crud.md")

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(os.Stdout)
		return nil
	}
	switch args[0] {
	case "register":
		return cmdRegister(ctx, args[1:])
	case "login":
		return cmdLogin(ctx, args[1:])
	case "board":
		return cmdBoard(ctx, args[1:])
	case "note":
		return cmdNote(ctx, args[1:])
	case "chat":
		return cmdChat(ctx, args[1:])
	default:
		return fmt.Errorf("comando desconocido %q (usa --help)", args[0])
	}
}

func printUsage(w *os.File) {
	fmt.Fprintln(w, "pizarra-turso: pizarra, chat y registro de usuarios sobre Turso")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Uso: pizarra <comando> [flags]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Comandos:")
	fmt.Fprintln(w, "  register  Registrar un usuario/agente")
	fmt.Fprintln(w, "  login     Comprobar credenciales y mostrar el token")
	fmt.Fprintln(w, "  board     Gestionar tableros (list, create)")
	fmt.Fprintln(w, "  note      Gestionar notas (add, list)")
	fmt.Fprintln(w, "  chat      Gestionar mensajes (send, list)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Configuración (en orden): -ldflags -X main.tursoURL/-X main.tursoToken,")
	fmt.Fprintln(w, "variables TURSO_DATABASE_URL y TURSO_AUTH_TOKEN, o archivo local file:./pizarra.db.")
	fmt.Fprintln(w, "Cada comando admite -h / --help.")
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

func cmdRegister(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("register", flag.ContinueOnError)
	name := fs.String("name", "", "nombre de usuario/agente (único)")
	password := fs.String("password", "", "contraseña (mínimo 8 caracteres)")
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra register --name <nombre> --password <contraseña>")
		return nil
	}
	if err := ValidateName(*name); err != nil {
		return err
	}
	if err := ValidatePassword(*password); err != nil {
		return err
	}
	db, err := openForCommand(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return errNotImplemented
}

func cmdLogin(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	name := fs.String("name", "", "nombre de usuario/agente")
	password := fs.String("password", "", "contraseña")
	fs.SetOutput(os.Stderr)
	if help, err := helpFlag(fs, args); err != nil {
		return err
	} else if help {
		fmt.Fprintln(os.Stdout, "Uso: pizarra login --name <nombre> --password <contraseña>")
		return nil
	}
	if err := ValidateName(*name); err != nil {
		return err
	}
	if err := ValidatePassword(*password); err != nil {
		return err
	}
	db, err := openForCommand(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return errNotImplemented
}

func cmdBoard(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(os.Stdout, "Uso: pizarra board <list|create> [flags]")
		fmt.Fprintln(os.Stdout, "  board list")
		fmt.Fprintln(os.Stdout, "  board create --name <nombre>")
		return nil
	}
	switch args[0] {
	case "list":
		db, err := openForCommand(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		return errNotImplemented
	case "create":
		fs := flag.NewFlagSet("board create", flag.ContinueOnError)
		name := fs.String("name", "", "nombre del tablero (único)")
		fs.SetOutput(os.Stderr)
		if help, err := helpFlag(fs, args[1:]); err != nil {
			return err
		} else if help {
			fmt.Fprintln(os.Stdout, "Uso: pizarra board create --name <nombre>")
			return nil
		}
		if err := ValidateName(*name); err != nil {
			return err
		}
		db, err := openForCommand(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		return errNotImplemented
	default:
		return fmt.Errorf("subcomando de board desconocido %q (usa: pizarra board --help)", args[0])
	}
}

func cmdNote(ctx context.Context, args []string) error {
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
		db, err := openForCommand(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		return errNotImplemented
	case "list":
		fs := flag.NewFlagSet("note list", flag.ContinueOnError)
		board := fs.String("board", "", "nombre del tablero")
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
		db, err := openForCommand(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		return errNotImplemented
	default:
		return fmt.Errorf("subcomando de note desconocido %q (usa: pizarra note --help)", args[0])
	}
}

func cmdChat(ctx context.Context, args []string) error {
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
		db, err := openForCommand(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		return errNotImplemented
	case "list":
		fs := flag.NewFlagSet("chat list", flag.ContinueOnError)
		board := fs.String("board", "", "nombre del tablero")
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
		db, err := openForCommand(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		return errNotImplemented
	default:
		return fmt.Errorf("subcomando de chat desconocido %q (usa: pizarra chat --help)", args[0])
	}
}

// openForCommand resuelve la config y abre la base. El llamador
// cierra la conexión con defer. En v1 solo comprueba que la base
// abre y el esquema aplica.
//
// deuda-tecnica: se abre y cierra la base en cada comando; si se añade
// un modo interactivo o servidor, mantener una sola conexión.
func openForCommand(ctx context.Context) (*sql.DB, error) {
	cfg, err := ResolveConfig()
	if err != nil {
		return nil, err
	}
	return OpenDB(ctx, cfg)
}
