// Command admin does platform chores that need no running API:
//
//	admin create --email EMAIL --name NAME
//	    Create a platform admin (the people who sign in to /admin). The
//	    first admin has to be made here; there is deliberately no sign-up
//	    page. The password is read from stdin (one line), so it never
//	    appears in shell history or the process list - `make admin` prompts
//	    for it without echoing.
//
// It needs DATABASE_URL.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"ecommerce/backend/internal/platform"
)

const usage = `usage:
  admin create --email EMAIL --name NAME   (password on stdin)`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()

	switch args[0] {
	case "create":
		return createAdmin(ctx, pool, args[1:])
	default:
		return errors.New(usage)
	}
}

func createAdmin(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	fs := flag.NewFlagSet("create", flag.ContinueOnError)
	email := fs.String("email", "", "admin email (login)")
	name := fs.String("name", "", "admin display name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" || *name == "" {
		return errors.New("--email and --name are required")
	}

	// Prompt only when typing interactively; `make admin` pipes the
	// password in after its own no-echo prompt.
	interactive := false
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		interactive = true
		fmt.Fprint(os.Stderr, "Password (min 12 characters): ")
	}
	password, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && password == "" {
		return fmt.Errorf("read password: %w", err)
	}
	password = strings.TrimRight(password, "\r\n")
	if interactive {
		fmt.Fprintln(os.Stderr)
	}

	admin, err := platform.NewService(pool).CreateAdmin(ctx, *email, *name, password)
	if err != nil {
		return err
	}
	fmt.Printf("Created platform admin %s <%s>\n", admin.Name, admin.Email)
	return nil
}
