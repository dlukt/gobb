package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
	"github.com/dlukt/gobb/internal/seed"
	"golang.org/x/term"
)

const (
	envAdminUsername = "ADMIN_USERNAME"
	envAdminEmail    = "ADMIN_EMAIL"
	envAdminPassword = "ADMIN_PASSWORD"
)

func runCreateAdmin(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// Keep defaults empty so Go's flag usage output never echoes environment
	// secrets or account identifiers.
	username := fs.String("username", "", "administrator username")
	email := fs.String("email", "", "administrator email")
	password := fs.String("password", "", "administrator password")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	setFlags := make(map[string]bool, 3)
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })
	if !setFlags["username"] {
		*username = strings.TrimSpace(getenv(envAdminUsername))
	}
	if !setFlags["email"] {
		*email = strings.TrimSpace(getenv(envAdminEmail))
	}
	if !setFlags["password"] {
		*password = getenv(envAdminPassword)
	}

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}

	prompter := &adminPrompter{in: stdin, out: stdout}
	if file, ok := stdin.(*os.File); ok {
		prompter.file = file
	}
	input := admin.Input{
		Username: *username,
		Email:    *email,
		Password: *password,
	}
	if input.Username, err = promptAdminField(prompter, "Username", input.Username, admin.ValidateUsername, false); err != nil {
		return err
	}
	if input.Email, err = promptAdminField(prompter, "Email", input.Email, admin.ValidateEmail, false); err != nil {
		return err
	}
	if input.Password, err = promptAdminField(prompter, "Password", input.Password, admin.ValidatePassword, true); err != nil {
		return err
	}

	mailer := &admin.Mailer{}
	authSvc, err := auth.OpenServiceWithMailer(ctx, cfg, mailer)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authSvc.Close(closeCtx)
	}()

	db, err := database.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if cfg.AutoMigrate {
		if err := db.MigrateForum(ctx); err != nil {
			return err
		}
	}
	st, err := openStore(db)
	if err != nil {
		return err
	}
	if err := seed.Apply(ctx, st); err != nil {
		return err
	}

	creator := &admin.Creator{Auth: authSvc, Mailer: mailer}
	result, err := creator.Create(ctx, input)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "created administrator %q <%s> (%s)\n",
		result.User.Username, result.User.Email, result.User.ID)
	return err
}

type adminPrompter struct {
	in     io.Reader
	out    io.Writer
	file   *os.File
	reader *bufio.Reader
}

func (p *adminPrompter) lineReader() *bufio.Reader {
	if p.reader == nil {
		p.reader = bufio.NewReader(p.in)
	}
	return p.reader
}

func (p *adminPrompter) readLine(prompt string) (string, error) {
	if _, err := fmt.Fprint(p.out, prompt); err != nil {
		return "", err
	}
	// On a terminal, avoid buffering ahead so the following hidden password
	// read cannot lose a line that was already buffered in user space.
	if p.file != nil && term.IsTerminal(int(p.file.Fd())) {
		return readUnbufferedLine(p.file)
	}
	line, err := p.lineReader().ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) && len(line) > 0 {
			return strings.TrimRight(line, "\r\n"), nil
		}
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func readUnbufferedLine(r io.Reader) (string, error) {
	var line []byte
	var buf [1]byte
	for {
		n, err := r.Read(buf[:])
		if n > 0 {
			if buf[0] == '\n' {
				return strings.TrimRight(string(line), "\r"), nil
			}
			line = append(line, buf[0])
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return strings.TrimRight(string(line), "\r"), nil
			}
			return "", err
		}
	}
}

func (p *adminPrompter) readPassword(prompt string) (string, error) {
	if p.file != nil && term.IsTerminal(int(p.file.Fd())) {
		if _, err := fmt.Fprint(p.out, prompt); err != nil {
			return "", err
		}
		password, err := term.ReadPassword(int(p.file.Fd()))
		_, _ = fmt.Fprintln(p.out)
		if err != nil {
			return "", err
		}
		return string(password), nil
	}
	return p.readLine(prompt)
}

func promptAdminField(p *adminPrompter, label, value string, validate func(string) error, secret bool) (string, error) {
	if value != "" {
		if err := validate(value); err != nil {
			return "", fmt.Errorf("%s: %w", strings.ToLower(label), err)
		}
		return value, nil
	}
	for {
		var (
			entered string
			err     error
		)
		prompt := label + ": "
		if secret {
			entered, err = p.readPassword(prompt)
		} else {
			entered, err = p.readLine(prompt)
		}
		if err != nil {
			return "", fmt.Errorf("read %s: %w", strings.ToLower(label), err)
		}
		if err := validate(entered); err != nil {
			if _, writeErr := fmt.Fprintln(p.out, err); writeErr != nil {
				return "", writeErr
			}
			continue
		}
		return entered, nil
	}
}
