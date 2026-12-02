package db

import (
	"bytes"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/cockroachdb"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed all:migrations/*.sql
var migrationFiles embed.FS

// RunMigrations brings the schema up to date. Each statement of a migration
// file runs on its own: CockroachDB cannot use a column or table in the same
// transaction that creates it, and the migrate driver would otherwise send a
// whole file as one implicit transaction. That made a fresh database stop at
// the first file that adds a column and then fills it (000019).
func RunMigrations() error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return fmt.Errorf("DATABASE_URL environment variable is not set")
	}
	// The connection itself goes through lib/pq, which wants postgres(ql)://.
	for _, p := range []string{"cockroachdb://", "cockroach://", "crdb-postgres://"} {
		if strings.HasPrefix(dbURL, p) {
			dbURL = "postgresql://" + strings.TrimPrefix(dbURL, p)
		}
	}

	d, err := iofs.New(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("unable to create iofs driver: %w", err)
	}
	// "postgres" is lib/pq, registered by the cockroachdb migrate driver.
	conn, err := sql.Open("postgres", dbURL)
	if err != nil {
		return fmt.Errorf("unable to open database for migrations: %w", err)
	}
	defer conn.Close()
	crdb, err := cockroachdb.WithInstance(conn, &cockroachdb.Config{})
	if err != nil {
		return fmt.Errorf("unable to create migration driver: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", d, "cockroachdb", &statementDriver{Driver: crdb, db: conn})
	if err != nil {
		return fmt.Errorf("unable to create migrator: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("unable to run migrations: %w", err)
	}

	version, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return fmt.Errorf("unable to get migration version: %w", err)
	}
	if dirty {
		log.Printf("⚠️  Database is in a DIRTY state (version %d). Manual intervention may be required.", version)
	} else {
		log.Printf("✅ Database migrations complete. Current version: %d", version)
	}
	return nil
}

// statementDriver is the CockroachDB migrate driver, except that Run executes
// a file's statements one at a time.
type statementDriver struct {
	database.Driver
	db *sql.DB
}

func (s *statementDriver) Run(migration io.Reader) error {
	body, err := io.ReadAll(migration)
	if err != nil {
		return err
	}
	for _, stmt := range SplitStatements(string(body)) {
		if _, err := s.db.Exec(stmt); err != nil {
			return database.Error{OrigErr: err, Err: "migration failed", Query: []byte(stmt)}
		}
	}
	return nil
}

// SplitStatements splits SQL text on semicolons that end a statement,
// ignoring those inside quotes, comments and dollar-quoted bodies. Pieces
// that hold only whitespace and comments are dropped.
func SplitStatements(sqlText string) []string {
	var out []string
	var cur bytes.Buffer
	meaningful := false
	flush := func() {
		if meaningful {
			out = append(out, strings.TrimSpace(cur.String()))
		}
		cur.Reset()
		meaningful = false
	}
	s := sqlText
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				end = len(s) - i
			}
			cur.WriteString(s[i : i+end])
			i += end
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				end = len(s) - i - 2
			} else {
				end += 2
			}
			cur.WriteString(s[i : i+2+end])
			i += 2 + end
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(s) {
				if s[j] == c {
					if j+1 < len(s) && s[j+1] == c { // doubled quote
						j += 2
						continue
					}
					break
				}
				j++
			}
			end := min(j+1, len(s))
			cur.WriteString(s[i:end])
			meaningful = true
			i = end
		case c == '$':
			// Dollar quote: $$ or $tag$ … $tag$
			j := i + 1
			for j < len(s) && (s[j] == '_' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			if j < len(s) && s[j] == '$' && (j == i+1 || !(s[i+1] >= '0' && s[i+1] <= '9')) {
				tag := s[i : j+1]
				end := strings.Index(s[j+1:], tag)
				stop := len(s)
				if end >= 0 {
					stop = j + 1 + end + len(tag)
				}
				cur.WriteString(s[i:stop])
				meaningful = true
				i = stop
			} else {
				cur.WriteByte(c) // a $1 parameter or a stray $
				meaningful = true
				i++
			}
		case c == ';':
			flush()
			i++
		default:
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				meaningful = true
			}
			cur.WriteByte(c)
			i++
		}
	}
	flush()
	return out
}
