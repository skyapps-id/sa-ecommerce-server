package pgdump

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// run starts a PostgreSQL tool on the store's database. Data goes through
// stdin and stdout, so the tool may as well run in a container.
func (s *Store) run(ctx context.Context, tool string, in io.Reader, out io.Writer, args ...string) error {
	u, err := url.Parse(s.cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid database address")
	}
	// The password goes through the environment: other users can list a
	// process's arguments.
	pw, _ := u.User.Password()
	u.User = url.User(u.User.Username())
	q := u.Query()
	q.Del("TimeZone") // for the Go driver; libpq does not know it
	u.RawQuery = q.Encode()
	if s.cfg.Container != "" {
		u.Host = "localhost:5432"
	}
	// pg_restore only reads or converts the dump here; psql applies it.
	if tool != "pg_restore" {
		args = append(args, "--dbname="+u.String())
	}
	name := tool
	if s.cfg.Container != "" {
		name, args = "docker", append([]string{"exec", "-i", "-e", "PGPASSWORD", s.cfg.Container, tool}, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+pw)
	cmd.Stdin, cmd.Stdout = in, out
	var msg bytes.Buffer
	cmd.Stderr = &msg
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("%s is not installed", name)
		}
		text := strings.TrimSpace(msg.String())
		if len(text) > 500 {
			text = text[:500]
		}
		return fmt.Errorf("%s: %w: %s", tool, err, text)
	}
	return nil
}
